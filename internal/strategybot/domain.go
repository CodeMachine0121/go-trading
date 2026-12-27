package strategybot

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// strategyBotNameMaxLength matches the strategy script name limit.
const strategyBotNameMaxLength = 128

// strategyBotTriggerIntervalMinimumMinutes is one minute because that is the finest stored candle.
const strategyBotTriggerIntervalMinimumMinutes = 1

const strategyBotTriggerIntervalMaximumMinutes = 1440

// StrategyBotWatchedSymbolLimit caps one bot's watched symbols, since every symbol multiplies the bot's per-round script runs.
const StrategyBotWatchedSymbolLimit = 10

// strategyBotEntrySlippageToleranceDefaultPercentage is a little wider than the slippage market entries actually paid, so ordinary moves still fill.
var (
	strategyBotEntrySlippageToleranceDefaultPercentage = decimal.RequireFromString("0.1")
	strategyBotEntrySlippageToleranceMaximumPercentage = decimal.NewFromInt(5)
)

// StrategyBotDomain is a validated bot being saved; it only checks that one trading strategy is named (ownership is the application's job) and knows nothing about run state (see StrategyBotRunStateDomain).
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

func NewStrategyBotDomain(writeDto StrategyBotWriteDto) (StrategyBotDomain, error) {
	if writeDto.OwnerID == 0 {
		return StrategyBotDomain{}, fmt.Errorf(
			"%w: 策略機器人必須屬於一位使用者", ErrStrategyBotValidation)
	}

	name := strings.TrimSpace(writeDto.Name)
	if name == "" {
		return StrategyBotDomain{}, fmt.Errorf(
			"%w: 必須給策略機器人取一個名稱", ErrStrategyBotValidation)
	}

	if strings.ContainsRune(name, '\x00') {
		return StrategyBotDomain{}, fmt.Errorf(
			"%w: 機器人名稱不得包含空字元（NUL）", ErrStrategyBotValidation)
	}

	if len([]rune(name)) > strategyBotNameMaxLength {
		return StrategyBotDomain{}, fmt.Errorf(
			"%w: 機器人名稱長度上限為 %d 個字", ErrStrategyBotValidation, strategyBotNameMaxLength)
	}

	if len(writeDto.Symbols) == 0 {
		return StrategyBotDomain{}, fmt.Errorf(
			"%w: 必須指定這台機器人要盯哪些交易標的", ErrStrategyBotValidation)
	}

	if len(writeDto.Symbols) > StrategyBotWatchedSymbolLimit {
		return StrategyBotDomain{}, fmt.Errorf(
			"%w: 一台機器人最多盯 %d 個交易標的", ErrStrategyBotValidation, StrategyBotWatchedSymbolLimit)
	}

	// Validated by the shared symbol model because a mismatched symbol finds no candles and silently records every round as hold.
	symbols := make([]string, 0, len(writeDto.Symbols))
	seenSymbols := map[string]bool{}
	for _, requestedSymbol := range writeDto.Symbols {
		tradingSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(requestedSymbol))
		if symbolError != nil {
			return StrategyBotDomain{}, fmt.Errorf("%w: %w", ErrStrategyBotValidation, symbolError)
		}

		if seenSymbols[tradingSymbol.Value()] {
			return StrategyBotDomain{}, fmt.Errorf(
				"%w: 交易標的 %s 重複了", ErrStrategyBotValidation, tradingSymbol.Value())
		}
		seenSymbols[tradingSymbol.Value()] = true
		symbols = append(symbols, tradingSymbol.Value())
	}

	marketDataKind, kindError := market.NewMarketDataKindDomain(writeDto.MarketDataKind)
	if kindError != nil {
		return StrategyBotDomain{}, fmt.Errorf("%w: %w", ErrStrategyBotValidation, kindError)
	}

	if writeDto.TriggerIntervalMinutes < strategyBotTriggerIntervalMinimumMinutes {
		return StrategyBotDomain{}, fmt.Errorf(
			"%w: 觸發間隔必須大於零，最短 %d 分鐘",
			ErrStrategyBotValidation, strategyBotTriggerIntervalMinimumMinutes)
	}

	if writeDto.TriggerIntervalMinutes > strategyBotTriggerIntervalMaximumMinutes {
		return StrategyBotDomain{}, fmt.Errorf(
			"%w: 觸發間隔上限是 %d 分鐘",
			ErrStrategyBotValidation, strategyBotTriggerIntervalMaximumMinutes)
	}

	// Shares PositionPlanDomain with replays so bots and replays size positions identically.
	positionPlan, positionPlanError := NewPositionPlanDomain(writeDto.PositionPlan)
	if positionPlanError != nil {
		return StrategyBotDomain{}, fmt.Errorf(
			"%w: %w", ErrStrategyBotValidation, positionPlanError)
	}

	capitalAllocation, allocationError := NewStrategyBotCapitalAllocationDomain(
		symbols, writeDto.CapitalAllocations, writeDto.RetainedCapitalAllocations)
	if allocationError != nil {
		return StrategyBotDomain{}, allocationError
	}

	// Ownership of the named strategy is checked by the application.
	if writeDto.TradingStrategyID == 0 {
		return StrategyBotDomain{}, fmt.Errorf(
			"%w: 必須指名這台機器人要用哪一份交易策略", ErrStrategyBotValidation)
	}

	leverage, leverageError := NewStrategyBotMarketDataKindDomain(marketDataKind).Leverage(writeDto.DeclaredLeverage)
	if leverageError != nil {
		return StrategyBotDomain{}, leverageError
	}

	entrySlippageTolerancePercentage := strategyBotEntrySlippageToleranceDefaultPercentage
	if writeDto.AutoOrderEntrySlippageTolerancePercentage.Valid {
		entrySlippageTolerancePercentage = writeDto.AutoOrderEntrySlippageTolerancePercentage.Decimal
	}
	if entrySlippageTolerancePercentage.IsNegative() ||
		entrySlippageTolerancePercentage.GreaterThan(strategyBotEntrySlippageToleranceMaximumPercentage) {
		return StrategyBotDomain{}, fmt.Errorf(
			"%w: 進場滑價容忍度必須介於 0 到 %s 之間（單位：%%）",
			ErrStrategyBotValidation, strategyBotEntrySlippageToleranceMaximumPercentage.String())
	}

	tradingDirection, tradingDirectionError := NewStrategyBotTradingDirectionDomain(
		marketDataKind, writeDto.TradingDirections, writeDto.RetainedContractTradingMode)
	if tradingDirectionError != nil {
		return StrategyBotDomain{}, tradingDirectionError
	}

	return StrategyBotDomain{
		id:                               writeDto.ID,
		ownerID:                          writeDto.OwnerID,
		name:                             name,
		symbols:                          symbols,
		marketDataKind:                   marketDataKind,
		tradingStrategyID:                writeDto.TradingStrategyID,
		triggerIntervalMinutes:           writeDto.TriggerIntervalMinutes,
		positionPlan:                     positionPlan,
		capitalAllocation:                capitalAllocation,
		leverage:                         leverage,
		entrySlippageTolerancePercentage: entrySlippageTolerancePercentage,
		tradingDirection:                 tradingDirection,
		notifications: NewStrategyBotNotificationDomainSettling(
			writeDto.Notifications, writeDto.RetainedNotifications),
	}, nil
}

