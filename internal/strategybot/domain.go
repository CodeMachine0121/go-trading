package strategybot

import (
	"errors"
	"fmt"
	"slices"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// StrategyBotDomain is a validated bot being saved; it only checks that one trading strategy is named (ownership is the use case's job) and knows nothing about run state (see StrategyBotRunStateDomain).
type StrategyBotDomain struct {
	id                     uint
	ownerID                uint
	name                   string
	symbols                []string
	marketDataKind         market.MarketDataKindDomain
	tradingStrategyID      uint
	triggerIntervalMinutes int
	positionPlan           PositionPlanDomain
	capitalAllocation      StrategyBotCapitalAllocationDomain
	// leverage is one or more for contract bots and zero for spot bots.
	leverage                         decimal.Decimal
	entrySlippageTolerancePercentage decimal.Decimal
	tradingDirection                 StrategyBotTradingDirectionDomain
	notifications                    StrategyBotNotificationDomain
}

// NewStrategyBotDomain refuses the first rule broken, in the order the owner fills the form in.
func NewStrategyBotDomain(writeDto StrategyBotWriteDto) (StrategyBotDomain, error) {
	if writeDto.OwnerID == 0 {
		return StrategyBotDomain{}, fmt.Errorf("%w: 策略機器人必須屬於一位使用者", ErrStrategyBotValidation)
	}

	name, nameError := NewStrategyBotNameDomain(writeDto.Name)
	if nameError != nil {
		return StrategyBotDomain{}, nameError
	}

	symbols, symbolsError := NewStrategyBotSymbolsDomain(writeDto.Symbols)
	if symbolsError != nil {
		return StrategyBotDomain{}, symbolsError
	}

	marketDataKind, kindError := market.NewMarketDataKindDomain(writeDto.MarketDataKind)
	if kindError != nil {
		return StrategyBotDomain{}, fmt.Errorf("%w: %w", ErrStrategyBotValidation, kindError)
	}

	triggerInterval, intervalError := NewStrategyBotTriggerIntervalDomain(writeDto.TriggerIntervalMinutes)
	if intervalError != nil {
		return StrategyBotDomain{}, intervalError
	}

	// Shares PositionPlanDomain with replays so bots and replays size positions identically.
	positionPlan, positionPlanError := NewPositionPlanDomain(writeDto.PositionPlan)
	if positionPlanError != nil {
		return StrategyBotDomain{}, fmt.Errorf("%w: %w", ErrStrategyBotValidation, positionPlanError)
	}

	capitalAllocation, allocationError := NewStrategyBotCapitalAllocationDomain(
		symbols.Values(), writeDto.CapitalAllocations, writeDto.RetainedCapitalAllocations)
	if allocationError != nil {
		return StrategyBotDomain{}, allocationError
	}

	// Whose strategy it is was settled when it was read.
	if writeDto.TradingStrategyID == 0 {
		return StrategyBotDomain{}, fmt.Errorf("%w: 必須指名這台機器人要用哪一份交易策略", ErrStrategyBotValidation)
	}

	leverage, leverageError := NewStrategyBotMarketDataKindDomain(marketDataKind).Leverage(writeDto.DeclaredLeverage)
	if leverageError != nil {
		return StrategyBotDomain{}, leverageError
	}

	entrySlippageTolerance, toleranceError := NewStrategyBotEntrySlippageToleranceDomain(
		writeDto.AutoOrderEntrySlippageTolerancePercentage)
	if toleranceError != nil {
		return StrategyBotDomain{}, toleranceError
	}

	tradingDirection, tradingDirectionError := NewStrategyBotTradingDirectionDomain(
		marketDataKind, writeDto.TradingDirections, writeDto.RetainedContractTradingMode)
	if tradingDirectionError != nil {
		return StrategyBotDomain{}, tradingDirectionError
	}

	return StrategyBotDomain{
		id:                               writeDto.ID,
		ownerID:                          writeDto.OwnerID,
		name:                             name.Value(),
		symbols:                          symbols.Values(),
		marketDataKind:                   marketDataKind,
		tradingStrategyID:                writeDto.TradingStrategyID,
		triggerIntervalMinutes:           triggerInterval.Minutes(),
		positionPlan:                     positionPlan,
		capitalAllocation:                capitalAllocation,
		leverage:                         leverage,
		entrySlippageTolerancePercentage: entrySlippageTolerance.Percentage(),
		tradingDirection:                 tradingDirection,
		notifications: NewStrategyBotNotificationDomainSettling(
			writeDto.Notifications, writeDto.RetainedNotifications),
	}, nil
}

// ChangesTradingDirectionOf tells whether saving this would give the stored bot a different trading direction.
func (strategyBotDomain StrategyBotDomain) ChangesTradingDirectionOf(storedBot StrategyBot) bool {
	return strategyBotDomain.tradingDirection.DiffersFrom(storedBot.ContractTradingMode)
}

// CheckFollowing refuses a trading strategy written for a different market data kind than this bot's.
func (strategyBotDomain StrategyBotDomain) CheckFollowing(tradingStrategyMarketDataKind string) error {
	tradingStrategyKind, kindError := market.NewMarketDataKindDomain(tradingStrategyMarketDataKind)
	if kindError != nil {
		return fmt.Errorf("%w: %w", ErrStrategyBotValidation, kindError)
	}

	return NewStrategyBotMarketDataKindDomain(strategyBotDomain.marketDataKind).CheckFollowing(tradingStrategyKind)
}

// WatchesContracts reports whether this bot trades perpetual contract bars.
func (strategyBotDomain StrategyBotDomain) WatchesContracts() bool {
	return strategyBotDomain.marketDataKind.IsContract()
}

func (strategyBotDomain StrategyBotDomain) Symbols() []string {
	return strategyBotDomain.symbols
}

// WatchedSymbolsDroppedFrom are the stored bot's watched symbols this rewrite no longer lists.
func (strategyBotDomain StrategyBotDomain) WatchedSymbolsDroppedFrom(
	storedBot StrategyBot,
) []StrategyBotWatchedSymbolDomain {
	droppedSymbols := []StrategyBotWatchedSymbolDomain{}
	for _, watchedSymbol := range storedBot.WatchedSymbols {
		if !slices.Contains(strategyBotDomain.symbols, watchedSymbol.Symbol) {
			droppedSymbols = append(droppedSymbols, NewStrategyBotWatchedSymbolDomain(watchedSymbol))
		}
	}

	return droppedSymbols
}

func (strategyBotDomain StrategyBotDomain) Leverage() decimal.Decimal {
	return strategyBotDomain.leverage
}

// ToEntity uses a new bot's default run state; rewrites share it since a bot can only be rewritten while stopped.
func (strategyBotDomain StrategyBotDomain) ToEntity() StrategyBot {
	positionPlanSettings := strategyBotDomain.positionPlan.ToSettingsDto()
	notifications := strategyBotDomain.notifications.ToDto()

	watchedSymbols := make([]StrategyBotWatchedSymbol, 0, len(strategyBotDomain.symbols))
	for _, symbol := range strategyBotDomain.symbols {
		watchedSymbols = append(watchedSymbols, StrategyBotWatchedSymbol{
			StrategyBotID:        strategyBotDomain.id,
			Symbol:               symbol,
			AllocationPercentage: strategyBotDomain.capitalAllocation.PercentageOf(symbol),
		})
	}

	return StrategyBot{
		ID:                               strategyBotDomain.id,
		OwnerID:                          strategyBotDomain.ownerID,
		Name:                             strategyBotDomain.name,
		MarketDataKind:                   string(strategyBotDomain.marketDataKind.Value()),
		TradingStrategyID:                strategyBotDomain.tradingStrategyID,
		TriggerIntervalMinutes:           strategyBotDomain.triggerIntervalMinutes,
		PositionPlanCapital:              positionPlanSettings.Capital,
		PositionPlanSizingMode:           positionPlanSettings.SizingMode,
		PositionPlanSizingValue:          positionPlanSettings.SizingValue,
		PositionPlanStopLossPercentage:   positionPlanSettings.StopLossPercentage,
		PositionPlanTakeProfitPercentage: positionPlanSettings.TakeProfitPercentage,
		PositionPlanLeverage:             strategyBotDomain.leverage,
		AutoOrderEntrySlippageTolerancePercentage: strategyBotDomain.entrySlippageTolerancePercentage,
		ContractTradingMode:                       strategyBotDomain.tradingDirection.ContractTradingMode(),
		MutesBuyNotification:                      !notifications.NotifiesBuy,
		MutesSellNotification:                     !notifications.NotifiesSell,
		SendsHoldNotification:                     notifications.NotifiesHold,
		RunState:                                  string(StrategyBotStopped),
		WatchedSymbols:                            watchedSymbols,
	}
}

// ErrStrategyBotValidation is the single sentinel for every bot rule violation; the wrapped message names the rule.
var ErrStrategyBotValidation = errors.New("strategy bot validation failed")

// ErrStrategyBotNotFound also covers bots owned by someone else so identifiers can't be probed for existence.
var ErrStrategyBotNotFound = errors.New("strategy bot not found")

func StrategyBotNotFound(id uint) error {
	return fmt.Errorf("%w: 找不到識別碼為 %d 的策略機器人", ErrStrategyBotNotFound, id)
}

// ErrStrategyBotNameConflict is scoped to one owner; other owners may reuse a name.
var ErrStrategyBotNameConflict = errors.New("strategy bot name already in use")

// ErrStrategyBotRunning refuses edits mid-run so every round uses a well-defined version of the bot.
var ErrStrategyBotRunning = errors.New("strategy bot is running")

var ErrStrategyBotDeliveryNotConfigured = errors.New("strategy bot delivery not configured")

// ErrStrategyBotRunningLimitReached never stops another bot to make room.
var ErrStrategyBotRunningLimitReached = errors.New("strategy bot running limit reached")

// ErrStrategyBotAlreadyRunningARound refuses rather than queues a manual round, since a queued one would re-read the same candles.
var ErrStrategyBotAlreadyRunningARound = errors.New("strategy bot is already running a round")

// StrategyBotAlreadyRunningARound names no identifier because the caller is already looking at the bot.
func StrategyBotAlreadyRunningARound() error {
	return fmt.Errorf(
		"%w: 這台機器人正在跑一輪，等它跑完再試一次", ErrStrategyBotAlreadyRunningARound)
}

// ErrStrategyBotMarketDataStale means a contract's candles stopped arriving (e.g. it left the watchlist); the round is skipped rather than halting the bot.
var ErrStrategyBotMarketDataStale = errors.New("strategy bot market data stale")

// ErrStrategyBotAutoOrderKeyNotConfigured refuses switching auto order on before a Binance trading key is stored; switching off is never refused.
var ErrStrategyBotAutoOrderKeyNotConfigured = errors.New("strategy bot auto order needs a binance trading key")

// ErrStrategyBotAutoOrderMarketNotCovered means the stored key may not trade the bot's kind of market.
var ErrStrategyBotAutoOrderMarketNotCovered = errors.New("strategy bot auto order market not covered")

// ErrStrategyBotAutoOrderKeyChanged means the key was replaced or removed while the switch was being turned on; retrying re-checks against the current key.
var ErrStrategyBotAutoOrderKeyChanged = errors.New("strategy bot auto order key changed meanwhile")

// ErrStrategyBotAutoOrderEntryOutstanding refuses deleting a bot whose entry order still rests at the venue: with the bot gone nothing would cancel or guard it.
var ErrStrategyBotAutoOrderEntryOutstanding = errors.New("strategy bot has an entry order outstanding")

func StrategyBotAutoOrderEntryOutstanding() error {
	return fmt.Errorf("%w: 這台機器人還有一張進場單掛在幣安上，請先關掉自動下單，等它撤單後再刪除",
		ErrStrategyBotAutoOrderEntryOutstanding)
}

// ErrStrategyBotWatchedSymbolHoldsPosition refuses removing a watched symbol that still holds what auto orders opened.
var ErrStrategyBotWatchedSymbolHoldsPosition = errors.New("strategy bot watched symbol holds a position")

// ErrStrategyBotWatchedSymbolAutoOrderOutstanding refuses removing a watched symbol whose auto order is not yet done.
var ErrStrategyBotWatchedSymbolAutoOrderOutstanding = errors.New("strategy bot watched symbol has an auto order outstanding")

// ErrStrategyBotTradingDirectionAutoOrderOn refuses a new trading direction while auto orders are on; switching them off is web-only, so a plugin can never turn a bot trading real money around.
var ErrStrategyBotTradingDirectionAutoOrderOn = errors.New("strategy bot trading direction changed while auto orders are on")

// ErrStrategyBotHaltReasonUnknown means a message was given up for a reason that halts no bot; it is logged, never answered.
var ErrStrategyBotHaltReasonUnknown = errors.New("no strategy bot halts for this reason")
