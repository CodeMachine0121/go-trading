package backtest

// WalkForwardValidationRequest turns a sweep submit into a walk-forward validation over rolling windows; leaving it out
// submits the sweep as it is.
type WalkForwardValidationRequest struct {
	TuningStretchDays     int    `json:"tuningStretchDays"`
	ValidationStretchDays int    `json:"validationStretchDays"`
	SelectionMetric       string `json:"selectionMetric"`
}

// ToDto is nil for a submit that carries no walk-forward validation.
func (w *WalkForwardValidationRequest) ToDto() *WalkForwardValidationDto {
	if w == nil {
		return nil
	}

	return &WalkForwardValidationDto{
		TuningStretchDays:     w.TuningStretchDays,
		ValidationStretchDays: w.ValidationStretchDays,
		SelectionMetric:       w.SelectionMetric,
	}
}
