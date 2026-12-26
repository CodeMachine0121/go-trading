package backtest

// BacktestBuyAndHoldBenchmarkDto compares the strategy with buying everything at the first fill and holding to the end.
// Every new summary carries all three; summaries stored before the benchmark existed decode to nil and omit the keys, so "not computed" never reads as zero.
type BacktestBuyAndHoldBenchmarkDto struct {
	BuyAndHoldTotalReturnRate *float64 `json:"buyAndHoldTotalReturnRate,omitempty"`
	BuyAndHoldMaximumDrawdown *float64 `json:"buyAndHoldMaximumDrawdown,omitempty"`
	// ExcessReturn is the strategy's total return rate minus the benchmark's, in the same ratio unit (-0.05 is five points behind).
	ExcessReturn *float64 `json:"excessReturn,omitempty"`
}
