package backtest

import "github.com/shopspring/decimal"

// BacktestPortfolioDto spreads one run over several symbols; Weights follow the order of Symbols.
type BacktestPortfolioDto struct {
	Symbols []string          `json:"symbols"`
	Weights []decimal.Decimal `json:"weights"`
}
