package backtest

import (
	"context"
	"time"
)

//go:generate go tool mockgen -source=i_backtest_run_repository.go -destination=i_backtest_run_repository_mock.go -package=backtest -self_package=github.com/CodeMachine0121/go-trading/internal/backtest -mock_names=IBacktestRunRepository=MockBacktestRunRepository

// IBacktestRunRepository keeps the runs replicas claim and callers poll; the conditional writes guard against a run cancelled or swept while its replica still writes to it.
type IBacktestRunRepository interface {
	Save(executionContext context.Context, backtestRun BacktestRun) (BacktestRun, error)
	FindOneOwned(executionContext context.Context, ownerID uint, id uint) (BacktestRun, bool, error)
	FindPageByOwner(
		executionContext context.Context, ownerID uint, query BacktestRunListQueryDto,
	) ([]BacktestRun, int64, error)
	CountActiveByOwner(executionContext context.Context, ownerID uint) (int, error)
	// LockOldestQueued reads the oldest queued run and locks it until the surrounding transaction ends, skipping runs another replica holds, so two replicas never claim the same run.
	LockOldestQueued(executionContext context.Context) (BacktestRun, bool, error)
	SaveClaim(executionContext context.Context, backtestRun BacktestRun) error
	// UpdateIfRunning writes the run's progress or ending only while it is still running under the same replica, and says whether it was.
	UpdateIfRunning(executionContext context.Context, backtestRun BacktestRun) (bool, error)
	CancelIfActive(executionContext context.Context, backtestRun BacktestRun) (bool, error)
	FailRunningOutside(
		executionContext context.Context, liveReplicaNames []string, reason string, finishedAt time.Time,
	) (int, error)
	DeleteFinishedBefore(executionContext context.Context, cutoff time.Time) (int, error)
}
