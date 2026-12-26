package backtest

import "github.com/shopspring/decimal"

type MonthlyStatDto struct {
	// Month is written as 2026-01.
	Month     string          `json:"month"`
	Deposited decimal.Decimal `json:"deposited"`
	// Deployed includes trading costs.
	Deployed decimal.Decimal `json:"deployed"`
	// AverageEntryPrice covers this month's purchases only, and is null without any and in a portfolio's combined report.
	AverageEntryPrice decimal.NullDecimal `json:"avgEntryPrice"`
	MonthEndEquity    decimal.Decimal     `json:"monthEndEquity"`
	// MonthlyReturnRate is the month's time-weighted return.
	MonthlyReturnRate float64 `json:"monthlyReturnPct"`
}
