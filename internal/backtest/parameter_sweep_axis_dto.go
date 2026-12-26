package backtest

import "github.com/shopspring/decimal"

// ParameterSweepAxisDto gives its values either as From, To and Step or as a list, never both.
type ParameterSweepAxisDto struct {
	Field string `json:"field"`
	// StrategyScriptParameterName is read only when Field is strategyScriptParameter.
	StrategyScriptParameterName string `json:"strategyScriptParameterName,omitempty"`
	// SignalSourceLabel names the source whose parameter varies; a trading strategy needs it, a script does not.
	SignalSourceLabel string            `json:"signalSourceLabel,omitempty"`
	From              *decimal.Decimal  `json:"from,omitempty"`
	To                *decimal.Decimal  `json:"to,omitempty"`
	Step              *decimal.Decimal  `json:"step,omitempty"`
	Values            []decimal.Decimal `json:"values,omitempty"`
}
