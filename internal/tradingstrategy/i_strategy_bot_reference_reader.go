package tradingstrategy

import (
	"context"
)

//go:generate go tool mockgen -source=i_strategy_bot_reference_reader.go -destination=i_strategy_bot_reference_reader_mock.go -package=tradingstrategy -self_package=github.com/CodeMachine0121/go-trading/internal/tradingstrategy -mock_names=IStrategyBotReferenceReader=MockStrategyBotReferenceReader

// IStrategyBotReferenceReader tells which strategy bots still follow a trading strategy.
type IStrategyBotReferenceReader interface {
	// ReadReferencesTo counts every bot following the trading strategy and names the running ones.
	ReadReferencesTo(executionContext context.Context, tradingStrategyID uint) (TradingStrategyReferencesDto, error)
}
