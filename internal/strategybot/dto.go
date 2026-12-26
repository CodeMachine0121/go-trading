package strategybot

import (
	"time"

	"github.com/shopspring/decimal"
)

// StrategyBotDto includes run state so a bot list can show which bots need attention without
// extra requests.
type StrategyBotDto struct {
	ID uint `json:"id"`
	// OwnerID is never serialized; rounds use it to act as the owner since no user is signed in.
	OwnerID uint   `json:"-"`
	Name    string `json:"name"`
	// WatchedSymbols are the symbols the bot applies its trading strategy to, in the order they were added, each with its own state.
	WatchedSymbols []StrategyBotWatchedSymbolDto `json:"watchedSymbols"`
	// MarketDataKind is kCandle or contractKCandle and never changes after creation.
	MarketDataKind         string `json:"marketDataKind"`
	TriggerIntervalMinutes int    `json:"triggerIntervalMinutes"`
	// PositionPlan with zero capital suggests nothing, which is how bots stored before
	// position plans read.
	PositionPlan PositionPlanSettingsDto `json:"positionPlan"`
	// NextRunAt is never serialized; a finishing round checks it so it does not overwrite a
	// restart that happened mid-round.
	NextRunAt time.Time `json:"-"`
	// TradingStrategyName is read through the association so renames are reflected.
	TradingStrategyID   uint   `json:"tradingStrategyId"`
	TradingStrategyName string `json:"tradingStrategyName"`
	RunState            string `json:"runState"`
	// HaltReason is empty when running or stopped by the owner; a single symbol's halt is on that watched symbol.
	HaltReason string `json:"haltReason,omitempty"`
	// AutoOrderEnabled lets a running contract bot open and close positions with its owner's Binance trading key; on spot bots it has no effect yet.
	AutoOrderEnabled bool `json:"autoOrderEnabled"`
	// AutoOrderEntrySlippageTolerancePercentage is in percent: 0.1 lets an auto order's entry limit sit up to 0.1% from the reference price.
	AutoOrderEntrySlippageTolerancePercentage decimal.Decimal `json:"autoOrderEntrySlippageTolerancePercentage"`
	// TradingDirections are long and/or short; omitted for spot bots, which only go long.
	TradingDirections []string `json:"tradingDirections,omitempty"`
	// ContractTradingMode is what the trading direction comes to, for rounds and auto orders; blank on spot bots.
	ContractTradingMode string                      `json:"-"`
	Notifications       StrategyBotNotificationsDto `json:"notifications"`
	CreatedAt           time.Time                   `json:"createdAt"`
	UpdatedAt           time.Time                   `json:"updatedAt"`
}

// Symbols lists the watched symbols in the bot's order.
func (strategyBotDto StrategyBotDto) Symbols() []string {
	symbols := make([]string, 0, len(strategyBotDto.WatchedSymbols))
	for _, watchedSymbolDto := range strategyBotDto.WatchedSymbols {
		symbols = append(symbols, watchedSymbolDto.Symbol)
	}

	return symbols
}

// StrategyBotWriteDto is unvalidated input shared by create and rewrite; ID is zero on
// create and OwnerID comes from the signed-in user.
type StrategyBotWriteDto struct {
	ID      uint
	OwnerID uint
	Name    string
	// Symbols is the complete list the bot watches after this write, in the owner's order.
	Symbols []string
	// MarketDataKind blank means kCandle on create and unchanged on rewrite.
	MarketDataKind string
	// TradingStrategyID must name one of the caller's own trading strategies.
	TradingStrategyID      uint
	TriggerIntervalMinutes int
	// PositionPlan counts as unset when capital is empty.
	PositionPlan PositionPlanSettingsDto
	// CapitalAllocations empty means none given: the stored shares are kept when the symbols are unchanged, otherwise the capital is split equally.
	CapitalAllocations []StrategyBotCapitalAllocationDto
	// RetainedCapitalAllocations are the stored bot's shares, filled in on rewrite.
	RetainedCapitalAllocations []StrategyBotCapitalAllocationDto
	// DeclaredLeverage is validated only on input, not in the per-round plan, so bots saved
	// before the rule existed keep running; spot bots carry it only to be refused.
	DeclaredLeverage decimal.Decimal
	// AutoOrderEntrySlippageTolerancePercentage left out means the default on create and the stored value on rewrite.
	AutoOrderEntrySlippageTolerancePercentage decimal.NullDecimal
	// TradingDirections nil means not said: long and short on create, the retained ones on rewrite; spot bots must leave it out.
	TradingDirections *[]string
	// RetainedContractTradingMode is the stored bot's mode, filled in on rewrite.
	RetainedContractTradingMode string
	// Notifications left out are the defaults on create and the retained settings on rewrite.
	Notifications StrategyBotNotificationsWriteDto
	// RetainedNotifications are the stored bot's settings, filled in on rewrite.
	RetainedNotifications *StrategyBotNotificationsDto
}
