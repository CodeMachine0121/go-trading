package backtest

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
)

const (
	backtestRunListDefaultLimit = 20
	backtestRunListMaximumLimit = 200
	// backtestRunWaitMaximum caps how long one read may hang on; the poll is one second so a finish is seen about that late at most.
	backtestRunWaitMaximum = 60 * time.Second
	backtestRunWaitPoll    = time.Second
)

type BacktestRunUseCase struct {
	backtestRunRepository        IBacktestRunRepository
	backtestRunResultRepository  IBacktestRunResultRepository
	transactionRepository        ITransactionRepository
	now                          func() time.Time
	sleep                        func(time.Duration)
	anyKindReplay                anyKindReplay
	parameterSweepUseCase        *BacktestParameterSweepUseCase
	walkForwardValidationUseCase *BacktestWalkForwardValidationUseCase
	portfolioUseCase             *BacktestPortfolioUseCase
	admission                    BacktestRunAdmissionDomain
	settings                     BacktestRunSettingsDto
	runners                      *activeRunners
	// waitingEnded releases reads hanging on for a run to end, so a server shutdown does not wait out their waits.
	waitingEnded context.Context
	endWaiting   context.CancelFunc
}

func NewBacktestRunUseCase(
	backtestRunRepository IBacktestRunRepository,
	backtestRunResultRepository IBacktestRunResultRepository,
	transactionRepository ITransactionRepository,
	now func() time.Time,
	sleep func(time.Duration),
	backtestUseCase *BacktestUseCase,
	contractBacktestUseCase *ContractBacktestUseCase,
	parameterSweepUseCase *BacktestParameterSweepUseCase,
	walkForwardValidationUseCase *BacktestWalkForwardValidationUseCase,
	portfolioUseCase *BacktestPortfolioUseCase,
	admission BacktestRunAdmissionDomain,
	settings BacktestRunSettingsDto,
) *BacktestRunUseCase {
	settings.ProgressWriteEveryBars = max(settings.ProgressWriteEveryBars, 1)
	settings.StatusCheckInterval = max(settings.StatusCheckInterval, time.Millisecond)
	settings.WorkerCount = max(settings.WorkerCount, 1)
	waitingEnded, endWaiting := context.WithCancel(context.Background())

	return &BacktestRunUseCase{
		backtestRunRepository:        backtestRunRepository,
		backtestRunResultRepository:  backtestRunResultRepository,
		transactionRepository:        transactionRepository,
		now:                          now,
		sleep:                        sleep,
		anyKindReplay:                newAnyKindReplay(backtestUseCase, contractBacktestUseCase),
		parameterSweepUseCase:        parameterSweepUseCase,
		walkForwardValidationUseCase: walkForwardValidationUseCase,
		portfolioUseCase:             portfolioUseCase,
		admission:                    admission,
		settings:                     settings,
		runners:                      newActiveRunners(),
		waitingEnded:                 waitingEnded,
		endWaiting:                   endWaiting,
	}
}

// ValidateRequest judges everything a run would replay before it is queued: first whether its parts can be replayed together, so a clash is named as a clash, then each part.
func (backtestRunUseCase *BacktestRunUseCase) ValidateRequest(
	executionContext context.Context, kind BacktestRunKindVo, request BacktestRunRequestDto,
) error {
	if _, compositionError := NewBacktestRunCompositionDomain(request); compositionError != nil {
		return compositionError
	}

	if request.Portfolio != nil {
		if portfolioError := backtestRunUseCase.portfolioUseCase.ValidatePortfolioBacktest(
			executionContext, request); portfolioError != nil {
			return portfolioError
		}
	} else if _, validationError := backtestRunUseCase.anyKindReplay.ValidateAll(
		executionContext, kind, []BacktestRunRequestDto{request}); validationError != nil {
		return validationError
	}

	if request.ParameterSweep != nil {
		if sweepError := backtestRunUseCase.parameterSweepUseCase.ValidateSweep(
			executionContext, string(kind), request, *request.ParameterSweep); sweepError != nil {
			return sweepError
		}
	}
	if request.WalkForwardValidation != nil {
		return backtestRunUseCase.walkForwardValidationUseCase.ValidateWalkForwardValidation(string(kind), request)
	}

	return nil
}

