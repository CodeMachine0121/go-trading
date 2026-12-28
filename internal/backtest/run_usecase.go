package backtest

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
)

const (
	backtestRunListDefaultLimit = 20
	backtestRunListMaximumLimit = 200
	// backtestRunWaitMaximum caps how long one read may hang on; the poll is one second so a finish is seen about that
	// late at most.
	backtestRunWaitMaximum = 60 * time.Second
	backtestRunWaitPoll    = time.Second
)

// BacktestRunUseCase queues runs, follows them and carries out claimed ones.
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

// ValidateRequest judges everything a run would replay before it is queued: first whether its parts can be replayed
// together, so a clash is named as a clash, then each part.
func (u *BacktestRunUseCase) ValidateRequest(
	ctx context.Context, kind BacktestRunKindVo, request BacktestRunRequestDto,
) error {
	if _, err := NewBacktestRunCompositionDomain(request); err != nil {
		return err
	}

	if request.Portfolio != nil {
		if err := u.portfolioUseCase.Validate(
			ctx, request); err != nil {
			return err
		}
	} else if _, err := u.anyKindReplay.ValidateAll(
		ctx, kind, []BacktestRunRequestDto{request}); err != nil {
		return err
	}

	if request.ParameterSweep != nil {
		if err := u.parameterSweepUseCase.Validate(
			ctx, string(kind), request, *request.ParameterSweep); err != nil {
			return err
		}
	}
	if request.WalkForwardValidation != nil {
		return u.walkForwardValidationUseCase.Validate(string(kind), request)
	}

	return nil
}

func (u *BacktestRunUseCase) Submit(
	ctx context.Context, ownerID uint, submission BacktestRunSubmissionDto,
) (BacktestRunDto, error) {
	submitted, err := NewSubmittedBacktestRunDomain(
		ownerID, submission, u.now())
	if err != nil {
		return BacktestRunDto{}, err
	}

	saved := BacktestRun{}
	err = u.transactionRepository.Atomically(ctx,
		func(transactionContext context.Context) error {
			activeCount, countError := u.backtestRunRepository.CountActiveByOwner(
				transactionContext, ownerID)
			if countError != nil {
				return countError
			}
			if admitError := u.admission.CheckActiveCount(activeCount); admitError != nil {
				return admitError
			}

			savedRun, saveError := u.backtestRunRepository.Save(
				transactionContext, submitted.ToEntity())
			saved = savedRun

			return saveError
		})
	if err != nil {
		return BacktestRunDto{}, err
	}

	return NewBacktestRunDomain(saved).ToDto(), nil
}

func (u *BacktestRunUseCase) List(
	ctx context.Context, ownerID uint, query BacktestRunListQueryDto,
) (BacktestRunPageDto, error) {
	if query.Limit <= 0 {
		query.Limit = backtestRunListDefaultLimit
	}
	query.Limit = min(query.Limit, backtestRunListMaximumLimit)

	backtestRuns, totalCount, err := u.backtestRunRepository.ListPageByOwner(
		ctx, ownerID, query)
	if err != nil {
		return BacktestRunPageDto{}, err
	}

	runDtos := make([]BacktestRunDto, 0, len(backtestRuns))
	for _, backtestRun := range backtestRuns {
		runDtos = append(runDtos, NewBacktestRunDomain(backtestRun).ToDto())
	}

	return BacktestRunPageDto{Runs: runDtos, TotalCount: totalCount}, nil
}

// Get answers at once, or, given a wait, keeps looking once a second until the run ends or the wait is spent; a report
// is attached only to a succeeded run.
func (u *BacktestRunUseCase) Get(
	ctx context.Context, ownerID uint, id uint, wait time.Duration,
) (BacktestRunDetailDto, error) {
	deadline := u.now().Add(min(max(wait, 0), backtestRunWaitMaximum))

	for {
		backtestRun, found, err := u.backtestRunRepository.FindByOwnerAndID(
			ctx, ownerID, id)
		if err != nil {
			return BacktestRunDetailDto{}, err
		}
		if !found {
			return BacktestRunDetailDto{}, ErrBacktestRunNotFound
		}

		runDomain := NewBacktestRunDomain(backtestRun)
		if runDomain.IsActive() && u.now().Before(deadline) &&
			ctx.Err() == nil && u.waitingEnded.Err() == nil {
			u.sleep(backtestRunWaitPoll)
			continue
		}

		if runDomain.IsActive() || backtestRun.Status != string(BacktestRunSucceeded) {
			return runDomain.ToDetailDto(nil), nil
		}

		result, hasResult, err := u.backtestRunResultRepository.FindByRun(
			ctx, backtestRun.ID)
		if err != nil {
			return BacktestRunDetailDto{}, err
		}
		if !hasResult {
			return runDomain.ToDetailDto(nil), nil
		}
		resultDto := result.ToDto()

		return runDomain.ToDetailDto(&resultDto), nil
	}
}

