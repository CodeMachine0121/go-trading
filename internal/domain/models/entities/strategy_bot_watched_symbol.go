package entities

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// StrategyBotWatchedSymbol is one symbol a bot applies its trading strategy to, with everything the bot remembers about that symbol alone.
type StrategyBotWatchedSymbol struct {
	ID            uint   `gorm:"column:id;primaryKey"`
	StrategyBotID uint   `gorm:"column:strategy_bot_id;not null;uniqueIndex:idx_strategy_bot_watched_symbols_bot_symbol,priority:1"`
	Symbol        string `gorm:"column:symbol;size:64;not null;uniqueIndex:idx_strategy_bot_watched_symbols_bot_symbol,priority:2"`
	// AllocationPercentage is this symbol's share of the bot's total capital; the default of 100 is what every symbol used before shares existed, so a column added to old rows keeps their meaning until the upgrade splits them.
	AllocationPercentage decimal.Decimal `gorm:"column:allocation_percentage;type:numeric(38,18);not null;default:100"`
	// LastSentSignal is cleared on start so the first conclusion after starting is always sent.
	LastSentSignal string `gorm:"column:last_sent_signal;size:16;not null;default:''"`
	// LastSentRoundDueAt names the round whose message carried LastSentSignal, so a message given up forgets the signal only if no later round has said it since.
	LastSentRoundDueAt *time.Time `gorm:"column:last_sent_round_due_at;type:timestamptz"`
	// LastOpinion is the latest buy, sell or hold this symbol concluded (a conflict leaves it alone); cleared on start, it decides whether returning to hold is news.
	LastOpinion string `gorm:"column:last_opinion;size:16;not null;default:''"`
	// Conflicting is not a halt; it clears on the next non-conflicting round.
	Conflicting bool `gorm:"column:conflicting;not null;default:false"`
	// HaltReason is empty unless the system stopped watching this symbol alone; the bot keeps running its other symbols.
	HaltReason string `gorm:"column:halt_reason;size:32;not null;default:''"`
	// AutoOrderPosition* is what the bot opened on this symbol with auto orders and has not closed: a direction (empty when flat), a quantity and the protective orders guarding it.
	AutoOrderPositionDirection  string          `gorm:"column:auto_order_position_direction;size:8;not null;default:''"`
	AutoOrderPositionQuantity   decimal.Decimal `gorm:"column:auto_order_position_quantity;type:numeric(38,18);not null;default:0"`
	AutoOrderStopLossClientID   string          `gorm:"column:auto_order_stop_loss_client_id;size:64;not null;default:''"`
	AutoOrderTakeProfitClientID string          `gorm:"column:auto_order_take_profit_client_id;size:64;not null;default:''"`
	CreatedAt                   time.Time       `gorm:"column:created_at;type:timestamptz;not null"`
}

func (strategyBotWatchedSymbol StrategyBotWatchedSymbol) TableName() string {
	return "StrategyBotWatchedSymbols"
}

func (strategyBotWatchedSymbol StrategyBotWatchedSymbol) ToAutoOrderPositionVo() autoorder.AutoOrderPositionVo {
	return autoorder.AutoOrderPositionVo{
		Direction:          position.TargetPositionVo(strategyBotWatchedSymbol.AutoOrderPositionDirection),
		Quantity:           strategyBotWatchedSymbol.AutoOrderPositionQuantity,
		StopLossClientID:   strategyBotWatchedSymbol.AutoOrderStopLossClientID,
		TakeProfitClientID: strategyBotWatchedSymbol.AutoOrderTakeProfitClientID,
	}
}

// ToDto shows the auto-order position only on contract bots, the only ones that open positions.
func (strategyBotWatchedSymbol StrategyBotWatchedSymbol) ToDto(marketDataKind string) dto.StrategyBotWatchedSymbolDto {
	watchedSymbolDto := dto.StrategyBotWatchedSymbolDto{
		Symbol:               strategyBotWatchedSymbol.Symbol,
		AllocationPercentage: strategyBotWatchedSymbol.AllocationPercentage,
		LastSentSignal:       strategyBotWatchedSymbol.LastSentSignal,
		LastOpinion:          strategyBotWatchedSymbol.LastOpinion,
		Conflicting:          strategyBotWatchedSymbol.Conflicting,
		HaltReason:           strategyBotWatchedSymbol.HaltReason,
	}
	if marketDataKind == string(market.MarketDataKindContractKCandle) {
		watchedSymbolDto.AutoOrderPosition = &autoorder.AutoOrderPositionDto{
			Direction: strategyBotWatchedSymbol.AutoOrderPositionDirection,
			Quantity:  strategyBotWatchedSymbol.AutoOrderPositionQuantity,
		}
	}

	return watchedSymbolDto
}
