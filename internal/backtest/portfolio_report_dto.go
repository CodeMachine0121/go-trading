package backtest

import "github.com/shopspring/decimal"

// PortfolioReportDto is what only a portfolio replay reports; it is embedded as a pointer so any other report gains no key.
type PortfolioReportDto struct {
	// TotalTradeCount counts positions opened, or purchases when accumulating, over every symbol.
	TotalTradeCount int                  `json:"totalTradeCount"`
	Portfolio       BacktestPortfolioDto `json:"portfolio"`
	// CorrelationMatrix has its rows and columns in the portfolio's order; a pair that cannot be measured is null.
	CorrelationMatrix [][]*float64               `json:"correlationMatrix"`
	SymbolResults     []PortfolioSymbolResultDto `json:"symbolResults"`
}

type PortfolioSymbolResultDto struct {
	Symbol  string             `json:"symbol"`
	Weight  decimal.Decimal    `json:"weight"`
	Summary BacktestSummaryDto `json:"summary"`
	// DcaBaselineComparison is left out unless the replay accumulated.
	DcaBaselineComparison *DcaBaselineComparisonDto `json:"dcaBaselineComparison,omitempty"`
}
