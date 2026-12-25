package models

import (
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

// ParameterSweepAxisRequest gives its values as from, to and step, or as a list.
type ParameterSweepAxisRequest struct {
	Field                       string                        `json:"field"`
	StrategyScriptParameterName string                        `json:"strategyScriptParameterName"`
	SignalSourceLabel           string                        `json:"signalSourceLabel"`
	From                        vo.OptionalSubmittedDecimalVo `json:"from"`
	To                          vo.OptionalSubmittedDecimalVo `json:"to"`
	Step                        vo.OptionalSubmittedDecimalVo `json:"step"`
	Values                      vo.SubmittedDecimalsVo        `json:"values"`
}

func (request ParameterSweepAxisRequest) ToDto() dto.ParameterSweepAxisDto {
	return dto.ParameterSweepAxisDto{
		Field:                       request.Field,
		StrategyScriptParameterName: request.StrategyScriptParameterName,
		SignalSourceLabel:           request.SignalSourceLabel,
		From:                        request.From.ToDecimalPointer(),
		To:                          request.To.ToDecimalPointer(),
		Step:                        request.Step.ToDecimalPointer(),
		Values:                      request.Values.ToDecimals(),
	}
}
