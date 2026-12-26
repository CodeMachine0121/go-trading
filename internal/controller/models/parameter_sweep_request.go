package models

import (
	"github.com/CodeMachine0121/go-trading/internal/backtest"
)

// ParameterSweepRequest turns a replay submit into a sweep of one or two axes; leaving it out submits a single replay.
type ParameterSweepRequest struct {
	Axes []ParameterSweepAxisRequest `json:"axes"`
}

// ToDto is nil for a submit that carries no sweep.
func (request *ParameterSweepRequest) ToDto() *backtest.ParameterSweepDto {
	if request == nil {
		return nil
	}

	axisDtos := make([]backtest.ParameterSweepAxisDto, 0, len(request.Axes))
	for _, axisRequest := range request.Axes {
		axisDtos = append(axisDtos, axisRequest.ToDto())
	}

	return &backtest.ParameterSweepDto{Axes: axisDtos}
}
