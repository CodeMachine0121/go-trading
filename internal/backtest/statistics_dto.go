package backtest

import (
	"time"

	"github.com/shopspring/decimal"
)

// BacktestBuyAndHoldBenchmarkDto compares the strategy with buying everything at the first fill and holding to the end.
// Every new summary carries all three; summaries stored before the benchmark existed decode to nil and omit the keys,
// so "not computed" never reads as zero.
type BacktestBuyAndHoldBenchmarkDto struct {
	BuyAndHoldTotalReturnRate *float64 `json:"buyAndHoldTotalReturnRate,omitempty"`
	BuyAndHoldMaximumDrawdown *float64 `json:"buyAndHoldMaximumDrawdown,omitempty"`
	// ExcessReturn is the strategy's total return rate minus the benchmark's, in the same ratio unit (-0.05 is five
	// points behind).
	ExcessReturn *float64 `json:"excessReturn,omitempty"`
}

// BacktestRiskAdjustedReturnDto is computed from the full, unsampled equity curve; each figure is nil when it does not
// apply, never zero or infinite.
type BacktestRiskAdjustedReturnDto struct {
	SharpeRatio  *float64 `json:"sharpeRatio"`
	SortinoRatio *float64 `json:"sortinoRatio"`
	// CalmarRatio divides the compound annual return by the summary's own maximum drawdown.
	CalmarRatio *float64 `json:"calmarRatio"`
}

// BacktestTradeStatisticsDto uses null rather than zero for figures that do not apply.
type BacktestTradeStatisticsDto struct {
	// ProfitFactor is null when nothing lost.
	ProfitFactor          *float64            `json:"profitFactor"`
	Expectancy            decimal.NullDecimal `json:"expectancy"`
	AverageHoldingSeconds *int64              `json:"averageHoldingSeconds"`
	// MaximumConsecutiveLossCount is ended by a break-even or winning trade.
	MaximumConsecutiveLossCount int `json:"maximumConsecutiveLossCount"`
	// CostToGrossProfitRatio is a fraction and is null when gross profit is zero.
	CostToGrossProfitRatio *float64 `json:"costToGrossProfitRatio"`
}

// EquityPointDto values any open position at that candle's close.
type EquityPointDto struct {
	OpenTime time.Time       `json:"openTime"`
	Equity   decimal.Decimal `json:"equity"`
}
