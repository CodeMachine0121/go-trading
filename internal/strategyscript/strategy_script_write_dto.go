package strategyscript

// StrategyScriptWriteDto serves both create (zero ID) and rewrite so one set of rules covers both.
type StrategyScriptWriteDto struct {
	ID uint
	// OwnerID is the future owner on create and the required owner on rewrite.
	OwnerID     uint
	Name        string
	Description string
	Script      string
	ResultType  string
	// MarketDataKind blank means kCandle on create and unchanged on rewrite.
	MarketDataKind string
	// Usage blank means calculation on create; a rewrite must leave it blank, since usage is switched on its own.
	Usage string
	// Parameters may be empty for scripts with no knobs.
	Parameters []StrategyScriptParameterWriteDto
}
