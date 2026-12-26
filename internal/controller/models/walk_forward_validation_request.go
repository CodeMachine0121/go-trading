package models

import (
	"github.com/CodeMachine0121/go-trading/internal/backtest"
)

// WalkForwardValidationRequest turns a sweep submit into a walk-forward validation over rolling windows; leaving it out submits the sweep as it is.
type WalkForwardValidationRequest struct {
	TuningStretchDays     int    `json:"tuningStretchDays"`
	ValidationStretchDays int    `json:"validationStretchDays"`
	SelectionMetric       string `json:"selectionMetric"`
}

// ToDto is nil for a submit that carries no walk-forward validation.
func (request *WalkForwardValidationRequest) ToDto() *backtest.WalkForwardValidationDto {
	if request == nil {
		return nil
	}

	return &backtest.WalkForwardValidationDto{
		TuningStretchDays:     request.TuningStretchDays,
		ValidationStretchDays: request.ValidationStretchDays,
		SelectionMetric:       request.SelectionMetric,
	}
}
