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

// SymbolScreeningRunUseCase queues screenings, follows them and carries out claimed ones.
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
func (u *SymbolScreeningRunUseCase) Submit(
	ctx context.Context, ownerID uint, submission SymbolScreeningRunSubmissionDto,
) (SymbolScreeningRunDto, error) {
	snapshot, err := u.profileUseCase.SnapshotFor(ctx, ownerID, submission.ProfileID)
	if err != nil {
		return SymbolScreeningRunDto{}, err
	}
	symbols, err := NewSymbolScreeningSymbolListDomain(
		submission.SymbolList, max(u.settings.MaximumCandidateCount, 1), false)
	if err != nil {
		return SymbolScreeningRunDto{}, err
	}
	submitted := NewSubmittedSymbolScreeningRunDomain(
		ownerID, submission.ProfileID, snapshot, symbols.Symbols(), u.now())

	saved := SymbolScreeningRun{}
	err = u.transactionRepository.Atomically(ctx,
		func(transactionContext context.Context) error {
			activeCount, countError := u.runRepository.CountActiveByOwner(transactionContext, ownerID)
			if countError != nil {
				return countError
			}
			if admitError := NewSymbolScreeningAdmissionDomain().CheckActiveCount(activeCount); admitError != nil {
				return admitError
			}

			savedRun, saveError := u.runRepository.Save(transactionContext, submitted.ToEntity())
			saved = savedRun

			return saveError
		})
	if err != nil {
		return SymbolScreeningRunDto{}, err
	}

	return NewSymbolScreeningRunDomain(saved).ToDto(), nil
}

func (u *SymbolScreeningRunUseCase) List(
	ctx context.Context, ownerID uint, query SymbolScreeningRunListQueryDto,
) (SymbolScreeningRunPageDto, error) {
	if query.Limit <= 0 {
		query.Limit = symbolScreeningRunListDefaultLimit
	}
	query.Limit = min(query.Limit, symbolScreeningRunListMaximumLimit)

	runs, totalCount, err := u.runRepository.ListPageByOwner(ctx, ownerID, query)
	if err != nil {
		return SymbolScreeningRunPageDto{}, err
	}

	runDtos := make([]SymbolScreeningRunDto, 0, len(runs))
	for _, run := range runs {
		runDtos = append(runDtos, NewSymbolScreeningRunDomain(run).ToDto())
	}

	return SymbolScreeningRunPageDto{Runs: runDtos, TotalCount: totalCount}, nil
}

// Get answers at once, or, given a wait, keeps looking once a second until the run ends or the wait is spent.
func (u *SymbolScreeningRunUseCase) Get(
	ctx context.Context, ownerID uint, id uint, wait time.Duration,
) (SymbolScreeningRunDetailDto, error) {
	deadline := u.now().Add(min(max(wait, 0), symbolScreeningRunWaitMaximum))

	for {
		run, err := u.findOwned(ctx, ownerID, id)
		if err != nil {
			return SymbolScreeningRunDetailDto{}, err
		}

		runDomain := NewSymbolScreeningRunDomain(run)
		if runDomain.IsActive() && u.now().Before(deadline) &&
			ctx.Err() == nil && u.waitingEnded.Err() == nil {
			u.sleep(symbolScreeningRunWaitPoll)
			continue
		}

		candidates, err := u.candidateRepository.ListByRun(ctx, run.ID)
		if err != nil {
			return SymbolScreeningRunDetailDto{}, err
		}

		return runDomain.ToDetailDto(candidates), nil
	}
}