func (backtestRunUseCase *BacktestRunUseCase) Submit(
	executionContext context.Context, ownerID uint, submission BacktestRunSubmissionDto,
) (BacktestRunDto, error) {
	submitted, describeError := NewSubmittedBacktestRunDomain(
		ownerID, submission, backtestRunUseCase.now())
	if describeError != nil {
		return BacktestRunDto{}, describeError
	}

	saved := BacktestRun{}
	transactionError := backtestRunUseCase.transactionRepository.Atomically(executionContext,
		func(transactionContext context.Context) error {
			activeCount, countError := backtestRunUseCase.backtestRunRepository.CountActiveByOwner(
				transactionContext, ownerID)
			if countError != nil {
				return countError
			}
			if admitError := backtestRunUseCase.admission.CheckActiveCount(activeCount); admitError != nil {
				return admitError
			}

			savedRun, saveError := backtestRunUseCase.backtestRunRepository.Save(
				transactionContext, submitted.ToEntity())
			saved = savedRun

			return saveError
		})
	if transactionError != nil {
		return BacktestRunDto{}, transactionError
	}

	return NewBacktestRunDomain(saved).ToDto(), nil
}

func (backtestRunUseCase *BacktestRunUseCase) List(
	executionContext context.Context, ownerID uint, query BacktestRunListQueryDto,
) (BacktestRunPageDto, error) {
	if query.Limit <= 0 {
		query.Limit = backtestRunListDefaultLimit
	}
	query.Limit = min(query.Limit, backtestRunListMaximumLimit)

	backtestRuns, totalCount, findError := backtestRunUseCase.backtestRunRepository.ListPageByOwner(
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
func (backtestRunUseCase *BacktestRunUseCase) Get(
	executionContext context.Context, ownerID uint, id uint, wait time.Duration,
) (BacktestRunDetailDto, error) {
	deadline := backtestRunUseCase.now().Add(min(max(wait, 0), backtestRunWaitMaximum))

	for {
		backtestRun, found, findError := backtestRunUseCase.backtestRunRepository.FindByOwnerAndID(
			executionContext, ownerID, id)
		if findError != nil {
			return BacktestRunDetailDto{}, findError
		}
		if !found {
			return BacktestRunDetailDto{}, ErrBacktestRunNotFound
		}

		runDomain := NewBacktestRunDomain(backtestRun)
		if runDomain.IsActive() && backtestRunUseCase.now().Before(deadline) &&
			executionContext.Err() == nil && backtestRunUseCase.waitingEnded.Err() == nil {
			backtestRunUseCase.sleep(backtestRunWaitPoll)
			continue
		}

		if runDomain.IsActive() || backtestRun.Status != string(BacktestRunSucceeded) {
			return runDomain.ToDetailDto(nil), nil
		}

		result, hasResult, resultError := backtestRunUseCase.backtestRunResultRepository.FindByRun(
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
func (backtestRunUseCase *BacktestRunUseCase) Cancel(
	executionContext context.Context, ownerID uint, id uint,
) (BacktestRunDto, error) {
	backtestRun, found, findError := backtestRunUseCase.backtestRunRepository.FindByOwnerAndID(
		executionContext, ownerID, id)
	if findError != nil {
		return BacktestRunDto{}, findError
	}
	if !found {
		return BacktestRunDto{}, ErrBacktestRunNotFound
	}

	cancelled, cancelError := NewBacktestRunDomain(backtestRun).Cancelled(
		backtestRunUseCase.now())
	if cancelError != nil {
		return BacktestRunDto{}, cancelError
	}

	wasActive, writeError := backtestRunUseCase.backtestRunRepository.CancelIfActive(
		executionContext, cancelled.ToEntity())
	if writeError != nil {
		return BacktestRunDto{}, writeError
	}
	// Ended between the read and the write, which is the same refusal as reading it ended.
	if !wasActive {
		return BacktestRunDto{}, ErrBacktestRunAlreadyEnded
	}
	if runner, isRunningHere := backtestRunUseCase.runners.ByRunID(id); isRunningHere {
		runner.cancel()
	}

	return cancelled.ToDto(), nil
}

// RunClaimedBacktests takes queued runs until every worker place is filled or the queue is empty, and returns how many it started.
func (backtestRunUseCase *BacktestRunUseCase) RunClaimedBacktests(executionContext context.Context) (int, error) {
	startedCount := 0
	for backtestRunUseCase.RunningCount() < backtestRunUseCase.settings.WorkerCount {
		started, claimError := backtestRunUseCase.ClaimAndRun(executionContext)
		if claimError != nil || !started {
			return startedCount, claimError
		}
		startedCount++
	}

	return startedCount, nil
}

// ClaimAndRun starts the oldest queued run, returning false when none waits.
func (backtestRunUseCase *BacktestRunUseCase) ClaimAndRun(executionContext context.Context) (bool, error) {
	claimed := BacktestRunDomain{}
	wasClaimed := false
	claimError := backtestRunUseCase.transactionRepository.Atomically(executionContext,
		func(transactionContext context.Context) error {
			queued, found, lockError := backtestRunUseCase.backtestRunRepository.LockOldestQueued(transactionContext)
			if lockError != nil || !found {
				return lockError
			}

			claimed = NewBacktestRunDomain(queued).Claimed(
				backtestRunUseCase.settings.ReplicaName, backtestRunUseCase.now())
			wasClaimed = true

			return backtestRunUseCase.backtestRunRepository.SaveClaim(transactionContext, claimed.ToEntity())
		})
	if claimError != nil || !wasClaimed {
		return false, claimError
	}

	runner := newBacktestRunner(backtestRunUseCase, claimed)
	backtestRunUseCase.runners.Add(claimed.ToEntity().ID, runner)
	go runner.run()

	return true, nil
}

func (backtestRunUseCase *BacktestRunUseCase) StopWaiting() {
	backtestRunUseCase.endWaiting()
}

func (backtestRunUseCase *BacktestRunUseCase) RunningCount() int {
	return backtestRunUseCase.runners.Count()
}

// StopRunners cuts off every run this replica is replaying and returns once each is marked interrupted, so a graceful stop leaves nothing looking in flight; it must not race a claim.
func (backtestRunUseCase *BacktestRunUseCase) StopRunners() {
	for _, runner := range backtestRunUseCase.runners.List() {
		runner.interrupt()
	}
	backtestRunUseCase.runners.WaitUntilEnded()
}

// FailInterruptedWork fails runs left running by replicas no longer alive; queued runs are untouched, since any replica can still take them.
func (backtestRunUseCase *BacktestRunUseCase) FailInterruptedWork(
	executionContext context.Context, liveReplicaNames []string,
) (int, error) {
	return backtestRunUseCase.backtestRunRepository.FailRunningOutside(
		executionContext, liveReplicaNames, BacktestRunInterruptedReason,
		backtestRunUseCase.now())
}

func (backtestRunUseCase *BacktestRunUseCase) DeleteExpiredRuns(executionContext context.Context) (int, error) {
	return backtestRunUseCase.backtestRunRepository.DeleteFinishedBefore(
		executionContext, backtestRunUseCase.now().Add(-backtestRunUseCase.settings.Retention))
}

// replayClaimed is the one report a run ends with: a walk-forward validation's windows, a sweep's matrix, a portfolio's shared report or a single replay's.
func (backtestRunUseCase *BacktestRunUseCase) replayClaimed(
	replayContext context.Context, claimedRun BacktestRunDomain, progress indicator.IReplayProgressSink,
) (BacktestRunResultDto, error) {
	kind, request := claimedRun.Kind(), claimedRun.Request()

	switch {
	case request.WalkForwardValidation != nil:
		resultDto, walkForwardError := backtestRunUseCase.walkForwardValidationUseCase.RunWalkForwardValidation(
			replayContext,
			WalkForwardValidationRequestDto{
				Kind:          string(kind),
				Request:       request,
				SubmittedAt:   claimedRun.ToEntity().SubmittedAt,
				TimeAllowance: backtestRunUseCase.settings.ParameterSweepTimeAllowance,
			}, windowProgressSink{whole: progress, barsPerWindow: backtestRunUseCase.settings.ProgressWriteEveryBars})

		return BacktestRunResultDto{WalkForwardValidation: &resultDto}, walkForwardError
	case request.ParameterSweep != nil:
		resultDto, sweepError := backtestRunUseCase.parameterSweepUseCase.RunSweep(replayContext,
			ParameterSweepRequestDto{
				Kind:          string(kind),
				Request:       request,
				Sweep:         *request.ParameterSweep,
				TimeAllowance: backtestRunUseCase.settings.ParameterSweepTimeAllowance,
			}, progress)

		return BacktestRunResultDto{ParameterSweep: &resultDto}, sweepError
	case request.Portfolio != nil:
		resultDto, portfolioError := backtestRunUseCase.portfolioUseCase.RunPortfolioBacktest(replayContext,
			BacktestPortfolioRequestDto{Request: request, TimeAllowance: backtestRunUseCase.settings.TimeAllowance}, progress)

		return BacktestRunResultDto{Spot: &resultDto}, portfolioError
	default:
		return backtestRunUseCase.anyKindReplay.Replay(
			replayContext, kind, request, backtestRunUseCase.settings.TimeAllowance, progress)
	}
}
