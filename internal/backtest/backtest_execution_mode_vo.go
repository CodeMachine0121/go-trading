package backtest

// BacktestExecutionModeVo is how a spot replay spends its money; see DcaPlanDomain.
type BacktestExecutionModeVo string

const (
	// BacktestExecutionModeSinglePosition is the default: one capital, one position at a time.
	BacktestExecutionModeSinglePosition BacktestExecutionModeVo = "singlePosition"
	// BacktestExecutionModeDcaAccumulation starts from nothing and only buys, out of recurring deposits.
	BacktestExecutionModeDcaAccumulation BacktestExecutionModeVo = "dcaAccumulation"
)
