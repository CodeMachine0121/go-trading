package strategyscript

// StrategyScriptParameterDto is one input a script declares, with the value used when none is given.
type StrategyScriptParameterDto struct {
	Name         string  `json:"name"`
	Kind         string  `json:"kind"`
	DefaultValue float64 `json:"defaultValue"`
}

// ToWriteDto lets a parameter set be rebuilt from what it handed out.
func (s StrategyScriptParameterDto) ToWriteDto() StrategyScriptParameterWriteDto {
	return StrategyScriptParameterWriteDto(s)
}

// StrategyScriptParameterValueDto carries no kind because the script's declaration decides
// it; the JSON tags matter because bots round-trip these values.
type StrategyScriptParameterValueDto struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
}

// StrategyScriptParameterWriteDto is unvalidated input: the name is untrimmed and the kind
// is the raw spelling.
type StrategyScriptParameterWriteDto struct {
	Name         string  `json:"Name"`
	Kind         string  `json:"Kind"`
	DefaultValue float64 `json:"DefaultValue"`
}
