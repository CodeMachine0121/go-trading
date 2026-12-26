package entities

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

// StrategyBot is one standing bot following a trading strategy on the symbols it watches; its run state is persisted so it survives restarts.
type StrategyBot struct {
	ID uint `gorm:"column:id;primaryKey"`
	// OwnerID is never on the rewrite column list, so a bot cannot change hands.
	OwnerID uint   `gorm:"column:owner_id;not null;index:idx_strategy_bots_owner;uniqueIndex:idx_strategy_bots_owner_name"`
	Name    string `gorm:"column:name;size:128;not null;uniqueIndex:idx_strategy_bots_owner_name"`
	// MarketDataKind is fixed at creation; blank rows predate the choice and are K candle bots.
	MarketDataKind string `gorm:"column:market_data_kind;size:32;not null;default:kCandle"`
	// TradingStrategyID has no foreign key because existing rows carried zero during the migration; deleting a followed strategy is refused a layer up instead.
	TradingStrategyID uint `gorm:"column:trading_strategy_id;not null;default:0;index:idx_strategy_bots_trading_strategy"`
	// TriggerIntervalMinutes is in minutes because the finest candle is one minute.
	TriggerIntervalMinutes int `gorm:"column:trigger_interval_minutes;not null"`
	// PositionPlanCapital of zero means the bot has no position plan; all plan fields default to zero so older bots read as planless.
	PositionPlanCapital     decimal.Decimal `gorm:"column:position_plan_capital;type:numeric(38,18);not null;default:0"`
	PositionPlanSizingMode  string          `gorm:"column:position_plan_sizing_mode;size:16;not null;default:''"`
	PositionPlanSizingValue decimal.Decimal `gorm:"column:position_plan_sizing_value;type:numeric(38,18);not null;default:0"`
	// Either exit percentage may be left out on its own.
	PositionPlanStopLossPercentage   decimal.Decimal `gorm:"column:position_plan_stop_loss_percentage;type:numeric(38,18);not null;default:0"`
	PositionPlanTakeProfitPercentage decimal.Decimal `gorm:"column:position_plan_take_profit_percentage;type:numeric(38,18);not null;default:0"`
	// PositionPlanLeverage is always zero for spot bots; it uses a new column so stale spot-era values in the retired position_plan_leverage column are never read.
	PositionPlanLeverage decimal.Decimal `gorm:"column:position_plan_contract_leverage;type:numeric(38,18);not null;default:0"`
	// RunState is indexed with NextRunAt for the scheduler's "running and due" scan.
	RunState string `gorm:"column:run_state;size:16;not null;index:idx_strategy_bots_run_state_next_run_at,priority:1"`
	// NextRunAt is measured from the last actual round, so missed rounds are never made up.
	NextRunAt time.Time `gorm:"column:next_run_at;type:timestamptz;index:idx_strategy_bots_run_state_next_run_at,priority:2"`
	// HaltReason is empty unless the system stopped this whole bot itself; a single symbol's halt lives on that watched symbol.
	HaltReason string `gorm:"column:halt_reason;size:32;not null;default:''"`
	// RoundClaimedBy and RoundClaimedUntil say which replica is running this bot's round and until when; a claim past its time is free to take, so a replica that dies mid-round never strands its bot.
	RoundClaimedBy    string     `gorm:"column:round_claimed_by;size:255;not null;default:''"`
	RoundClaimedUntil *time.Time `gorm:"column:round_claimed_until;type:timestamptz"`
	// AutoOrderEnabled is off for every existing bot; neither Save nor UpdateRunState names it, so only the switch routes change it.
	AutoOrderEnabled bool `gorm:"column:auto_order_enabled;not null;default:false"`
	// AutoOrderEntrySlippageTolerancePercentage is how far, in percent of the reference price, an auto order's entry limit may sit from it; the default reaches existing rows when the column is added.
	AutoOrderEntrySlippageTolerancePercentage decimal.Decimal `gorm:"column:auto_order_entry_slippage_tolerance_percentage;type:numeric(38,18);not null;default:0.1"`
	// ContractTradingMode is the contract trading mode the bot's trading direction comes to; blank on spot bots, and on contract bots only until the upgrade copies it from their trading strategy.
	ContractTradingMode string `gorm:"column:contract_trading_mode;size:32;not null;default:''"`
	// The notification switches are stored so that false is every one's default, so a create never trades an owner's choice for a column default; a bot with all three false notifies of buy and sell, not of hold.
	MutesBuyNotification  bool      `gorm:"column:mutes_buy_notification;not null;default:false"`
	MutesSellNotification bool      `gorm:"column:mutes_sell_notification;not null;default:false"`
	SendsHoldNotification bool      `gorm:"column:sends_hold_notification;not null;default:false"`
	CreatedAt             time.Time `gorm:"column:created_at;type:timestamptz;not null"`
	UpdatedAt             time.Time `gorm:"column:updated_at;type:timestamptz;not null"`

	// WatchedSymbols are read in the order they were added.
	WatchedSymbols []StrategyBotWatchedSymbol `gorm:"foreignKey:StrategyBotID;constraint:fk_StrategyBots_watched_symbols,OnDelete:CASCADE"`

	Owner user.User `gorm:"foreignKey:OwnerID;constraint:fk_StrategyBots_owner,OnDelete:CASCADE"`
	// TradingStrategy has no constraint so it adds no foreign key; see TradingStrategyID.
	TradingStrategy tradingstrategy.TradingStrategy `gorm:"foreignKey:TradingStrategyID;references:ID;constraint:-"`
	// RunRecords is declared only so deleting a bot cascades to its history.
	RunRecords []StrategyBotRunRecord `gorm:"foreignKey:StrategyBotID;constraint:fk_StrategyBots_run_records,OnDelete:CASCADE"`
	// PendingMessages is declared only so deleting a bot drops what it has not said yet.
	PendingMessages []pendingmessage.PendingMessage `gorm:"foreignKey:StrategyBotID;constraint:fk_StrategyBots_pending_messages,OnDelete:CASCADE"`
	// ContractAutoOrders is declared only so deleting a bot drops the orders it has not carried out.
	ContractAutoOrders []autoorder.ContractAutoOrder `gorm:"foreignKey:StrategyBotID;constraint:fk_StrategyBots_contract_auto_orders,OnDelete:CASCADE"`
}

