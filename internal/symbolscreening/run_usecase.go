package symbolscreening

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
)

const (
	symbolScreeningRunListDefaultLimit = 20
	symbolScreeningRunListMaximumLimit = 200
	symbolScreeningRunWaitMaximum      = 60 * time.Second
	symbolScreeningRunWaitPoll         = time.Second
)

type SymbolScreeningRunUseCase struct {
	runRepository           ISymbolScreeningRunRepository
	candidateRepository     ISymbolScreeningCandidateRepository
	transactionRepository   ITransactionRepository
	now                     func() time.Time
	sleep                   func(time.Duration)
	profileUseCase          *SymbolScreeningProfileUseCase
	marketDataUseCase       *SymbolScreeningMarketDataUseCase
	contractBacktestUseCase *backtest.ContractBacktestUseCase
	settings                SymbolScreeningRunSettingsDto
	running                 atomic.Pointer[symbolScreeningRunner]
	runnerEnded             sync.WaitGroup
	// waitingEnded releases reads hanging on for a run to end, so a server shutdown does not wait out their waits.
	waitingEnded context.Context
	endWaiting   context.CancelFunc
}

func NewSymbolScreeningRunUseCase(
	runRepository ISymbolScreeningRunRepository,
	candidateRepository ISymbolScreeningCandidateRepository,
	transactionRepository ITransactionRepository,
	now func() time.Time,
	sleep func(time.Duration),
	profileUseCase *SymbolScreeningProfileUseCase,
	marketDataUseCase *SymbolScreeningMarketDataUseCase,
	contractBacktestUseCase *backtest.ContractBacktestUseCase,
	settings SymbolScreeningRunSettingsDto,
) *SymbolScreeningRunUseCase {
	waitingEnded, endWaiting := context.WithCancel(context.Background())

	return &SymbolScreeningRunUseCase{
		runRepository:           runRepository,
		candidateRepository:     candidateRepository,
		transactionRepository:   transactionRepository,
		now:                     now,
		sleep:                   sleep,
		profileUseCase:          profileUseCase,
		marketDataUseCase:       marketDataUseCase,
		contractBacktestUseCase: contractBacktestUseCase,
		settings:                settings,
		waitingEnded:            waitingEnded,
		endWaiting:              endWaiting,
	}
}

// Submit freezes the profile and its script first, so the queued run never depends on later edits.
func (runUseCase *SymbolScreeningRunUseCase) Submit(
	executionContext context.Context, ownerID uint, submission SymbolScreeningRunSubmissionDto,
) (SymbolScreeningRunDto, error) {
	snapshot, snapshotError := runUseCase.profileUseCase.SnapshotFor(executionContext, ownerID, submission.ProfileID)
	if snapshotError != nil {
		return SymbolScreeningRunDto{}, snapshotError
	}
	symbols, listError := NewSymbolScreeningSymbolListDomain(
		submission.SymbolList, max(runUseCase.settings.MaximumCandidateCount, 1), false)
	if listError != nil {
		return SymbolScreeningRunDto{}, listError
	}
	submitted := NewSubmittedSymbolScreeningRunDomain(
		ownerID, submission.ProfileID, snapshot, symbols.Symbols(), runUseCase.now())

	saved := SymbolScreeningRun{}
	transactionError := runUseCase.transactionRepository.Atomically(executionContext,
		func(transactionContext context.Context) error {
			activeCount, countError := runUseCase.runRepository.CountActiveByOwner(transactionContext, ownerID)
			if countError != nil {
				return countError
			}
			if admitError := NewSymbolScreeningAdmissionDomain().CheckActiveCount(activeCount); admitError != nil {
				return admitError
			}

			savedRun, saveError := runUseCase.runRepository.Save(transactionContext, submitted.ToEntity())
			saved = savedRun

			return saveError
		})
	if transactionError != nil {
		return SymbolScreeningRunDto{}, transactionError
	}

	return NewSymbolScreeningRunDomain(saved).ToDto(), nil
}

func (runUseCase *SymbolScreeningRunUseCase) List(
	executionContext context.Context, ownerID uint, query SymbolScreeningRunListQueryDto,
) (SymbolScreeningRunPageDto, error) {
	if query.Limit <= 0 {
		query.Limit = symbolScreeningRunListDefaultLimit
	}
	query.Limit = min(query.Limit, symbolScreeningRunListMaximumLimit)

	runs, totalCount, findError := runUseCase.runRepository.ListPageByOwner(executionContext, ownerID, query)
	if findError != nil {
		return SymbolScreeningRunPageDto{}, findError
	}

	runDtos := make([]SymbolScreeningRunDto, 0, len(runs))
	for _, run := range runs {
		runDtos = append(runDtos, NewSymbolScreeningRunDomain(run).ToDto())
	}

	return SymbolScreeningRunPageDto{Runs: runDtos, TotalCount: totalCount}, nil
}

// Get answers at once, or, given a wait, keeps looking once a second until the run ends or the wait is spent.
func (runUseCase *SymbolScreeningRunUseCase) Get(
	executionContext context.Context, ownerID uint, id uint, wait time.Duration,
) (SymbolScreeningRunDetailDto, error) {
	deadline := runUseCase.now().Add(min(max(wait, 0), symbolScreeningRunWaitMaximum))

	for {
		run, findError := runUseCase.findOwned(executionContext, ownerID, id)
		if findError != nil {
			return SymbolScreeningRunDetailDto{}, findError
		}

		runDomain := NewSymbolScreeningRunDomain(run)
		if runDomain.IsActive() && runUseCase.now().Before(deadline) &&
			executionContext.Err() == nil && runUseCase.waitingEnded.Err() == nil {
			runUseCase.sleep(symbolScreeningRunWaitPoll)
			continue
		}

		candidates, candidatesError := runUseCase.candidateRepository.ListByRun(executionContext, run.ID)
		if candidatesError != nil {
			return SymbolScreeningRunDetailDto{}, candidatesError
		}

		return runDomain.ToDetailDto(candidates), nil
	}
}

