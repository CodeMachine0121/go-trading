package strategyscript

import (
	"context"
)

//go:generate go tool mockgen -source=i_trading_strategy_name_reader.go -destination=i_trading_strategy_name_reader_mock.go -package=strategyscript -self_package=github.com/CodeMachine0121/go-trading/internal/strategyscript -mock_names=ITradingStrategyNameReader=MockTradingStrategyNameReader

// ITradingStrategyNameReader names the trading strategies that compute with a strategy script.
type ITradingStrategyNameReader interface {
	ReadNamesUsingStrategyScript(executionContext context.Context, strategyScriptID uint) ([]string, error)
}
