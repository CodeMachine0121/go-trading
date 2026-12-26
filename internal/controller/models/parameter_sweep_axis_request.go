package models

import (
	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
)

// ParameterSweepAxisRequest gives its values as from, to and step, or as a list.
type ParameterSweepAxisRequest struct {
	Field                       string                                      `json:"field"`
	StrategyScriptParameterName string                                      `json:"strategyScriptParameterName"`
	SignalSourceLabel           string                                      `json:"signalSourceLabel"`
	From                        submitteddecimal.OptionalSubmittedDecimalVo `json:"from"`
	To                          submitteddecimal.OptionalSubmittedDecimalVo `json:"to"`
	Step                        submitteddecimal.OptionalSubmittedDecimalVo `json:"step"`
	Values                      submitteddecimal.SubmittedDecimalsVo        `json:"values"`
}

func (request ParameterSweepAxisRequest) ToDto() backtest.ParameterSweepAxisDto {
	return backtest.ParameterSweepAxisDto{
		Field:                       request.Field,
		StrategyScriptParameterName: request.StrategyScriptParameterName,
		SignalSourceLabel:           request.SignalSourceLabel,
		From:                        request.From.ToDecimalPointer(),
		To:                          request.To.ToDecimalPointer(),
		Step:                        request.Step.ToDecimalPointer(),
		Values:                      request.Values.ToDecimals(),
	}
}