// Cancel ends a queued or running run; a runner on this replica stops at once, one elsewhere at its next candidate.
func (runUseCase *SymbolScreeningRunUseCase) Cancel(
	executionContext context.Context, ownerID uint, id uint,
) (SymbolScreeningRunDto, error) {
	run, findError := runUseCase.findOwned(executionContext, ownerID, id)
	if findError != nil {
		return SymbolScreeningRunDto{}, findError
	}

	cancelled, cancelError := NewSymbolScreeningRunDomain(run).Cancelled(runUseCase.now())
	if cancelError != nil {
		return SymbolScreeningRunDto{}, cancelError
	}

	transactionError := runUseCase.transactionRepository.Atomically(executionContext,
		func(transactionContext context.Context) error {
			wasActive, writeError := runUseCase.runRepository.CancelIfActive(transactionContext, cancelled.ToEntity())
			if writeError != nil {
				return writeError
			}
			if !wasActive {
				return ErrSymbolScreeningRunAlreadyEnded
			}

			return runUseCase.candidateRepository.CancelUnfinished(transactionContext, run.ID)
		})
	if transactionError != nil {
		return SymbolScreeningRunDto{}, transactionError
	}
	if runner := runUseCase.running.Load(); runner != nil && runner.runID == id {
		runner.cancel()
	}

	return cancelled.ToDto(), nil
}

// RunClaimedScreening takes the oldest queued run when this replica is screening nothing.
func (runUseCase *SymbolScreeningRunUseCase) RunClaimedScreening(executionContext context.Context) (bool, error) {
	if runUseCase.running.Load() != nil {
		return false, nil
	}

	claimed := SymbolScreeningRunDomain{}
	wasClaimed := false
	claimError := runUseCase.transactionRepository.Atomically(executionContext,
		func(transactionContext context.Context) error {
			queued, found, lockError := runUseCase.runRepository.LockOldestQueued(transactionContext)
			if lockError != nil || !found {
				return lockError
			}

			claimed = NewSymbolScreeningRunDomain(queued).Claimed(runUseCase.settings.ReplicaName, runUseCase.now())
			wasClaimed = true

			return runUseCase.runRepository.SaveClaim(transactionContext, claimed.ToEntity())
		})
	if claimError != nil || !wasClaimed {
		return false, claimError
	}

	runner := newSymbolScreeningRunner(runUseCase, claimed)
	runUseCase.running.Store(runner)
	runUseCase.runnerEnded.Add(1)
	go runner.run()

	return true, nil
}

func (runUseCase *SymbolScreeningRunUseCase) StopWaiting() {
	runUseCase.endWaiting()
}

// StopRunner cuts off the run this replica is screening and returns once it is marked interrupted.
func (runUseCase *SymbolScreeningRunUseCase) StopRunner() {
	if runner := runUseCase.running.Load(); runner != nil {
		runner.interrupt()
	}
	runUseCase.runnerEnded.Wait()
}

// FailInterruptedWork fails runs left by vanished replicas together with their unfinished candidates.
func (runUseCase *SymbolScreeningRunUseCase) FailInterruptedWork(
	executionContext context.Context, liveReplicaNames []string,
) (int, error) {
	failedIDs := []uint{}
	transactionError := runUseCase.transactionRepository.Atomically(executionContext,
		func(transactionContext context.Context) error {
			abandonedIDs, failError := runUseCase.runRepository.FailRunningOutside(
				transactionContext, liveReplicaNames, SymbolScreeningInterruptedReason, runUseCase.now())
			if failError != nil {
				return failError
			}
			failedIDs = abandonedIDs

			return runUseCase.candidateRepository.CancelUnfinishedOfRuns(transactionContext, abandonedIDs)
		})

	if transactionError != nil {
		return 0, transactionError
	}

	return len(failedIDs), nil
}

// DeleteExpired counts the ended runs and the market data rows it dropped. The market data waits when the runs cannot be deleted.
func (runUseCase *SymbolScreeningRunUseCase) DeleteExpired(executionContext context.Context) (int, int, error) {
	deletedRuns, deleteRunsError := runUseCase.runRepository.DeleteFinishedBefore(
		executionContext, runUseCase.now().Add(-runUseCase.settings.RunRetention))
	if deleteRunsError != nil {
		return 0, 0, deleteRunsError
	}
	deletedMarketData, deleteMarketDataError := runUseCase.marketDataUseCase.DeleteExpired(
		executionContext, runUseCase.settings.MarketDataRetention)

	return deletedRuns, deletedMarketData, deleteMarketDataError
}

// findOwned answers someone else's run as missing, like one that never existed.
func (runUseCase *SymbolScreeningRunUseCase) findOwned(
	executionContext context.Context, ownerID uint, id uint,
) (SymbolScreeningRun, error) {
	run, found, findError := runUseCase.runRepository.FindByOwnerAndID(executionContext, ownerID, id)
	if findError != nil {
		return SymbolScreeningRun{}, findError
	}
	if !found {
		return SymbolScreeningRun{}, ErrSymbolScreeningRunNotFound
	}

	return run, nil
}

func (runUseCase *SymbolScreeningRunUseCase) runnerFinished() {
	runUseCase.running.Store(nil)
	runUseCase.runnerEnded.Done()
}
