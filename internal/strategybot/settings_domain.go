package strategybot

import (
	"fmt"
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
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

// StrategyBotNameDomain is the name an owner tells the bot by.
type StrategyBotNameDomain struct {
	value string
}

func NewStrategyBotNameDomain(submitted string) (StrategyBotNameDomain, error) {
	name := strings.TrimSpace(submitted)
	if name == "" {
		return StrategyBotNameDomain{}, fmt.Errorf("%w: 必須給策略機器人取一個名稱", ErrStrategyBotValidation)
	}

	if strings.ContainsRune(name, '\x00') {
		return StrategyBotNameDomain{}, fmt.Errorf("%w: 機器人名稱不得包含空字元（NUL）", ErrStrategyBotValidation)
	}

	if len([]rune(name)) > strategyBotNameMaxLength {
		return StrategyBotNameDomain{}, fmt.Errorf(
			"%w: 機器人名稱長度上限為 %d 個字", ErrStrategyBotValidation, strategyBotNameMaxLength)
	}

	return StrategyBotNameDomain{value: name}, nil
}

func (nameDomain StrategyBotNameDomain) Value() string {
	return nameDomain.value
}

// StrategyBotSymbolsDomain is the complete list of symbols a bot watches, in the owner's order.
type StrategyBotSymbolsDomain struct {
	values []string
}

// NewStrategyBotSymbolsDomain reads each symbol through the shared symbol model, because a mismatched symbol finds no candles and silently records every round as hold.
func NewStrategyBotSymbolsDomain(submitted []string) (StrategyBotSymbolsDomain, error) {
	if len(submitted) == 0 {
		return StrategyBotSymbolsDomain{}, fmt.Errorf("%w: 必須指定這台機器人要盯哪些交易標的", ErrStrategyBotValidation)
	}

	if len(submitted) > StrategyBotWatchedSymbolLimit {
		return StrategyBotSymbolsDomain{}, fmt.Errorf(
			"%w: 一台機器人最多盯 %d 個交易標的", ErrStrategyBotValidation, StrategyBotWatchedSymbolLimit)
	}

	symbols := make([]string, 0, len(submitted))
	for _, submittedSymbol := range submitted {
		tradingSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(submittedSymbol))
		if symbolError != nil {
			return StrategyBotSymbolsDomain{}, fmt.Errorf("%w: %w", ErrStrategyBotValidation, symbolError)
		}

		if slices.Contains(symbols, tradingSymbol.Value()) {
			return StrategyBotSymbolsDomain{}, fmt.Errorf(
				"%w: 交易標的 %s 重複了", ErrStrategyBotValidation, tradingSymbol.Value())
		}
		symbols = append(symbols, tradingSymbol.Value())
	}

	return StrategyBotSymbolsDomain{values: symbols}, nil
}

func (symbolsDomain StrategyBotSymbolsDomain) Values() []string {
	return symbolsDomain.values
}

// StrategyBotTriggerIntervalDomain is how often a running bot plays a round.
type StrategyBotTriggerIntervalDomain struct {
	minutes int
}

func NewStrategyBotTriggerIntervalDomain(minutes int) (StrategyBotTriggerIntervalDomain, error) {
	if minutes < strategyBotTriggerIntervalMinimumMinutes {
		return StrategyBotTriggerIntervalDomain{}, fmt.Errorf("%w: 觸發間隔必須大於零，最短 %d 分鐘",
			ErrStrategyBotValidation, strategyBotTriggerIntervalMinimumMinutes)
	}

	if minutes > strategyBotTriggerIntervalMaximumMinutes {
		return StrategyBotTriggerIntervalDomain{}, fmt.Errorf("%w: 觸發間隔上限是 %d 分鐘",
			ErrStrategyBotValidation, strategyBotTriggerIntervalMaximumMinutes)
	}

	return StrategyBotTriggerIntervalDomain{minutes: minutes}, nil
}

func (intervalDomain StrategyBotTriggerIntervalDomain) Minutes() int {
	return intervalDomain.minutes
}

// StrategyBotEntrySlippageToleranceDomain is how far, in percent, an auto order's entry limit may sit from the reference price.
type StrategyBotEntrySlippageToleranceDomain struct {
	percentage decimal.Decimal
}

// NewStrategyBotEntrySlippageToleranceDomain takes the default for one left out.
func NewStrategyBotEntrySlippageToleranceDomain(
	submitted decimal.NullDecimal,
) (StrategyBotEntrySlippageToleranceDomain, error) {
	if !submitted.Valid {
		return StrategyBotEntrySlippageToleranceDomain{percentage: strategyBotEntrySlippageToleranceDefaultPercentage}, nil
	}

	if submitted.Decimal.IsNegative() ||
		submitted.Decimal.GreaterThan(strategyBotEntrySlippageToleranceMaximumPercentage) {
		return StrategyBotEntrySlippageToleranceDomain{}, fmt.Errorf(
			"%w: 進場滑價容忍度必須介於 0 到 %s 之間（單位：%%）",
			ErrStrategyBotValidation, strategyBotEntrySlippageToleranceMaximumPercentage.String())
	}

	return StrategyBotEntrySlippageToleranceDomain{percentage: submitted.Decimal}, nil
}

func (toleranceDomain StrategyBotEntrySlippageToleranceDomain) Percentage() decimal.Decimal {
	return toleranceDomain.percentage
}
