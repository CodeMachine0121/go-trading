package strategyscript

// StrategyScriptParameterWriteDto is unvalidated input: the name is untrimmed and the kind
// is the raw spelling.
type StrategyScriptParameterWriteDto struct {
	Name         string  `json:"Name"`
	Kind         string  `json:"Kind"`
	DefaultValue float64 `json:"DefaultValue"`
}
