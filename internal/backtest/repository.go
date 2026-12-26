package backtest

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=backtest -self_package=github.com/CodeMachine0121/go-trading/internal/backtest -mock_names=IBacktestRunRepository=MockBacktestRunRepository,IBacktestRunResultRepository=MockBacktestRunResultRepository,ITradingSymbolReader=MockTradingSymbolReader,IContractTradingSymbolReader=MockContractTradingSymbolReader,ITransactionRepository=MockTransactionRepository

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

type IBacktestRunResultRepository interface {
	Save(executionContext context.Context, result BacktestRunResult) error
	FindOne(executionContext context.Context, backtestRunID uint) (BacktestRunResult, bool, error)
}

// ITradingSymbolReader tells a spot replay which market its symbol trades on.
type ITradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the symbol.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error)
}

// IContractTradingSymbolReader tells a contract replay what the venue allows for its contract.
type IContractTradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the contract.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error)
}

// ITransactionRepository makes writes to several repositories land together or not at all; the work receives a context that carries the transaction, and only repositories reading it take part.
type ITransactionRepository interface {
	// Atomically runs work in one transaction, rolled back when work returns an error; inside another, it joins that one.
	Atomically(executionContext context.Context, work func(transactionContext context.Context) error) error
}