// Cancel ends a queued or running run; a runner on this replica stops at once, one elsewhere at its next candidate.
func (u *SymbolScreeningRunUseCase) Cancel(
	ctx context.Context, ownerID uint, id uint,
) (SymbolScreeningRunDto, error) {
	run, err := u.findOwned(ctx, ownerID, id)
	if err != nil {
		return SymbolScreeningRunDto{}, err
	}

	cancelled, err := NewSymbolScreeningRunDomain(run).Cancelled(u.now())
	if err != nil {
		return SymbolScreeningRunDto{}, err
	}

	err = u.transactionRepository.Atomically(ctx,
		func(transactionContext context.Context) error {
			wasActive, writeError := u.runRepository.CancelIfActive(transactionContext, cancelled.ToEntity())
			if writeError != nil {
				return writeError
			}
			if !wasActive {
				return ErrSymbolScreeningRunAlreadyEnded
			}

			return u.candidateRepository.CancelUnfinished(transactionContext, run.ID)
		})
	if err != nil {
		return SymbolScreeningRunDto{}, err
	}
	if runner := u.running.Load(); runner != nil && runner.runID == id {
		runner.cancel()
	}

	return cancelled.ToDto(), nil
}

// RunClaimed takes the oldest queued run when this replica is screening nothing.
func (u *SymbolScreeningRunUseCase) RunClaimed(ctx context.Context) (bool, error) {
	if u.running.Load() != nil {
		return false, nil
	}

	claimed := SymbolScreeningRunDomain{}
	wasClaimed := false
	err := u.transactionRepository.Atomically(ctx,
		func(transactionContext context.Context) error {
			queued, found, lockError := u.runRepository.LockOldestQueued(transactionContext)
			if lockError != nil || !found {
				return lockError
			}

			claimed = NewSymbolScreeningRunDomain(queued).Claimed(u.settings.ReplicaName, u.now())
			wasClaimed = true

			return u.runRepository.SaveClaim(transactionContext, claimed.ToEntity())
		})
	if err != nil || !wasClaimed {
		return false, err
	}

	runner := newSymbolScreeningRunner(u, claimed)
	u.running.Store(runner)
	u.runnerEnded.Add(1)
	go runner.run()

	return true, nil
}

func (u *SymbolScreeningRunUseCase) StopWaiting() {
	u.endWaiting()
}

// StopRunner cuts off the run this replica is screening and returns once it is marked interrupted.
func (u *SymbolScreeningRunUseCase) StopRunner() {
	if runner := u.running.Load(); runner != nil {
		runner.interrupt()
	}
	u.runnerEnded.Wait()
}

// FailInterruptedWork fails runs left by vanished replicas together with their unfinished candidates.
func (u *SymbolScreeningRunUseCase) FailInterruptedWork(
	ctx context.Context, liveReplicaNames []string,
) (int, error) {
	failedIDs := []uint{}
	err := u.transactionRepository.Atomically(ctx,
		func(transactionContext context.Context) error {
			abandonedIDs, failError := u.runRepository.FailRunningOutside(
				transactionContext, liveReplicaNames, SymbolScreeningInterruptedReason, u.now())
			if failError != nil {
				return failError
			}
			failedIDs = abandonedIDs

			return u.candidateRepository.CancelUnfinishedOfRuns(transactionContext, abandonedIDs)
		})

	if err != nil {
		return 0, err
	}

	return len(failedIDs), nil
}

// DeleteExpired counts the ended runs and the market data rows it dropped. The market data waits when the runs cannot
// be deleted.
func (u *SymbolScreeningRunUseCase) DeleteExpired(ctx context.Context) (int, int, error) {
	deletedRuns, err := u.runRepository.DeleteFinishedBefore(
		ctx, u.now().Add(-u.settings.RunRetention))
	if err != nil {
		return 0, 0, err
	}
	deletedMarketData, err := u.marketDataUseCase.DeleteExpired(
		ctx, u.settings.MarketDataRetention)

	return deletedRuns, deletedMarketData, err
}

// findOwned answers someone else's run as missing, like one that never existed.
func (u *SymbolScreeningRunUseCase) findOwned(
	ctx context.Context, ownerID uint, id uint,
) (SymbolScreeningRun, error) {
	run, found, err := u.runRepository.FindByOwnerAndID(ctx, ownerID, id)
	if err != nil {
		return SymbolScreeningRun{}, err
	}
	if !found {
		return SymbolScreeningRun{}, ErrSymbolScreeningRunNotFound
	}

	return run, nil
}

func (u *SymbolScreeningRunUseCase) runnerFinished() {
	u.running.Store(nil)
	u.runnerEnded.Done()
}
