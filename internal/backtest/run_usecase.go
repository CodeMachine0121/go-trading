package backtest

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
)

type BacktestRunApplication struct {
	backtestRunService *BacktestRunService
	workerCount        int
	retention          time.Duration
}

func NewBacktestRunApplication(
	backtestRunService *BacktestRunService, workerCount int, retention time.Duration,
) *BacktestRunApplication {
	return &BacktestRunApplication{
		backtestRunService: backtestRunService,
		workerCount:        max(workerCount, 1),
		retention:          retention,
	}
}

func (backtestRunApplication *BacktestRunApplication) ListRuns(
	executionContext context.Context, viewerID uint, query BacktestRunListQueryDto,
) (BacktestRunPageDto, error) {
	return backtestRunApplication.backtestRunService.List(executionContext, viewerID, query)
}

func (backtestRunApplication *BacktestRunApplication) GetRun(
	executionContext context.Context, viewerID uint, id uint, wait time.Duration,
) (BacktestRunDetailDto, error) {
	return backtestRunApplication.backtestRunService.Get(executionContext, viewerID, id, wait)
}

func (backtestRunApplication *BacktestRunApplication) CancelRun(
	executionContext context.Context, viewerID uint, id uint,
) (BacktestRunDto, error) {
	return backtestRunApplication.backtestRunService.Cancel(executionContext, viewerID, id)
}

func (backtestRunApplication *BacktestRunApplication) RunClaimedBacktests(
	executionContext context.Context,
) (int, error) {
	startedCount := 0
	for backtestRunApplication.backtestRunService.RunningCount() < backtestRunApplication.workerCount {
		started, claimError := backtestRunApplication.backtestRunService.ClaimAndRun(executionContext)
		if claimError != nil || !started {
			return startedCount, claimError
		}
		startedCount++
	}

	return startedCount, nil
}

func (backtestRunApplication *BacktestRunApplication) StopWaiting() {
	backtestRunApplication.backtestRunService.StopWaiting()
}

func (backtestRunApplication *BacktestRunApplication) StopRunners() {
	backtestRunApplication.backtestRunService.StopRunners()
}

func (backtestRunApplication *BacktestRunApplication) DeleteExpiredRuns(executionContext context.Context) (int, error) {
	return backtestRunApplication.backtestRunService.DeleteExpiredRuns(executionContext, backtestRunApplication.retention)
}

const (
	backtestRunListDefaultLimit = 20
	backtestRunListMaximumLimit = 200
	// backtestRunWaitMaximum caps how long one read may hang on; the poll is one second so a finish is seen about that late at most.
	backtestRunWaitMaximum = 60 * time.Second
	backtestRunWaitPoll    = time.Second
)

type BacktestRunService struct {
	backtestRunRepository        IBacktestRunRepository
	backtestRunResultRepository  IBacktestRunResultRepository
	transactionRepository        ITransactionRepository
	now                          func() time.Time
	sleep                        func(time.Duration)
	anyKindReplay                anyKindReplay
	parameterSweepService        *BacktestParameterSweepService
	walkForwardValidationService *BacktestWalkForwardValidationService
	portfolioService             *BacktestPortfolioService
	admission                    BacktestRunAdmissionDomain
	replicaName                  string
	timeAllowance                time.Duration
	parameterSweepTimeAllowance  time.Duration
	progressWriteEveryBars       int
	statusCheckInterval          time.Duration
	runningCount                 atomic.Int32
	runners                      sync.Map
	runnersEnded                 sync.WaitGroup
	// waitingEnded releases reads hanging on for a run to end, so a server shutdown does not wait out their waits.
	waitingEnded context.Context
	endWaiting   context.CancelFunc
}

