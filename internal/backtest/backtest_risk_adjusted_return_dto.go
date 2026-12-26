package backtest

// BacktestRiskAdjustedReturnDto is computed from the full, unsampled equity curve; each figure is nil when it does not apply, never zero or infinite.
type BacktestRiskAdjustedReturnDto struct {
	SharpeRatio  *float64 `json:"sharpeRatio"`
	SortinoRatio *float64 `json:"sortinoRatio"`
	// CalmarRatio divides the compound annual return by the summary's own maximum drawdown.
	CalmarRatio *float64 `json:"calmarRatio"`
}
