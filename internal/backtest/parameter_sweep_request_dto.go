package backtest

import "time"

// ParameterSweepRequestDto is all a sweep needs, the stretch included in Request, so it can be run over any stretch without a backtest run around it.
type ParameterSweepRequestDto struct {
	Kind    string
	Request BacktestRunRequestDto
	Sweep   ParameterSweepDto
	// TimeAllowance bounds the whole sweep; each cell is bounded only by it.
	TimeAllowance time.Duration
}
