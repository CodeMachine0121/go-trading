package strategyscript

type StrategyScriptParameterRequest struct {
	Name         string  `json:"name"`
	Kind         string  `json:"kind"`
	DefaultValue float64 `json:"defaultValue"`
}

// ToWriteDto passes the declaration on untouched; validation is the domain's.
func (strategyScriptParameterRequest StrategyScriptParameterRequest) ToWriteDto() StrategyScriptParameterWriteDto {
	return StrategyScriptParameterWriteDto(strategyScriptParameterRequest)
}

// StrategyScriptParameterValueRequest carries no kind, since the strategy script's declaration decides it.
type StrategyScriptParameterValueRequest struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
}

func (strategyScriptParameterValueRequest StrategyScriptParameterValueRequest) ToValueDto() StrategyScriptParameterValueDto {
	return StrategyScriptParameterValueDto(strategyScriptParameterValueRequest)
}
