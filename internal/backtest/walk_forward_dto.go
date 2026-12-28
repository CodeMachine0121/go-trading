package backtest

import (
	"time"

	"github.com/shopspring/decimal"
)

// WalkForwardValidationDescriptionDto tells a listed run is a walk-forward validation, how it was cut and, once
// finished, its two figures.
type WalkForwardValidationDescriptionDto struct {
	TuningStretchDays            int      `json:"tuningStretchDays"`
	ValidationStretchDays        int      `json:"validationStretchDays"`
	SelectionMetric              string   `json:"selectionMetric"`
	WindowCount                  int      `json:"windowCount"`
	WalkForwardEfficiency        *float64 `json:"walkForwardEfficiency"`
	CombinedValidationReturnRate *float64 `json:"combinedValidationReturnRate"`
}

// WalkForwardValidationDto turns a sweep into a walk-forward validation; it travels inside the run's request so a
// stored one replays as submitted.
type WalkForwardValidationDto struct {
	TuningStretchDays     int `json:"tuningStretchDays"`
	ValidationStretchDays int `json:"validationStretchDays"`
	// SelectionMetric is totalReturnRate, maximumDrawdown or winRate; blank is totalReturnRate.
	SelectionMetric string `json:"selectionMetric"`
}

// WalkForwardValidationRequestDto is all a walk-forward validation needs; Request carries both the sweep and the
// walk-forward validation.
type WalkForwardValidationRequestDto struct {
	Kind    string
	Request BacktestRunRequestDto
	// SubmittedAt cuts the windows of a stretch that ends in the future, so every reading cuts the same windows.
	SubmittedAt time.Time
	// TimeAllowance bounds every window together.
	TimeAllowance time.Duration
}

// WalkForwardValidationResultDto is a finished walk-forward validation: one row per window and the two figures over
// them; a nil figure cannot be worked out.
type WalkForwardValidationResultDto struct {
	SelectionMetric              string                        `json:"selectionMetric"`
	Axes                         []ParameterSweepAxisResultDto `json:"axes"`
	Windows                      []WalkForwardWindowDto        `json:"windows"`
	CombinedValidationReturnRate *float64                      `json:"combinedValidationReturnRate"`
	WalkForwardEfficiency        *float64                      `json:"walkForwardEfficiency"`
}

// WalkForwardWindowDto is one window's row: what its tuning stretch chose and how that choice did on the validation
// stretch.
type WalkForwardWindowDto struct {
	TuningStartTime     time.Time `json:"tuningStartTime"`
	TuningEndTime       time.Time `json:"tuningEndTime"`
	ValidationStartTime time.Time `json:"validationStartTime"`
	ValidationEndTime   time.Time `json:"validationEndTime"`
	// ChosenValues follow the axes' order; nil when nothing could be chosen.
	ChosenValues []decimal.Decimal `json:"chosenValues"`
	// TuningSelectionFigure is the chosen cell's figure for the selection metric on the tuning stretch.
	TuningSelectionFigure *float64                  `json:"tuningSelectionFigure"`
	TuningSummary         *ParameterSweepSummaryDto `json:"tuningSummary"`
	ValidationSummary     *ParameterSweepSummaryDto `json:"validationSummary"`
	NoSelectableValues    bool                      `json:"noSelectableValues"`
	// FailureReason is the validation replay's own words when it failed.
	FailureReason string `json:"failureReason"`
}
