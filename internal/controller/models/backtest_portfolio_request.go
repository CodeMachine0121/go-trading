package models

import (
	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
)

// BacktestPortfolioRequest is one to ten symbols of one market, with the share of the money each gets.
type BacktestPortfolioRequest struct {
	Symbols []string `json:"symbols"`
	// Weights follow the order of Symbols and add up to 1, give or take 0.001.
	Weights submitteddecimal.SubmittedDecimalsVo `json:"weights"`
}

// ToDto is nil for a submit that replays a single symbol.
func (request *BacktestPortfolioRequest) ToDto() *backtest.BacktestPortfolioDto {
	if request == nil {
		return nil
	}

	return &backtest.BacktestPortfolioDto{Symbols: request.Symbols, Weights: request.Weights.ToDecimals()}
}
