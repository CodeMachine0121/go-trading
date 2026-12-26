package _interface

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
)

//go:generate go tool mockgen -source=i_strategy_bot_reference_reader.go -destination=mocks/mock_i_strategy_bot_reference_reader.go -package=mocks

// IStrategyBotReferenceReader tells which strategy bots still follow a trading strategy.
type IStrategyBotReferenceReader interface {
	// ReadReferencesTo counts every bot following the trading strategy and names the running ones.
	ReadReferencesTo(executionContext context.Context, tradingStrategyID uint) (dto.TradingStrategyReferencesDto, error)
}
