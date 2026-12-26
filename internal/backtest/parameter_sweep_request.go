package backtest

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
