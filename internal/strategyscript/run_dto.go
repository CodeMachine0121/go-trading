package strategyscript

// RunnableStrategyScriptDto lets runs name a script instead of carrying it, and never leaves
// the use cases so it cannot be used to read a script.
type RunnableStrategyScriptDto struct {
	Script         string
	ResultType     string
	MarketDataKind string
	// Usage lets every consumer that computes refuse a chart script.
	Usage string
	// Parameters are as declared; per-run values are never written back.
	Parameters []StrategyScriptParameterWriteDto
	// AuthoredByViewer is false for someone else's published script and for a marketplace copy, whose failure
	// wording its author controls.
	AuthoredByViewer bool
}

// RunSubjectDto is what a caller asks to run, before it is known to be exactly one thing: a saved strategy script it names, or
// an algorithm it carries along with that algorithm's result type and parameters.
type RunSubjectDto struct {
	StrategyScriptID uint
	Script           string
	ResultType       string
	Parameters       []StrategyScriptParameterWriteDto
}

func (r RunSubjectDto) ToDomain() (RunSubjectDomain, error) {
	return NewRunSubjectDomain(
		r.StrategyScriptID, r.Script, r.ResultType, r.Parameters)
}
