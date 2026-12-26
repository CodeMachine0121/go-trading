package backtest

import "time"

type BacktestPortfolioRequestDto struct {
	Request BacktestRunRequestDto
	// TimeAllowance bounds all symbols together; zero sets no bound beyond the caller's context.
	TimeAllowance time.Duration
}
