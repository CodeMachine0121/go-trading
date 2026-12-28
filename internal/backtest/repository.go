package backtest

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// IBacktestRunRepository keeps the runs replicas claim and callers poll; the conditional writes guard against a run
// cancelled or swept while its replica still writes to it.
type IBacktestRunRepository interface {
	Save(ctx context.Context, backtestRun BacktestRun) (BacktestRun, error)
	FindByOwnerAndID(ctx context.Context, ownerID uint, id uint) (BacktestRun, bool, error)
	ListPageByOwner(
		ctx context.Context, ownerID uint, query BacktestRunListQueryDto,
	) ([]BacktestRun, int64, error)
	CountActiveByOwner(ctx context.Context, ownerID uint) (int, error)
	// LockOldestQueued reads the oldest queued run and locks it until the surrounding transaction ends, skipping runs
	// another replica holds, so two replicas never claim the same run.
	LockOldestQueued(ctx context.Context) (BacktestRun, bool, error)
	SaveClaim(ctx context.Context, backtestRun BacktestRun) error
	// UpdateIfRunning writes the run's progress or ending only while it is still running under the same replica, and
	// says whether it was.
	UpdateIfRunning(ctx context.Context, backtestRun BacktestRun) (bool, error)
	CancelIfActive(ctx context.Context, backtestRun BacktestRun) (bool, error)
	FailRunningOutside(
		ctx context.Context, liveReplicaNames []string, reason string, finishedAt time.Time,
	) (int, error)
	DeleteFinishedBefore(ctx context.Context, cutoff time.Time) (int, error)
}

type IBacktestRunResultRepository interface {
	Save(ctx context.Context, result BacktestRunResult) error
	FindByRun(ctx context.Context, backtestRunID uint) (BacktestRunResult, bool, error)
}

// ITradingSymbolReader tells a spot replay which market its symbol trades on.
type ITradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the symbol.
	FindBySymbol(ctx context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error)
}

// IContractTradingSymbolReader tells a contract replay what the venue allows for its contract.
type IContractTradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the contract.
	FindBySymbol(ctx context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error)
}

// ITransactionRepository makes writes to several repositories land together or not at all; the work receives a context
// that carries the transaction, and only repositories reading it take part.
type ITransactionRepository interface {
	// Atomically runs work in one transaction, rolled back when work returns an error; inside another, it joins that
	// one.
	Atomically(executionContext context.Context, work func(ctx context.Context) error) error
}
