package _interface

import (
	"context"
)

//go:generate go tool mockgen -source=i_trading_strategy_name_reader.go -destination=mocks/mock_i_trading_strategy_name_reader.go -package=mocks

// ITradingStrategyNameReader names the trading strategies that compute with a strategy script.
type ITradingStrategyNameReader interface {
	ReadNamesUsingStrategyScript(executionContext context.Context, strategyScriptID uint) ([]string, error)
}
