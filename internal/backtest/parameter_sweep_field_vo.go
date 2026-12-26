package backtest

// ParameterSweepFieldVo names a number on a replay request that a parameter sweep may vary; anything else is refused.
type ParameterSweepFieldVo string

const (
	ParameterSweepStopLossPercentage      ParameterSweepFieldVo = "stopLossPercentage"
	ParameterSweepTakeProfitPercentage    ParameterSweepFieldVo = "takeProfitPercentage"
	ParameterSweepEntryCostPercentage     ParameterSweepFieldVo = "entryCostPercentage"
	ParameterSweepExitCostPercentage      ParameterSweepFieldVo = "exitCostPercentage"
	ParameterSweepLeverage                ParameterSweepFieldVo = "leverage"
	ParameterSweepSlippagePercentage      ParameterSweepFieldVo = "slippagePercentage"
	ParameterSweepStrategyScriptParameter ParameterSweepFieldVo = "strategyScriptParameter"
)
