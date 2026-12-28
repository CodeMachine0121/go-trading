package backtest

import (
	"time"

	"github.com/shopspring/decimal"
)

// BacktestPortfolioDto spreads one run over several symbols; Weights follow the order of Symbols.
type BacktestPortfolioDto struct {
	Symbols []string          `json:"symbols"`
	Weights []decimal.Decimal `json:"weights"`
}

// BacktestPortfolioRequestDto asks for the replay of every symbol of the portfolio that Request carries.
type BacktestPortfolioRequestDto struct {
	Request BacktestRunRequestDto
	// TimeAllowance bounds all symbols together; zero sets no bound beyond the caller's context.
	TimeAllowance time.Duration
}

// MonthlyStatDto is what an accumulating replay deposited and bought in one month.
type MonthlyStatDto struct {
	// Month is written as 2026-01.
	Month     string          `json:"month"`
	Deposited decimal.Decimal `json:"deposited"`
	// Deployed includes trading costs.
	Deployed decimal.Decimal `json:"deployed"`
	// AverageEntryPrice covers this month's purchases only, and is null without any and in a portfolio's combined
	// report.
	AverageEntryPrice decimal.NullDecimal `json:"avgEntryPrice"`
	MonthEndEquity    decimal.Decimal     `json:"monthEndEquity"`
	// MonthlyReturnRate is the month's time-weighted return.
	MonthlyReturnRate float64 `json:"monthlyReturnPct"`
}

// PortfolioReportDto is what only a portfolio replay reports; it is embedded as a pointer so any other report gains no
// key.
type PortfolioReportDto struct {
	// TotalTradeCount counts positions opened, or purchases when accumulating, over every symbol.
	TotalTradeCount int                  `json:"totalTradeCount"`
	Portfolio       BacktestPortfolioDto `json:"portfolio"`
	// CorrelationMatrix has its rows and columns in the portfolio's order; a pair that cannot be measured is null.
	CorrelationMatrix [][]*float64               `json:"correlationMatrix"`
	SymbolResults     []PortfolioSymbolResultDto `json:"symbolResults"`
}

// PortfolioSymbolResultDto is one symbol's part of a portfolio report.
type PortfolioSymbolResultDto struct {
	Symbol  string             `json:"symbol"`
	Weight  decimal.Decimal    `json:"weight"`
	Summary BacktestSummaryDto `json:"summary"`
	// DcaBaselineComparison is left out unless the replay accumulated.
	DcaBaselineComparison *DcaBaselineComparisonDto `json:"dcaBaselineComparison,omitempty"`
}