func NewBacktestRunService(
	backtestRunRepository IBacktestRunRepository,
	backtestRunResultRepository IBacktestRunResultRepository,
	transactionRepository ITransactionRepository,
	now func() time.Time,
	sleep func(time.Duration),
	backtestService *BacktestService,
	contractBacktestService *ContractBacktestService,
	parameterSweepService *BacktestParameterSweepService,
	walkForwardValidationService *BacktestWalkForwardValidationService,
	portfolioService *BacktestPortfolioService,
	admission BacktestRunAdmissionDomain,
	replicaName string,
	timeAllowance time.Duration,
	parameterSweepTimeAllowance time.Duration,
	progressWriteEveryBars int,
	statusCheckInterval time.Duration,
) *BacktestRunService {
	waitingEnded, endWaiting := context.WithCancel(context.Background())

	return &BacktestRunService{
		backtestRunRepository:        backtestRunRepository,
		backtestRunResultRepository:  backtestRunResultRepository,
		transactionRepository:        transactionRepository,
		now:                          now,
		sleep:                        sleep,
		anyKindReplay:                newAnyKindReplay(backtestService, contractBacktestService),
		parameterSweepService:        parameterSweepService,
		walkForwardValidationService: walkForwardValidationService,
		portfolioService:             portfolioService,
		admission:                    admission,
		replicaName:                  replicaName,
		timeAllowance:                timeAllowance,
		parameterSweepTimeAllowance:  parameterSweepTimeAllowance,
		progressWriteEveryBars:       max(progressWriteEveryBars, 1),
		statusCheckInterval:          max(statusCheckInterval, time.Millisecond),
		waitingEnded:                 waitingEnded,
		endWaiting:                   endWaiting,
	}
}

// ValidateRequest judges everything a run would replay before it is queued: first whether its parts can be replayed together, so a clash is named as a clash, then each part.
func (backtestRunService *BacktestRunService) ValidateRequest(
	executionContext context.Context, kind BacktestRunKindVo, request BacktestRunRequestDto,
) error {
	if _, compositionError := NewBacktestRunCompositionDomain(request); compositionError != nil {
		return compositionError
	}

	if request.Portfolio != nil {
		if portfolioError := backtestRunService.portfolioService.ValidatePortfolioBacktest(
			executionContext, request); portfolioError != nil {
			return portfolioError
		}
	} else if _, validationError := backtestRunService.anyKindReplay.ValidateAll(
		executionContext, kind, []BacktestRunRequestDto{request}); validationError != nil {
		return validationError
	}

	if request.ParameterSweep != nil {
		if sweepError := backtestRunService.parameterSweepService.ValidateSweep(
			executionContext, string(kind), request, *request.ParameterSweep); sweepError != nil {
			return sweepError
		}
	}
	if request.WalkForwardValidation != nil {
		return backtestRunService.walkForwardValidationService.ValidateWalkForwardValidation(string(kind), request)
	}

	return nil
}

func (backtestRunService *BacktestRunService) Submit(
	executionContext context.Context, ownerID uint, submission BacktestRunSubmissionDto,
) (BacktestRunDto, error) {
	submitted, describeError := NewSubmittedBacktestRunDomain(
		ownerID, submission, backtestRunService.now())
	if describeError != nil {
		return BacktestRunDto{}, describeError
	}

	saved := BacktestRun{}
	transactionError := backtestRunService.transactionRepository.Atomically(executionContext,
		func(transactionContext context.Context) error {
			activeCount, countError := backtestRunService.backtestRunRepository.CountActiveByOwner(
				transactionContext, ownerID)
			if countError != nil {
				return countError
			}
			if admitError := backtestRunService.admission.Admit(activeCount); admitError != nil {
				return admitError
			}

			savedRun, saveError := backtestRunService.backtestRunRepository.Save(
				transactionContext, submitted.ToEntity())
			saved = savedRun

			return saveError
		})
	if transactionError != nil {
		return BacktestRunDto{}, transactionError
	}

	return NewBacktestRunDomain(saved).ToDto(), nil
}

