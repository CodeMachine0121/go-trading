package service

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
)

const (
	symbolScreeningRunListDefaultLimit = 20
	symbolScreeningRunListMaximumLimit = 200
	symbolScreeningRunWaitMaximum      = 60 * time.Second
	symbolScreeningRunWaitPoll         = time.Second
)

type SymbolScreeningRunService struct {
	runRepository           domaininterface.ISymbolScreeningRunRepository
	candidateRepository     domaininterface.ISymbolScreeningCandidateRepository
	transactionRepository   symbolscreening.ITransactionRepository
	now                     func() time.Time
	sleep                   func(time.Duration)
	marketDataService       *SymbolScreeningMarketDataService
	contractBacktestService *backtest.ContractBacktestService
	replicaName             string
	maximumCandidateCount   int
	timeAllowance           time.Duration
	defaultWarmupBarCount   int
	running                 atomic.Pointer[symbolScreeningRunner]
	runnerEnded             sync.WaitGroup
	// waitingEnded releases reads hanging on for a run to end, so a server shutdown does not wait out their waits.
	waitingEnded context.Context
	endWaiting   context.CancelFunc
}

func NewSymbolScreeningRunService(
	runRepository domaininterface.ISymbolScreeningRunRepository,
	candidateRepository domaininterface.ISymbolScreeningCandidateRepository,
	transactionRepository symbolscreening.ITransactionRepository,
	now func() time.Time,
	sleep func(time.Duration),
	marketDataService *SymbolScreeningMarketDataService,
	contractBacktestService *backtest.ContractBacktestService,
	replicaName string,
	maximumCandidateCount int,
	timeAllowance time.Duration,
	defaultWarmupBarCount int,
) *SymbolScreeningRunService {
	waitingEnded, endWaiting := context.WithCancel(context.Background())

	return &SymbolScreeningRunService{
		runRepository:           runRepository,
		candidateRepository:     candidateRepository,
		transactionRepository:   transactionRepository,
		now:                     now,
		sleep:                   sleep,
		marketDataService:       marketDataService,
		contractBacktestService: contractBacktestService,
		replicaName:             replicaName,
		maximumCandidateCount:   max(maximumCandidateCount, 1),
		timeAllowance:           timeAllowance,
		defaultWarmupBarCount:   defaultWarmupBarCount,
		waitingEnded:            waitingEnded,
		endWaiting:              endWaiting,
	}
}

func (runService *SymbolScreeningRunService) Submit(
	executionContext context.Context,
	ownerID uint,
	profileID uint,
	snapshot symbolscreening.SymbolScreeningSnapshotDto,
	symbolList string,
) (symbolscreening.SymbolScreeningRunDto, error) {
	symbols, listError := symbolscreening.NewSymbolScreeningSymbolListDomain(symbolList, runService.maximumCandidateCount, false)
	if listError != nil {
		return symbolscreening.SymbolScreeningRunDto{}, listError
	}
	submitted := symbolscreening.NewSubmittedSymbolScreeningRunDomain(
		ownerID, profileID, snapshot, symbols.Symbols(), runService.now())

	saved := symbolscreening.SymbolScreeningRun{}
	transactionError := runService.transactionRepository.Atomically(executionContext,
		func(transactionContext context.Context) error {
			activeCount, countError := runService.runRepository.CountActiveByOwner(transactionContext, ownerID)
			if countError != nil {
				return countError
			}
			if admitError := symbolscreening.NewSymbolScreeningAdmissionDomain().Admit(activeCount); admitError != nil {
				return admitError
			}

			savedRun, saveError := runService.runRepository.Save(transactionContext, submitted.ToEntity())
			saved = savedRun

			return saveError
		})
	if transactionError != nil {
		return symbolscreening.SymbolScreeningRunDto{}, transactionError
	}

	return symbolscreening.NewSymbolScreeningRunDomain(saved).ToDto(), nil
}

func (runService *SymbolScreeningRunService) List(
	executionContext context.Context, ownerID uint, query symbolscreening.SymbolScreeningRunListQueryDto,
) (symbolscreening.SymbolScreeningRunPageDto, error) {
	if query.Limit <= 0 {
		query.Limit = symbolScreeningRunListDefaultLimit
	}
	query.Limit = min(query.Limit, symbolScreeningRunListMaximumLimit)

	runs, totalCount, findError := runService.runRepository.FindPageByOwner(executionContext, ownerID, query)
	if findError != nil {
		return symbolscreening.SymbolScreeningRunPageDto{}, findError
	}

	runDtos := make([]symbolscreening.SymbolScreeningRunDto, 0, len(runs))
	for _, run := range runs {
		runDtos = append(runDtos, symbolscreening.NewSymbolScreeningRunDomain(run).ToDto())
	}

	return symbolscreening.SymbolScreeningRunPageDto{Runs: runDtos, TotalCount: totalCount}, nil
}

