package symbolscreening

import (
	"cmp"
	"fmt"

	"github.com/shopspring/decimal"
)

var symbolScreeningPercentageCeiling = decimal.NewFromInt(100)

var (
	symbolScreeningHistoryDays = symbolScreeningCountRule{
		name: "歷史天數", fallback: 730, minimum: 180, maximum: 1825}
	symbolScreeningSegmentCount = symbolScreeningCountRule{
		name: "區段數", fallback: 3, minimum: 2, maximum: 6}
	symbolScreeningMinimumTradeCount = symbolScreeningCountRule{
		name: "最少交易筆數", fallback: 6, minimum: 1, maximum: 200}

	symbolScreeningLeverage = symbolScreeningAmountRule{
		name: "槓桿倍數", fallback: decimal.NewFromInt(1), minimum: decimal.NewFromInt(1)}
	symbolScreeningEntryCostPercentage = symbolScreeningAmountRule{
		name: "手續費百分比", fallback: decimal.RequireFromString("0.05"), maximum: &symbolScreeningPercentageCeiling}
	symbolScreeningSlippagePercentage = symbolScreeningAmountRule{
		name: "滑價百分比", fallback: decimal.RequireFromString("0.05"), maximum: &symbolScreeningPercentageCeiling}
	symbolScreeningMinimumAverageDailyQuoteVolume = symbolScreeningAmountRule{
		name: "最低日均成交額", fallback: decimal.NewFromInt(20_000_000)}
)

// symbolScreeningCountRule is the default of one whole-number figure and the range screening can judge it in.
type symbolScreeningCountRule struct {
	name     string
	fallback int
	minimum  int
	maximum  int
}

func (countRule symbolScreeningCountRule) settle(supplied *int) (int, error) {
	value := countRule.fallback
	if supplied != nil {
		value = *supplied
	}
	if value < countRule.minimum || value > countRule.maximum {
		return 0, fmt.Errorf("%w: %s要介於 %d 到 %d",
			ErrSymbolScreeningValidation, countRule.name, countRule.minimum, countRule.maximum)
	}

	return value, nil
}

// symbolScreeningAmountRule is the default of one exact figure and its range, which has no top without a maximum.
type symbolScreeningAmountRule struct {
	name     string
	fallback decimal.Decimal
	minimum  decimal.Decimal
	maximum  *decimal.Decimal
}

func (amountRule symbolScreeningAmountRule) settle(supplied *decimal.Decimal) (decimal.Decimal, error) {
	value := amountRule.fallback
	if supplied != nil {
		value = *supplied
	}
	if value.LessThan(amountRule.minimum) || (amountRule.maximum != nil && value.GreaterThan(*amountRule.maximum)) {
		return decimal.Decimal{}, fmt.Errorf("%w: %s超出可接受的範圍", ErrSymbolScreeningValidation, amountRule.name)
	}

	return value, nil
}

// SymbolScreeningFiguresDomain is every figure of a profile, settled: what was left out has its default.
type SymbolScreeningFiguresDomain struct {
	historyDays                    int
	segmentCount                   int
	minimumTradeCount              int
	leverage                       decimal.Decimal
	entryCostPercentage            decimal.Decimal
	slippagePercentage             decimal.Decimal
	minimumAverageDailyQuoteVolume decimal.Decimal
}

// NewSymbolScreeningFiguresDomain reports the first figure out of its range, in the order below.
func NewSymbolScreeningFiguresDomain(writeDto SymbolScreeningProfileWriteDto) (SymbolScreeningFiguresDomain, error) {
	historyDays, historyDaysError := symbolScreeningHistoryDays.settle(writeDto.HistoryDays)
	segmentCount, segmentCountError := symbolScreeningSegmentCount.settle(writeDto.SegmentCount)
	minimumTradeCount, minimumTradeCountError := symbolScreeningMinimumTradeCount.settle(writeDto.MinimumTradeCount)
	leverage, leverageError := symbolScreeningLeverage.settle(writeDto.Leverage)
	entryCostPercentage, entryCostError := symbolScreeningEntryCostPercentage.settle(writeDto.EntryCostPercentage)
	slippagePercentage, slippageError := symbolScreeningSlippagePercentage.settle(writeDto.SlippagePercentage)
	minimumVolume, minimumVolumeError := symbolScreeningMinimumAverageDailyQuoteVolume.settle(
		writeDto.MinimumAverageDailyQuoteVolume)
	if figureError := cmp.Or(historyDaysError, segmentCountError, minimumTradeCountError,
		leverageError, entryCostError, slippageError, minimumVolumeError); figureError != nil {
		return SymbolScreeningFiguresDomain{}, figureError
	}

	return SymbolScreeningFiguresDomain{
		historyDays:                    historyDays,
		segmentCount:                   segmentCount,
		minimumTradeCount:              minimumTradeCount,
		leverage:                       leverage,
		entryCostPercentage:            entryCostPercentage,
		slippagePercentage:             slippagePercentage,
		minimumAverageDailyQuoteVolume: minimumVolume,
	}, nil
}