// ChangesTradingDirectionOf tells whether saving this would give the stored bot a different trading direction.
func (strategyBotDomain StrategyBotDomain) ChangesTradingDirectionOf(storedBot StrategyBot) bool {
	return strategyBotDomain.tradingDirection.Differs(storedBot.ContractTradingMode)
}

// RequireFollowing refuses a trading strategy written for a different market data kind than this bot's.
func (strategyBotDomain StrategyBotDomain) RequireFollowing(tradingStrategyMarketDataKind string) error {
	tradingStrategyKind, kindError := market.NewMarketDataKindDomain(tradingStrategyMarketDataKind)
	if kindError != nil {
		return fmt.Errorf("%w: %w", ErrStrategyBotValidation, kindError)
	}

	return NewStrategyBotMarketDataKindDomain(strategyBotDomain.marketDataKind).RequireFollowing(tradingStrategyKind)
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
		MutesBuyNotification:                      !notifications.Buy,
		MutesSellNotification:                     !notifications.Sell,
		SendsHoldNotification:                     notifications.Hold,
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

// strategyBotContractSymbolSuffix keeps a contract message from being mistaken for the same-named spot market.
const strategyBotContractSymbolSuffix = " 永續合約"

// contractMarketStalenessAllowance is the slack for late one-minute candle writes before a contract counts as no longer ingesting.
const contractMarketStalenessAllowance = 5 * time.Minute

// StrategyBotMarketDomain is the single place a bot's wording (target, headline verb, colour mark, symbol label) depends on spot vs contract and the contract trading mode.
type StrategyBotMarketDomain struct {
	isContract bool
	// hasTradingMode is false when the stored mode is unreadable (the save gate prevents this); such a bot then names no act.
	tradingMode    position.ContractTradingModeDomain
	hasTradingMode bool
}

func NewStrategyBotMarketDomain(
	marketDataKind string, contractTradingMode string,
) StrategyBotMarketDomain {
	if marketDataKind != string(market.MarketDataKindContractKCandle) {
		return StrategyBotMarketDomain{}
	}

	tradingMode, tradingModeError := position.NewContractTradingModeDomain(contractTradingMode)

	return StrategyBotMarketDomain{
		isContract:     true,
		tradingMode:    tradingMode,
		hasTradingMode: tradingModeError == nil,
	}
}

func (strategyBotMarketDomain StrategyBotMarketDomain) IsContract() bool {
	return strategyBotMarketDomain.isContract
}

// TargetFor defers to the signal for spot and to the trading mode for contracts.
func (strategyBotMarketDomain StrategyBotMarketDomain) TargetFor(signal position.SignalDomain) position.TargetPositionVo {
	if !strategyBotMarketDomain.isContract {
		return signal.TargetPosition()
	}

	if !strategyBotMarketDomain.hasTradingMode {
		return position.TargetPositionUnchanged
	}

	return strategyBotMarketDomain.tradingMode.TargetFor(signal)
}

// HeadlineVerb names which side a contract close applies to so a holder of the other side doesn't act on it.
func (strategyBotMarketDomain StrategyBotMarketDomain) HeadlineVerb(signal position.SignalDomain) string {
	if !strategyBotMarketDomain.isContract {
		return signal.HeadlineVerb()
	}

	switch strategyBotMarketDomain.TargetFor(signal) {
	case position.TargetPositionLong:
		return "做多"
	case position.TargetPositionShort:
		return "做空"
	case position.TargetPositionFlat:
		if strategyBotMarketDomain.tradingMode.Value() == position.ContractTradingModeShortOnly {
			return "平空"
		}

		return "平多"
	}

	return signal.InWords()
}

// HeadlineMark uses the neutral mark for closes and unrecognised values rather than guessing a direction.
func (strategyBotMarketDomain StrategyBotMarketDomain) HeadlineMark(signal position.SignalDomain) string {
	if !strategyBotMarketDomain.isContract {
		switch signal.Value() {
		case position.SignalBuy:
			return "🟢"
		case position.SignalSell:
			return "🔴"
		}

		return "⚪"
	}

	switch strategyBotMarketDomain.TargetFor(signal) {
	case position.TargetPositionLong:
		return "🟢"
	case position.TargetPositionShort:
		return "🔴"
	}

	return "⚪"
}

// SymbolsLabel names several symbols at once, marking contracts as perpetual only once at the end.
func (strategyBotMarketDomain StrategyBotMarketDomain) SymbolsLabel(symbols []string) string {
	return strategyBotMarketDomain.SymbolLabel(strings.Join(symbols, "、"))
}

func (strategyBotMarketDomain StrategyBotMarketDomain) SymbolLabel(symbol string) string {
	if !strategyBotMarketDomain.isContract {
		return symbol
	}

	return symbol + strategyBotContractSymbolSuffix
}

// RequireCurrentMarket refuses a contract round whose newest one-minute candle is stale (sources' own bars can be legitimately old); spot is exempt because spot markets close.
func (strategyBotMarketDomain StrategyBotMarketDomain) RequireCurrentMarket(
	newestCandleOpenTime time.Time, hasNewestCandle bool, now time.Time,
) error {
	if !strategyBotMarketDomain.isContract {
		return nil
	}

	if !hasNewestCandle {
		return fmt.Errorf("%w: 這個合約標的還沒有任何一分鐘合約 K 線", ErrStrategyBotMarketDataStale)
	}

	if newestCandleOpenTime.Before(now.Add(-contractMarketStalenessAllowance)) {
		return fmt.Errorf("%w: 最新一根合約 K 線停在 %s，行情沒有再進來——這個合約標的可能已不在合約追蹤名單上",
			ErrStrategyBotMarketDataStale, newestCandleOpenTime.UTC().Format(time.RFC3339))
	}

	return nil
}

// ConditionLines say what the round was judged under: a contract's trading mode, because the same sell is a reversal under one mode and a close under another, and the reference price.
// A missing price is stated explicitly: it means the judged candles are older than the newest stored one.
func (strategyBotMarketDomain StrategyBotMarketDomain) ConditionLines(round StrategyBotRoundDto) []string {
	lines := []string{}
	if tradingModeInWords := strategyBotMarketDomain.TradingModeInWords(); tradingModeInWords != "" {
		lines = append(lines, fmt.Sprintf("⚙️ 交易模式 %s", tradingModeInWords))
	}

	if !round.HasReference {
		return append(lines, fmt.Sprintf("💰 參考價 目前讀不到這個交易標的的最新%s",
			strategyBotMarketDomain.ReferenceCandleWords()))
	}

	return append(lines,
		fmt.Sprintf("💰 參考價 %s", round.ReferencePrice.String()),
		// On its own line so a phone wrap doesn't split it mid-meaning.
		fmt.Sprintf("　　%s 那一根一分鐘%s的收盤價",
			round.ReferenceTime.UTC().Format(strategyBotMessageTimeLayout), strategyBotMarketDomain.ReferenceCandleWords()))
}

// ReferenceCandleWords names the candle kind a reference price comes from; the spot variant's leading blank is intentional spacing.
func (strategyBotMarketDomain StrategyBotMarketDomain) ReferenceCandleWords() string {
	if !strategyBotMarketDomain.isContract {
		return " K 線"
	}

	return "合約 K 線"
}

// TradingModeInWords is empty for spot bots and unreadable modes.
func (strategyBotMarketDomain StrategyBotMarketDomain) TradingModeInWords() string {
	if !strategyBotMarketDomain.isContract || !strategyBotMarketDomain.hasTradingMode {
		return ""
	}

	switch strategyBotMarketDomain.tradingMode.Value() {
	case position.ContractTradingModeLongOnly:
		return "只做多"
	case position.ContractTradingModeShortOnly:
		return "只做空"
	}

	return "多空反手"
}

// StrategyBotMarketDataKindDomain is the kind of market data a strategy bot reads every round, refusing in the bot's own words.
type StrategyBotMarketDataKindDomain struct {
	marketDataKind market.MarketDataKindDomain
}

func NewStrategyBotMarketDataKindDomain(marketDataKind market.MarketDataKindDomain) StrategyBotMarketDataKindDomain {
	return StrategyBotMarketDataKindDomain{marketDataKind: marketDataKind}
}

// Retaining keeps the kind when a rewrite omits or restates it and refuses a switch.
func (kindDomain StrategyBotMarketDataKindDomain) Retaining(requested string) (market.MarketDataKindDomain, error) {
	retained, refusal := kindDomain.marketDataKind.Retaining(requested, "這台機器人", "一台")
	if refusal != nil {
		return market.MarketDataKindDomain{}, fmt.Errorf("%w: %w", ErrStrategyBotValidation, refusal)
	}

	return retained, nil
}

// RequireFollowing refuses a trading strategy whose kind differs from the bot's, which would otherwise silently feed the wrong market shape every round.
func (kindDomain StrategyBotMarketDataKindDomain) RequireFollowing(tradingStrategyKind market.MarketDataKindDomain) error {
	if tradingStrategyKind.Value() == kindDomain.marketDataKind.Value() {
		return nil
	}

	return fmt.Errorf("%w: 這台機器人吃的是%s，那份交易策略吃的是%s——機器人只能引用行情種類相同的交易策略",
		ErrStrategyBotValidation, kindDomain.marketDataKind.Label(), tradingStrategyKind.Label())
}

// Leverage applies spot-replay rules to a spot bot and contract-replay rules (blank is 1x, below 1x refused) to a contract bot; the symbol ceiling is checked by ContractStrategyBotMarketDomain.
// It runs at save time rather than in the per-round position plan so bots saved before this rule are not silently stopped.
func (kindDomain StrategyBotMarketDataKindDomain) Leverage(
	declaredLeverage decimal.Decimal,
) (decimal.Decimal, error) {
	if !kindDomain.marketDataKind.IsContract() {
		if _, borrowingRefusal := position.NewSpotOnlyReplayDomain(
			"", declaredLeverage, decimal.Zero); borrowingRefusal != nil {
			return decimal.Zero, fmt.Errorf("%w: %w", ErrStrategyBotValidation, borrowingRefusal)
		}

		return decimal.Zero, nil
	}

	if declaredLeverage.IsZero() {
		return smallestStrategyBotLeverage, nil
	}

	if declaredLeverage.LessThan(smallestStrategyBotLeverage) {
		return decimal.Zero, fmt.Errorf(
			"%w: %w", ErrStrategyBotValidation, position.ErrLeverageMultiplierBelowOne)
	}

	return declaredLeverage, nil
}

// strategyBotRunningLimit caps each person's running bots, since every running bot is a fixed recurring script-and-network cost.
const strategyBotRunningLimit = 10

// strategyBotHaltReasonsByRefusal covers every way a message can be refused for good; an expired message is not refused and halts nothing.
var strategyBotHaltReasonsByRefusal = map[pendingmessage.PendingMessageAbandonReasonVo]StrategyBotHaltReasonVo{
	pendingmessage.PendingMessageAbandonedCredentialRejected:    StrategyBotHaltCredentialRejected,
	pendingmessage.PendingMessageAbandonedDestinationNotFound:   StrategyBotHaltDestinationNotFound,
	pendingmessage.PendingMessageAbandonedDeliveryNotConfigured: StrategyBotHaltDeliveryNotConfigured,
}

// StrategyBotRunStateDomain handles run-state transitions of an existing bot; each method returns the whole record so a transition can't be half-applied.
type StrategyBotRunStateDomain struct {
	bot StrategyBot
}

func NewStrategyBotRunStateDomain(bot StrategyBot) StrategyBotRunStateDomain {
	return StrategyBotRunStateDomain{bot: bot}
}

func (strategyBotRunStateDomain StrategyBotRunStateDomain) IsRunning() bool {
	return StrategyBotRunStateVo(strategyBotRunStateDomain.bot.RunState) == StrategyBotRunning
}

// IsDueAt tells whether the round due at that moment is still the bot's own: a stop-and-restart during the round moves the due time, and writing the round back would silently undo the restart.
func (strategyBotRunStateDomain StrategyBotRunStateDomain) IsDueAt(dueAt time.Time) bool {
	return strategyBotRunStateDomain.bot.NextRunAt.UTC().Equal(dueAt.UTC())
}

// RequireEditable refuses editing a running bot so every round uses a well-defined version.
func (strategyBotRunStateDomain StrategyBotRunStateDomain) RequireEditable() error {
	if !strategyBotRunStateDomain.IsRunning() {
		return nil
	}

	return fmt.Errorf(
		"%w: 這台機器人正在執行中，要先停止它才改得動", ErrStrategyBotRunning)
}

// RequireStartable refuses a bot with no delivery setting (it would reach nobody) or one past the running limit (no other bot is stopped to make room).
func (strategyBotRunStateDomain StrategyBotRunStateDomain) RequireStartable(
	hasDeliverySetting bool, runningBotCount int,
) error {
	if !hasDeliverySetting {
		return fmt.Errorf(
			"%w: 要先完成 Telegram 設定，這台機器人才送得出訊息",
			ErrStrategyBotDeliveryNotConfigured)
	}

	if runningBotCount >= strategyBotRunningLimit {
		return fmt.Errorf(
			"%w: 同時執行中的機器人上限是 %d 台",
			ErrStrategyBotRunningLimitReached, strategyBotRunningLimit)
	}

	return nil
}

// Start makes the bot due immediately and clears every watched symbol's last sent signal and halt, so the first conclusion after a start is always sent.
func (strategyBotRunStateDomain StrategyBotRunStateDomain) Start(now time.Time) StrategyBot {
	startedBot := strategyBotRunStateDomain.bot
	startedBot.RunState = string(StrategyBotRunning)
	startedBot.NextRunAt = now.UTC()
	startedBot.HaltReason = string(StrategyBotHaltNone)

	startedBot.WatchedSymbols = make([]StrategyBotWatchedSymbol, 0, len(strategyBotRunStateDomain.bot.WatchedSymbols))
	for _, watchedSymbol := range strategyBotRunStateDomain.bot.WatchedSymbols {
		startedBot.WatchedSymbols = append(startedBot.WatchedSymbols,
			NewStrategyBotWatchedSymbolDomain(watchedSymbol).ClearedForStart())
	}

	return startedBot
}

func (strategyBotRunStateDomain StrategyBotRunStateDomain) Stop() StrategyBot {
	stoppedBot := strategyBotRunStateDomain.bot
	stoppedBot.RunState = string(StrategyBotStopped)
	stoppedBot.HaltReason = string(StrategyBotHaltNone)

	return stoppedBot
}

// Halt keeps the reason until the next start; the list is the only place it can be seen since some halts are delivery failures.
// It moves the due time to now, so a round some replica is still working on can no longer be booked onto the stopped bot.
func (strategyBotRunStateDomain StrategyBotRunStateDomain) Halt(
	haltReason StrategyBotHaltReasonVo, now time.Time,
) StrategyBot {
	haltedBot := strategyBotRunStateDomain.bot
	haltedBot.RunState = string(StrategyBotStopped)
	haltedBot.HaltReason = string(haltReason)
	haltedBot.NextRunAt = now.UTC()

	return haltedBot
}

// HaltForRefusedMessage halts a bot whose message was refused for a reason only its owner can fix. Any other reason is an
// error, because a bot stopped without a halt reason would not tell its owner why.
func (strategyBotRunStateDomain StrategyBotRunStateDomain) HaltForRefusedMessage(
	refusal pendingmessage.PendingMessageAbandonReasonVo, now time.Time,
) (StrategyBot, error) {
	haltReason, isRefusal := strategyBotHaltReasonsByRefusal[refusal]
	if !isRefusal {
		return StrategyBot{}, fmt.Errorf("%w: %q", ErrStrategyBotHaltReasonUnknown, refusal)
	}

	return strategyBotRunStateDomain.Halt(haltReason, now), nil
}

// Rescheduled schedules from now so missed rounds are never made up.
func (strategyBotRunStateDomain StrategyBotRunStateDomain) Rescheduled(now time.Time) StrategyBot {
	rescheduledBot := strategyBotRunStateDomain.bot
	rescheduledBot.NextRunAt = now.UTC().Add(
		time.Duration(rescheduledBot.TriggerIntervalMinutes) * time.Minute)

	return rescheduledBot
}

// WithWatchedSymbol replaces the watched symbol of the same symbol, leaving the stored bot it was read from untouched.
func (strategyBotRunStateDomain StrategyBotRunStateDomain) WithWatchedSymbol(
	changedSymbol StrategyBotWatchedSymbol,
) StrategyBotRunStateDomain {
	changedBot := strategyBotRunStateDomain.bot
	changedBot.WatchedSymbols = make([]StrategyBotWatchedSymbol, 0, len(strategyBotRunStateDomain.bot.WatchedSymbols))
	for _, watchedSymbol := range strategyBotRunStateDomain.bot.WatchedSymbols {
		if watchedSymbol.Symbol == changedSymbol.Symbol {
			watchedSymbol = changedSymbol
		}
		changedBot.WatchedSymbols = append(changedBot.WatchedSymbols, watchedSymbol)
	}

	return StrategyBotRunStateDomain{bot: changedBot}
}

// WatchedSymbol is the domain of one of the bot's symbols; false when the bot does not watch it.
func (strategyBotRunStateDomain StrategyBotRunStateDomain) WatchedSymbol(
	symbol string,
) (StrategyBotWatchedSymbolDomain, bool) {
	watchedSymbol, isWatched := strategyBotRunStateDomain.bot.WatchedSymbol(symbol)

	return NewStrategyBotWatchedSymbolDomain(watchedSymbol), isWatched
}

// AllWatchedSymbolsHalted is the moment a bot has nothing left to watch and stops as a whole.
func (strategyBotRunStateDomain StrategyBotRunStateDomain) AllWatchedSymbolsHalted() bool {
	for _, watchedSymbol := range strategyBotRunStateDomain.bot.WatchedSymbols {
		if !NewStrategyBotWatchedSymbolDomain(watchedSymbol).IsHalted() {
			return false
		}
	}

	return len(strategyBotRunStateDomain.bot.WatchedSymbols) > 0
}

// StrategyBotTradingDirectionDomain is a bot's settled trading direction: the directions a contract bot faces, translated once into the contract trading mode its rounds and auto orders read; spot bots have none.
type StrategyBotTradingDirectionDomain struct {
	isContract  bool
	tradingMode position.ContractTradingModeDomain
}

// NewStrategyBotTradingDirectionDomain settles what was declared; nil means nothing was said, which keeps the retained mode on a rewrite and is long and short otherwise.
func NewStrategyBotTradingDirectionDomain(
	marketDataKind market.MarketDataKindDomain, declared *[]string, retainedContractTradingMode string,
) (StrategyBotTradingDirectionDomain, error) {
	if !marketDataKind.IsContract() {
		if declared != nil && len(*declared) > 0 {
			return StrategyBotTradingDirectionDomain{}, fmt.Errorf(
				"%w: 現貨機器人沒有交易方向——現貨只能做多", ErrStrategyBotValidation)
		}

		return StrategyBotTradingDirectionDomain{}, nil
	}

	if declared == nil {
		// A retained mode no one can read falls back to long and short, as it always read.
		retainedTradingMode, retainedError := position.NewContractTradingModeDomain(retainedContractTradingMode)
		if retainedError != nil {
			retainedTradingMode = position.NewContractTradingModeDomainFacing(true, true)
		}

		return StrategyBotTradingDirectionDomain{isContract: true, tradingMode: retainedTradingMode}, nil
	}

	if len(*declared) == 0 {
		return StrategyBotTradingDirectionDomain{}, fmt.Errorf(
			"%w: 至少要選一個交易方向（%s、%s）",
			ErrStrategyBotValidation, position.TradingDirectionLong, position.TradingDirectionShort)
	}

	facesLong, facesShort := false, false
	for _, declaredDirection := range *declared {
		switch {
		case strings.EqualFold(strings.TrimSpace(declaredDirection), string(position.TradingDirectionLong)):
			facesLong = true
		case strings.EqualFold(strings.TrimSpace(declaredDirection), string(position.TradingDirectionShort)):
			facesShort = true
		default:
			return StrategyBotTradingDirectionDomain{}, fmt.Errorf(
				"%w: 交易方向只能是 %s 或 %s（做多、做空），不認得 %q",
				ErrStrategyBotValidation, position.TradingDirectionLong, position.TradingDirectionShort, declaredDirection)
		}
	}

	return StrategyBotTradingDirectionDomain{
		isContract: true, tradingMode: position.NewContractTradingModeDomainFacing(facesLong, facesShort),
	}, nil
}

// ContractTradingMode is what the bot stores and its rounds read; blank for spot bots.
func (tradingDirectionDomain StrategyBotTradingDirectionDomain) ContractTradingMode() string {
	if !tradingDirectionDomain.isContract {
		return ""
	}

	return string(tradingDirectionDomain.tradingMode.Value())
}

// Differs tells whether this direction is not the one the bot stores; a contract bot storing none reads as long-short.
func (tradingDirectionDomain StrategyBotTradingDirectionDomain) Differs(storedContractTradingMode string) bool {
	if !tradingDirectionDomain.isContract {
		return false
	}

	storedTradingMode, storedError := position.NewContractTradingModeDomain(storedContractTradingMode)
	if storedError != nil {
		return true
	}

	return storedTradingMode.Value() != tradingDirectionDomain.tradingMode.Value()
}
