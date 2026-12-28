package strategyscript

// StrategyScriptParameterRequest declares one input a script asks its user for.
type StrategyScriptParameterRequest struct {
	Name         string  `json:"name"`
	Kind         string  `json:"kind"`
	DefaultValue float64 `json:"defaultValue"`
}

// ToWriteDto passes the declaration on untouched; validation is the domain's.
func (s StrategyScriptParameterRequest) ToWriteDto() StrategyScriptParameterWriteDto {
	return StrategyScriptParameterWriteDto(s)
}

// StrategyScriptParameterValueRequest carries no kind, since the strategy script's declaration decides it.
type StrategyScriptParameterValueRequest struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
}

func (s StrategyScriptParameterValueRequest) ToValueDto() StrategyScriptParameterValueDto {
	return StrategyScriptParameterValueDto(s)
}
