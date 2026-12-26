package backtest

// ParameterSweepResultDto is the matrix: cells run row by row, the first axis down and the second across.
type ParameterSweepResultDto struct {
	Axes  []ParameterSweepAxisResultDto `json:"axes"`
	Cells []ParameterSweepCellDto       `json:"cells"`
}
