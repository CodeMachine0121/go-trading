package backtest

// WalkForwardValidationResultDto is a finished walk-forward validation: one row per window and the two figures over them; a nil figure cannot be worked out.
type WalkForwardValidationResultDto struct {
	SelectionMetric              string                        `json:"selectionMetric"`
	Axes                         []ParameterSweepAxisResultDto `json:"axes"`
	Windows                      []WalkForwardWindowDto        `json:"windows"`
	CombinedValidationReturnRate *float64                      `json:"combinedValidationReturnRate"`
	WalkForwardEfficiency        *float64                      `json:"walkForwardEfficiency"`
}
