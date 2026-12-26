package backtest

// ParameterSweepDescriptionDto tells a listed run is a sweep, over which axes and how many cells.
type ParameterSweepDescriptionDto struct {
	Axes      []ParameterSweepAxisResultDto `json:"axes"`
	CellCount int                           `json:"cellCount"`
}