// WatchedSymbol finds one of the bot's watched symbols; false when the bot does not watch it.
func (strategyBot StrategyBot) WatchedSymbol(symbol string) (StrategyBotWatchedSymbol, bool) {
	for _, watchedSymbol := range strategyBot.WatchedSymbols {
		if watchedSymbol.Symbol == symbol {
			return watchedSymbol, true
		}
	}

	return StrategyBotWatchedSymbol{}, false
}

func (strategyBot StrategyBot) Symbols() []string {
	symbols := make([]string, 0, len(strategyBot.WatchedSymbols))
	for _, watchedSymbol := range strategyBot.WatchedSymbols {
		symbols = append(symbols, watchedSymbol.Symbol)
	}

	return symbols
}

// CapitalAllocationDtos are the shares the bot's watched symbols hold now.
func (strategyBot StrategyBot) CapitalAllocationDtos() []dto.StrategyBotCapitalAllocationDto {
	capitalAllocations := make([]dto.StrategyBotCapitalAllocationDto, 0, len(strategyBot.WatchedSymbols))
	for _, watchedSymbol := range strategyBot.WatchedSymbols {
		capitalAllocations = append(capitalAllocations, dto.StrategyBotCapitalAllocationDto{
			Symbol: watchedSymbol.Symbol, AllocationPercentage: watchedSymbol.AllocationPercentage,
		})
	}

	return capitalAllocations
}

func (strategyBot StrategyBot) PositionPlanSettingsDto() dto.PositionPlanSettingsDto {
	return dto.PositionPlanSettingsDto{
		Capital:              strategyBot.PositionPlanCapital,
		SizingMode:           strategyBot.PositionPlanSizingMode,
		SizingValue:          strategyBot.PositionPlanSizingValue,
		StopLossPercentage:   strategyBot.PositionPlanStopLossPercentage,
		TakeProfitPercentage: strategyBot.PositionPlanTakeProfitPercentage,
		Leverage:             strategyBot.PositionPlanLeverage,
	}
}

func (strategyBot StrategyBot) TableName() string {
	return "StrategyBots"
}

