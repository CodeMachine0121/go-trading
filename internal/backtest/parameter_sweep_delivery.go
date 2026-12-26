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

func (request ParameterSweepAxisRequest) ToDto() ParameterSweepAxisDto {
	return ParameterSweepAxisDto{
		Field:                       request.Field,
		StrategyScriptParameterName: request.StrategyScriptParameterName,
		SignalSourceLabel:           request.SignalSourceLabel,
		From:                        request.From.ToDecimalPointer(),
		To:                          request.To.ToDecimalPointer(),
		Step:                        request.Step.ToDecimalPointer(),
		Values:                      request.Values.ToDecimals(),
	}
}

// ParameterSweepRequest turns a replay submit into a sweep of one or two axes; leaving it out submits a single replay.
type ParameterSweepRequest struct {
	Axes []ParameterSweepAxisRequest `json:"axes"`
}

// ToDto is nil for a submit that carries no sweep.
func (request *ParameterSweepRequest) ToDto() *ParameterSweepDto {
	if request == nil {
		return nil
	}

	axisDtos := make([]ParameterSweepAxisDto, 0, len(request.Axes))
	for _, axisRequest := range request.Axes {
		axisDtos = append(axisDtos, axisRequest.ToDto())
	}

	return &ParameterSweepDto{Axes: axisDtos}
}
