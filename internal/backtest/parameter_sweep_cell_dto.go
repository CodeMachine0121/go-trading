package backtest

import "github.com/shopspring/decimal"

// ParameterSweepCellDto holds one combination's summaries, never its trades or equity curve; a failed cell has a reason and no summary.
type ParameterSweepCellDto struct {
	// Values follow the axes' order.
	Values  []decimal.Decimal         `json:"values"`
	Summary *ParameterSweepSummaryDto `json:"summary"`
	// InSampleSummary and ValidationSummary are nil when the replay was not split.
	InSampleSummary   *ParameterSweepSummaryDto `json:"inSampleSummary"`
	ValidationSummary *ParameterSweepSummaryDto `json:"validationSummary"`
	FailureReason     string                    `json:"failureReason"`
}
