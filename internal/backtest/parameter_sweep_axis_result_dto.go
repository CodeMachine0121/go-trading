package backtest

import "github.com/shopspring/decimal"

// ParameterSweepAxisResultDto is one axis as expanded, with the name a person reads it by.
type ParameterSweepAxisResultDto struct {
	Label                       string            `json:"label"`
	Field                       string            `json:"field"`
	StrategyScriptParameterName string            `json:"strategyScriptParameterName"`
	SignalSourceLabel           string            `json:"signalSourceLabel"`
	Values                      []decimal.Decimal `json:"values"`
}
