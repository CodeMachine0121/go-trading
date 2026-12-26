package backtest

// WalkForwardValidationDescriptionDto tells a listed run is a walk-forward validation, how it was cut and, once finished, its two figures.
type WalkForwardValidationDescriptionDto struct {
	TuningStretchDays            int      `json:"tuningStretchDays"`
	ValidationStretchDays        int      `json:"validationStretchDays"`
	SelectionMetric              string   `json:"selectionMetric"`
	WindowCount                  int      `json:"windowCount"`
	WalkForwardEfficiency        *float64 `json:"walkForwardEfficiency"`
	CombinedValidationReturnRate *float64 `json:"combinedValidationReturnRate"`
}
