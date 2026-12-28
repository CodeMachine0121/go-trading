package strategybot

import (
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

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

// CheckCurrentMarket refuses a contract round whose newest one-minute candle is stale (sources' own bars can be legitimately old); spot is exempt because spot markets close.
func (strategyBotMarketDomain StrategyBotMarketDomain) CheckCurrentMarket(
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

// CheckFollowing refuses a trading strategy whose kind differs from the bot's, which would otherwise silently feed the wrong market shape every round.
func (kindDomain StrategyBotMarketDataKindDomain) CheckFollowing(tradingStrategyKind market.MarketDataKindDomain) error {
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

// DiffersFrom tells whether this direction is not the one the bot stores; a contract bot storing none reads as long-short.
func (tradingDirectionDomain StrategyBotTradingDirectionDomain) DiffersFrom(storedContractTradingMode string) bool {
	if !tradingDirectionDomain.isContract {
		return false
	}

	storedTradingMode, storedError := position.NewContractTradingModeDomain(storedContractTradingMode)
	if storedError != nil {
		return true
	}

	return storedTradingMode.Value() != tradingDirectionDomain.tradingMode.Value()
}
