package backtest

import "time"

// WalkForwardValidationRequestDto is all a walk-forward validation needs; Request carries both the sweep and the walk-forward validation.
type WalkForwardValidationRequestDto struct {
	Kind    string
	Request BacktestRunRequestDto
	// SubmittedAt cuts the windows of a stretch that ends in the future, so every reading cuts the same windows.
	SubmittedAt time.Time
	// TimeAllowance bounds every window together.
	TimeAllowance time.Duration
}
