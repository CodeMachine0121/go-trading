package models

import (
	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
)

// ParameterSweepAxisRequest gives its values as from, to and step, or as a list.
type ParameterSweepAxisRequest struct {
	Field                       string            `json:"field"`
	StrategyScriptParameterName string            `json:"strategyScriptParameterName"`
	SignalSourceLabel           string            `json:"signalSourceLabel"`
	From                        *decimal.Decimal  `json:"from"`
	To                          *decimal.Decimal  `json:"to"`
	Step                        *decimal.Decimal  `json:"step"`
	Values                      []decimal.Decimal `json:"values"`
}

func (request ParameterSweepAxisRequest) ToDto() dto.ParameterSweepAxisDto {
	return dto.ParameterSweepAxisDto{
		Field:                       request.Field,
		StrategyScriptParameterName: request.StrategyScriptParameterName,
		SignalSourceLabel:           request.SignalSourceLabel,
		From:                        request.From,
		To:                          request.To,
		Step:                        request.Step,
		Values:                      request.Values,
	}
}