// ToDto reads the trading strategy name through the association so a rename is always reflected.
func (strategyBot StrategyBot) ToDto() dto.StrategyBotDto {
	marketDataKind := strategyBot.MarketDataKind
	if marketDataKind == "" {
		marketDataKind = string(market.MarketDataKindKCandle)
	}

	watchedSymbolDtos := make([]dto.StrategyBotWatchedSymbolDto, 0, len(strategyBot.WatchedSymbols))
	for _, watchedSymbol := range strategyBot.WatchedSymbols {
		watchedSymbolDtos = append(watchedSymbolDtos, watchedSymbol.ToDto(marketDataKind))
	}

	return dto.StrategyBotDto{
		ID:                     strategyBot.ID,
		OwnerID:                strategyBot.OwnerID,
		Name:                   strategyBot.Name,
		WatchedSymbols:         watchedSymbolDtos,
		MarketDataKind:         marketDataKind,
		TriggerIntervalMinutes: strategyBot.TriggerIntervalMinutes,
		PositionPlan:           strategyBot.PositionPlanSettingsDto(),
		NextRunAt:              strategyBot.NextRunAt.UTC(),
		TradingStrategyID:      strategyBot.TradingStrategyID,
		TradingStrategyName:    strategyBot.TradingStrategy.Name,
		RunState:               strategyBot.RunState,
		HaltReason:             strategyBot.HaltReason,
		AutoOrderEnabled:       strategyBot.AutoOrderEnabled,
		AutoOrderEntrySlippageTolerancePercentage: strategyBot.AutoOrderEntrySlippageTolerancePercentage,
		TradingDirections:                         strategyBot.tradingDirections(marketDataKind),
		ContractTradingMode:                       strategyBot.contractTradingMode(marketDataKind),
		Notifications:                             strategyBot.NotificationsDto(),
		CreatedAt:                                 strategyBot.CreatedAt.UTC(),
		UpdatedAt:                                 strategyBot.UpdatedAt.UTC(),
	}
}

// NotificationsDto turns the stored switches back into which conclusions are announced.
func (strategyBot StrategyBot) NotificationsDto() dto.StrategyBotNotificationsDto {
	return dto.StrategyBotNotificationsDto{
		Buy:  !strategyBot.MutesBuyNotification,
		Sell: !strategyBot.MutesSellNotification,
		Hold: strategyBot.SendsHoldNotification,
	}
}

// contractTradingMode reads a contract bot not yet upgraded as long-short, the mode nothing said means; spot bots have none.
func (strategyBot StrategyBot) contractTradingMode(marketDataKind string) string {
	if marketDataKind != string(market.MarketDataKindContractKCandle) {
		return ""
	}
	if strategyBot.ContractTradingMode == "" {
		return string(position.ContractTradingModeLongShort)
	}

	return strategyBot.ContractTradingMode
}

// tradingDirections are shown only for contract bots.
func (strategyBot StrategyBot) tradingDirections(marketDataKind string) []string {
	if marketDataKind != string(market.MarketDataKindContractKCandle) {
		return nil
	}

	tradingDirections := []string{}
	for _, tradingDirection := range position.ContractTradingModeVo(strategyBot.contractTradingMode(marketDataKind)).TradingDirections() {
		tradingDirections = append(tradingDirections, string(tradingDirection))
	}

	return tradingDirections
}

// ToAutoOrderBotVo is the bot as its auto orders on one symbol see it.
func (strategyBot StrategyBot) ToAutoOrderBotVo(symbol string) autoorder.AutoOrderBotVo {
	watchedSymbol, _ := strategyBot.WatchedSymbol(symbol)

	return autoorder.AutoOrderBotVo{
		ID:                               strategyBot.ID,
		OwnerID:                          strategyBot.OwnerID,
		Name:                             strategyBot.Name,
		IsRunning:                        strategyBot.RunState == string(vo.StrategyBotRunning),
		AutoOrderEnabled:                 strategyBot.AutoOrderEnabled,
		TriggerIntervalMinutes:           strategyBot.TriggerIntervalMinutes,
		EntrySlippageTolerancePercentage: strategyBot.AutoOrderEntrySlippageTolerancePercentage,
		Symbol:                           symbol,
		Position:                         watchedSymbol.ToAutoOrderPositionVo(),
	}
}
