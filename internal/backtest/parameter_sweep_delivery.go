package backtest

import "github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"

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

func (p ParameterSweepAxisRequest) ToDto() ParameterSweepAxisDto {
	return ParameterSweepAxisDto{
		Field:                       p.Field,
		StrategyScriptParameterName: p.StrategyScriptParameterName,
		SignalSourceLabel:           p.SignalSourceLabel,
		From:                        p.From.ToDecimalPointer(),
		To:                          p.To.ToDecimalPointer(),
		Step:                        p.Step.ToDecimalPointer(),
		Values:                      p.Values.ToDecimals(),
	}
}

// ParameterSweepRequest turns a replay submit into a sweep of one or two axes; leaving it out submits a single replay.
type ParameterSweepRequest struct {
	Axes []ParameterSweepAxisRequest `json:"axes"`
}

// ToDto is nil for a submit that carries no sweep.
func (p *ParameterSweepRequest) ToDto() *ParameterSweepDto {
	if p == nil {
		return nil
	}

	axisDtos := make([]ParameterSweepAxisDto, 0, len(p.Axes))
	for _, axisRequest := range p.Axes {
		axisDtos = append(axisDtos, axisRequest.ToDto())
	}

	return &ParameterSweepDto{Axes: axisDtos}
}
