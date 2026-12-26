package backtest

import (
	"time"

	"github.com/shopspring/decimal"
)

// WalkForwardWindowDto is one window's row: what its tuning stretch chose and how that choice did on the validation stretch.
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
