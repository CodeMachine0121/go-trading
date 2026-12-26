package backtest

// WalkForwardValidationDto turns a sweep into a walk-forward validation; it travels inside the run's request so a stored one replays as submitted.
type WalkForwardValidationDto struct {
	TuningStretchDays     int `json:"tuningStretchDays"`
	ValidationStretchDays int `json:"validationStretchDays"`
	// SelectionMetric is totalReturnRate, maximumDrawdown or winRate; blank is totalReturnRate.
	SelectionMetric string `json:"selectionMetric"`
}