// Get answers at once, or, given a wait, keeps looking once a second until the run ends or the wait is spent.
func (runService *SymbolScreeningRunService) Get(
	executionContext context.Context, ownerID uint, id uint, wait time.Duration,
) (symbolscreening.SymbolScreeningRunDetailDto, error) {
	deadline := runService.now().Add(min(max(wait, 0), symbolScreeningRunWaitMaximum))

	for {
		run, found, findError := runService.runRepository.FindOneOwned(executionContext, ownerID, id)
		if findError != nil {
			return symbolscreening.SymbolScreeningRunDetailDto{}, findError
		}
		if !found {
			return symbolscreening.SymbolScreeningRunDetailDto{}, symbolscreening.ErrSymbolScreeningRunNotFound
		}

		runDomain := symbolscreening.NewSymbolScreeningRunDomain(run)
		if runDomain.IsActive() && runService.now().Before(deadline) &&
			executionContext.Err() == nil && runService.waitingEnded.Err() == nil {
			runService.sleep(symbolScreeningRunWaitPoll)
			continue
		}

		candidates, candidatesError := runService.candidateRepository.FindByRun(executionContext, run.ID)
		if candidatesError != nil {
			return symbolscreening.SymbolScreeningRunDetailDto{}, candidatesError
		}

		return runDomain.ToDetailDto(candidates), nil
	}
}

// Cancel ends a queued or running run; a runner on this replica stops at once, one elsewhere at its next candidate.
func (runService *SymbolScreeningRunService) Cancel(
	executionContext context.Context, ownerID uint, id uint,
) (symbolscreening.SymbolScreeningRunDto, error) {
	run, found, findError := runService.runRepository.FindOneOwned(executionContext, ownerID, id)
	if findError != nil {
		return symbolscreening.SymbolScreeningRunDto{}, findError
	}
	if !found {
		return symbolscreening.SymbolScreeningRunDto{}, symbolscreening.ErrSymbolScreeningRunNotFound
	}

	cancelled, cancelError := symbolscreening.NewSymbolScreeningRunDomain(run).Cancelled(runService.now())
	if cancelError != nil {
		return symbolscreening.SymbolScreeningRunDto{}, cancelError
	}

	transactionError := runService.transactionRepository.Atomically(executionContext,
		func(transactionContext context.Context) error {
			wasActive, writeError := runService.runRepository.CancelIfActive(transactionContext, cancelled.ToEntity())
			if writeError != nil {
				return writeError
			}
			if !wasActive {
				return symbolscreening.ErrSymbolScreeningRunAlreadyEnded
			}

			return runService.candidateRepository.CancelUnfinished(transactionContext, run.ID)
		})
	if transactionError != nil {
		return symbolscreening.SymbolScreeningRunDto{}, transactionError
	}
	if runner := runService.running.Load(); runner != nil && runner.runID == id {
		runner.cancel()
	}

	return cancelled.ToDto(), nil
}

// ClaimAndRun takes the oldest queued run when this replica is screening nothing.
func (runService *SymbolScreeningRunService) ClaimAndRun(executionContext context.Context) (bool, error) {
	if runService.running.Load() != nil {
		return false, nil
	}

	claimed := symbolscreening.SymbolScreeningRunDomain{}
	wasClaimed := false
	claimError := runService.transactionRepository.Atomically(executionContext,
		func(transactionContext context.Context) error {
			queued, found, lockError := runService.runRepository.LockOldestQueued(transactionContext)
			if lockError != nil || !found {
				return lockError
			}

			claimed = symbolscreening.NewSymbolScreeningRunDomain(queued).Claimed(runService.replicaName, runService.now())
			wasClaimed = true

			return runService.runRepository.SaveClaim(transactionContext, claimed.ToEntity())
		})
	if claimError != nil || !wasClaimed {
		return false, claimError
	}

	runner := newSymbolScreeningRunner(runService, claimed)
	runService.running.Store(runner)
	runService.runnerEnded.Add(1)
	go runner.run()

	return true, nil
}

func (runService *SymbolScreeningRunService) StopWaiting() {
	runService.endWaiting()
}

// StopRunner cuts off the run this replica is screening and returns once it is marked interrupted.
func (runService *SymbolScreeningRunService) StopRunner() {
	if runner := runService.running.Load(); runner != nil {
		runner.interrupt()
	}
	runService.runnerEnded.Wait()
}

// FailInterruptedRuns fails runs left by vanished replicas together with their unfinished candidates.
func (runService *SymbolScreeningRunService) FailInterruptedRuns(
	executionContext context.Context, liveReplicaNames []string,
) (int, error) {
	failedIDs := []uint{}
	transactionError := runService.transactionRepository.Atomically(executionContext,
		func(transactionContext context.Context) error {
			abandonedIDs, failError := runService.runRepository.FailRunningOutside(
				transactionContext, liveReplicaNames, symbolscreening.SymbolScreeningInterruptedReason, runService.now())
			if failError != nil {
				return failError
			}
			failedIDs = abandonedIDs

			return runService.candidateRepository.CancelUnfinishedOfRuns(transactionContext, abandonedIDs)
		})

	if transactionError != nil {
		return 0, transactionError
	}

	return len(failedIDs), nil
}

func (runService *SymbolScreeningRunService) DeleteExpiredRuns(
	executionContext context.Context, retention time.Duration,
) (int, error) {
	return runService.runRepository.DeleteFinishedBefore(executionContext, runService.now().Add(-retention))
}

func (runService *SymbolScreeningRunService) runnerFinished() {
	runService.running.Store(nil)
	runService.runnerEnded.Done()
}