// Cancel ends a queued or running run of this owner; a runner on this replica is stopped at once, one elsewhere at its
// next status check.
func (u *BacktestRunUseCase) Cancel(
	ctx context.Context, ownerID uint, id uint,
) (BacktestRunDto, error) {
	backtestRun, found, err := u.backtestRunRepository.FindByOwnerAndID(
		ctx, ownerID, id)
	if err != nil {
		return BacktestRunDto{}, err
	}
	if !found {
		return BacktestRunDto{}, ErrBacktestRunNotFound
	}

	cancelled, err := NewBacktestRunDomain(backtestRun).Cancelled(
		u.now())
	if err != nil {
		return BacktestRunDto{}, err
	}

	wasActive, err := u.backtestRunRepository.CancelIfActive(
		ctx, cancelled.ToEntity())
	if err != nil {
		return BacktestRunDto{}, err
	}
	// Ended between the read and the write, which is the same refusal as reading it ended.
	if !wasActive {
		return BacktestRunDto{}, ErrBacktestRunAlreadyEnded
	}
	if runner, isRunningHere := u.runners.ByRunID(id); isRunningHere {
		runner.cancel()
	}

	return cancelled.ToDto(), nil
}

// RunClaimedBacktests takes queued runs until every worker place is filled or the queue is empty, and returns how many
// it started.
func (u *BacktestRunUseCase) RunClaimedBacktests(ctx context.Context) (int, error) {
	startedCount := 0
	for u.RunningCount() < u.settings.WorkerCount {
		started, err := u.ClaimAndRun(ctx)
		if err != nil || !started {
			return startedCount, err
		}
		startedCount++
	}

	return startedCount, nil
}

// ClaimAndRun starts the oldest queued run, returning false when none waits.
func (u *BacktestRunUseCase) ClaimAndRun(ctx context.Context) (bool, error) {
	claimed := BacktestRunDomain{}
	wasClaimed := false
	err := u.transactionRepository.Atomically(ctx,
		func(transactionContext context.Context) error {
			queued, found, lockError := u.backtestRunRepository.LockOldestQueued(transactionContext)
			if lockError != nil || !found {
				return lockError
			}

			claimed = NewBacktestRunDomain(queued).Claimed(
				u.settings.ReplicaName, u.now())
			wasClaimed = true

			return u.backtestRunRepository.SaveClaim(transactionContext, claimed.ToEntity())
		})
	if err != nil || !wasClaimed {
		return false, err
	}

	runner := newBacktestRunner(u, claimed)
	u.runners.Add(claimed.ToEntity().ID, runner)
	go runner.run()

	return true, nil
}

func (u *BacktestRunUseCase) StopWaiting() {
	u.endWaiting()
}

func (u *BacktestRunUseCase) RunningCount() int {
	return u.runners.Count()
}

// StopRunners cuts off every run this replica is replaying and returns once each is marked interrupted, so a graceful
// stop leaves nothing looking in flight; it must not race a claim.
func (u *BacktestRunUseCase) StopRunners() {
	for _, runner := range u.runners.List() {
		runner.interrupt()
	}
	u.runners.WaitUntilEnded()
}

// FailInterruptedWork fails runs left running by replicas no longer alive; queued runs are untouched, since any replica
// can still take them.
func (u *BacktestRunUseCase) FailInterruptedWork(
	ctx context.Context, liveReplicaNames []string,
) (int, error) {
	return u.backtestRunRepository.FailRunningOutside(
		ctx, liveReplicaNames, BacktestRunInterruptedReason,
		u.now())
}

func (u *BacktestRunUseCase) DeleteExpiredRuns(ctx context.Context) (int, error) {
	return u.backtestRunRepository.DeleteFinishedBefore(
		ctx, u.now().Add(-u.settings.Retention))
}

// replayClaimed is the one report a run ends with: a walk-forward validation's windows, a sweep's matrix, a portfolio's
// shared report or a single replay's.
func (u *BacktestRunUseCase) replayClaimed(
	ctx context.Context, claimedRun BacktestRunDomain, progress indicator.IReplayProgressSink,
) (BacktestRunResultDto, error) {
	kind, request := claimedRun.Kind(), claimedRun.Request()

	switch {
	case request.WalkForwardValidation != nil:
		resultDto, err := u.walkForwardValidationUseCase.Run(
			ctx,
			WalkForwardValidationRequestDto{
				Kind:          string(kind),
				Request:       request,
				SubmittedAt:   claimedRun.ToEntity().SubmittedAt,
				TimeAllowance: u.settings.ParameterSweepTimeAllowance,
			}, windowProgressSink{whole: progress, barsPerWindow: u.settings.ProgressWriteEveryBars})

		return BacktestRunResultDto{WalkForwardValidation: &resultDto}, err
	case request.ParameterSweep != nil:
		resultDto, err := u.parameterSweepUseCase.Run(ctx,
			ParameterSweepRequestDto{
				Kind:          string(kind),
				Request:       request,
				Sweep:         *request.ParameterSweep,
				TimeAllowance: u.settings.ParameterSweepTimeAllowance,
			}, progress)

		return BacktestRunResultDto{ParameterSweep: &resultDto}, err
	case request.Portfolio != nil:
		resultDto, err := u.portfolioUseCase.Run(ctx,
			BacktestPortfolioRequestDto{Request: request, TimeAllowance: u.settings.TimeAllowance}, progress)

		return BacktestRunResultDto{Spot: &resultDto}, err
	default:
		return u.anyKindReplay.Replay(
			ctx, kind, request, u.settings.TimeAllowance, progress)
	}
}
