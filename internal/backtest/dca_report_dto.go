package backtest

import "github.com/shopspring/decimal"

// DcaReportDto is what only an accumulating replay reports; it is embedded as a pointer so any other report gains no key.
type DcaReportDto struct {
	TotalDepositedCapital decimal.Decimal `json:"totalDepositedCapital"`
	TimeWeightedReturn    float64         `json:"twr"`
	// MoneyWeightedReturn is annualised, and nil when no rate balances the deposits with the final equity.
	MoneyWeightedReturn *float64 `json:"xirr"`
	// MonthlyWinRate is nil when no month was covered whole.
	MonthlyWinRate *float64 `json:"monthlyWinRate"`
	// DcaBaselineComparison is nil in a portfolio's combined report, where shares of different symbols cannot be added.
	DcaBaselineComparison *DcaBaselineComparisonDto `json:"dcaBaselineComparison"`
	// MonthlyStats holds only months covered whole, oldest first.
	MonthlyStats []MonthlyStatDto `json:"monthlyStats"`
	Deposits     []DcaDepositDto  `json:"deposits"`
	Orders       []DcaOrderDto    `json:"orders"`
}
