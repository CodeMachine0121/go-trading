package backtest

import (
	"context"
)

//go:generate go tool mockgen -source=i_backtest_run_result_repository.go -destination=i_backtest_run_result_repository_mock.go -package=backtest -self_package=github.com/CodeMachine0121/go-trading/internal/backtest -mock_names=IBacktestRunResultRepository=MockBacktestRunResultRepository

type IBacktestRunResultRepository interface {
	Save(executionContext context.Context, result BacktestRunResult) error
	FindOne(executionContext context.Context, backtestRunID uint) (BacktestRunResult, bool, error)
}