func (backtestRunService *BacktestRunService) List(
	executionContext context.Context, ownerID uint, query BacktestRunListQueryDto,
) (BacktestRunPageDto, error) {
	if query.Limit <= 0 {
		query.Limit = backtestRunListDefaultLimit
	}
	query.Limit = min(query.Limit, backtestRunListMaximumLimit)

	backtestRuns, totalCount, findError := backtestRunService.backtestRunRepository.FindPageByOwner(
		executionContext, ownerID, query)
	if findError != nil {
		return BacktestRunPageDto{}, findError
	}

	runDtos := make([]BacktestRunDto, 0, len(backtestRuns))
	for _, backtestRun := range backtestRuns {
		runDtos = append(runDtos, NewBacktestRunDomain(backtestRun).ToDto())
	}

	return BacktestRunPageDto{Runs: runDtos, TotalCount: totalCount}, nil
}

// Get answers at once, or, given a wait, keeps looking once a second until the run ends or the wait is spent; a report is attached only to a succeeded run.
func (backtestRunService *BacktestRunService) Get(
	executionContext context.Context, ownerID uint, id uint, wait time.Duration,
) (BacktestRunDetailDto, error) {
	deadline := backtestRunService.now().Add(min(max(wait, 0), backtestRunWaitMaximum))

	for {
		backtestRun, found, findError := backtestRunService.backtestRunRepository.FindOneOwned(
			executionContext, ownerID, id)
		if findError != nil {
			return BacktestRunDetailDto{}, findError
		}
		if !found {
			return BacktestRunDetailDto{}, ErrBacktestRunNotFound
		}

		runDomain := NewBacktestRunDomain(backtestRun)
		if runDomain.IsActive() && backtestRunService.now().Before(deadline) &&
			executionContext.Err() == nil && backtestRunService.waitingEnded.Err() == nil {
			backtestRunService.sleep(backtestRunWaitPoll)
			continue
		}

		if runDomain.IsActive() || backtestRun.Status != string(BacktestRunSucceeded) {
			return runDomain.ToDetailDto(nil), nil
		}

		result, hasResult, resultError := backtestRunService.backtestRunResultRepository.FindOne(
			executionContext, backtestRun.ID)
		if resultError != nil {
			return BacktestRunDetailDto{}, resultError
		}
		if !hasResult {
			return runDomain.ToDetailDto(nil), nil
		}
		resultDto := result.ToDto()

		return runDomain.ToDetailDto(&resultDto), nil
	}
}

// Cancel ends a queued or running run of this owner; a runner on this replica is stopped at once, one elsewhere at its next status check.
func (backtestRunService *BacktestRunService) Cancel(
	executionContext context.Context, ownerID uint, id uint,
) (BacktestRunDto, error) {
	backtestRun, found, findError := backtestRunService.backtestRunRepository.FindOneOwned(
		executionContext, ownerID, id)
	if findError != nil {
		return BacktestRunDto{}, findError
	}
	if !found {
		return BacktestRunDto{}, ErrBacktestRunNotFound
	}

	cancelled, cancelError := NewBacktestRunDomain(backtestRun).Cancelled(
		backtestRunService.now())
	if cancelError != nil {
		return BacktestRunDto{}, cancelError
	}

	wasActive, writeError := backtestRunService.backtestRunRepository.CancelIfActive(
		executionContext, cancelled.ToEntity())
	if writeError != nil {
		return BacktestRunDto{}, writeError
	}
	// Ended between the read and the write, which is the same refusal as reading it ended.
	if !wasActive {
		return BacktestRunDto{}, ErrBacktestRunAlreadyEnded
	}
	if runner, isRunningHere := backtestRunService.runners.Load(id); isRunningHere {
		runner.(*backtestRunner).cancel()
	}

	return cancelled.ToDto(), nil
}

func (backtestRunService *BacktestRunService) ClaimAndRun(executionContext context.Context) (bool, error) {
	claimed := BacktestRunDomain{}
	wasClaimed := false
	claimError := backtestRunService.transactionRepository.Atomically(executionContext,
		func(transactionContext context.Context) error {
			queued, found, lockError := backtestRunService.backtestRunRepository.LockOldestQueued(transactionContext)
			if lockError != nil || !found {
				return lockError
			}

			claimed = NewBacktestRunDomain(queued).Claimed(
				backtestRunService.replicaName, backtestRunService.now())
			wasClaimed = true

			return backtestRunService.backtestRunRepository.SaveClaim(transactionContext, claimed.ToEntity())
		})
	if claimError != nil || !wasClaimed {
		return false, claimError
	}

	runner := newBacktestRunner(backtestRunService, claimed)
	backtestRunService.runningCount.Add(1)
	backtestRunService.runnersEnded.Add(1)
	backtestRunService.runners.Store(claimed.ToEntity().ID, runner)
	go runner.run()

	return true, nil
}

func (backtestRunService *BacktestRunService) StopWaiting() {
	backtestRunService.endWaiting()
}

func (backtestRunService *BacktestRunService) RunningCount() int {
	return int(backtestRunService.runningCount.Load())
}

// StopRunners cuts off every run this replica is replaying and returns once each is marked interrupted, so a graceful stop leaves nothing looking in flight; it must not race a claim.
func (backtestRunService *BacktestRunService) StopRunners() {
	backtestRunService.runners.Range(func(_ any, value any) bool {
		value.(*backtestRunner).interrupt()

		return true
	})
	backtestRunService.runnersEnded.Wait()
}

// FailInterruptedWork fails runs left running by replicas no longer alive; queued runs are untouched, since any replica can still take them.
func (backtestRunService *BacktestRunService) FailInterruptedWork(
	executionContext context.Context, liveReplicaNames []string,
) (int, error) {
	return backtestRunService.backtestRunRepository.FailRunningOutside(
		executionContext, liveReplicaNames, BacktestRunInterruptedReason,
		backtestRunService.now())
}

func (backtestRunService *BacktestRunService) DeleteExpiredRuns(
	executionContext context.Context, retention time.Duration,
) (int, error) {
	return backtestRunService.backtestRunRepository.DeleteFinishedBefore(
		executionContext, backtestRunService.now().Add(-retention))
}

// replayClaimed is the one report a run ends with: a walk-forward validation's windows, a sweep's matrix, a portfolio's shared report or a single replay's.
func (backtestRunService *BacktestRunService) replayClaimed(
	replayContext context.Context, claimedRun BacktestRunDomain, progress indicator.IReplayProgressSink,
) (BacktestRunResultDto, error) {
	kind, request := claimedRun.Kind(), claimedRun.Request()

	switch {
	case request.WalkForwardValidation != nil:
		resultDto, walkForwardError := backtestRunService.walkForwardValidationService.RunWalkForwardValidation(
			replayContext,
			WalkForwardValidationRequestDto{
				Kind:          string(kind),
				Request:       request,
				SubmittedAt:   claimedRun.ToEntity().SubmittedAt,
				TimeAllowance: backtestRunService.parameterSweepTimeAllowance,
			}, windowProgressSink{whole: progress, barsPerWindow: backtestRunService.progressWriteEveryBars})

		return BacktestRunResultDto{WalkForwardValidation: &resultDto}, walkForwardError
	case request.ParameterSweep != nil:
		resultDto, sweepError := backtestRunService.parameterSweepService.RunSweep(replayContext,
			ParameterSweepRequestDto{
				Kind:          string(kind),
				Request:       request,
				Sweep:         *request.ParameterSweep,
				TimeAllowance: backtestRunService.parameterSweepTimeAllowance,
			}, progress)

		return BacktestRunResultDto{ParameterSweep: &resultDto}, sweepError
	case request.Portfolio != nil:
		resultDto, portfolioError := backtestRunService.portfolioService.RunPortfolioBacktest(replayContext,
			BacktestPortfolioRequestDto{Request: request, TimeAllowance: backtestRunService.timeAllowance}, progress)

		return BacktestRunResultDto{Spot: &resultDto}, portfolioError
	default:
		return backtestRunService.anyKindReplay.Replay(
			replayContext, kind, request, backtestRunService.timeAllowance, progress)
	}
}

func (backtestRunService *BacktestRunService) runnerEnded(id uint) {
	backtestRunService.runners.Delete(id)
	backtestRunService.runningCount.Add(-1)
	backtestRunService.runnersEnded.Done()
}
