package models

import (
	"github.com/CodeMachine0121/go-trading/internal/backtest"
)

// BacktestExecutionRequest is embedded in every backtest submit so all four read the same fields; contract submits bind them only to have them refused.
type BacktestExecutionRequest struct {
	// ExecutionMode is singlePosition (default) or dcaAccumulation.
	ExecutionMode string `json:"executionMode"`
	// AllowScaleIn left out is true when accumulating.
	AllowScaleIn     *bool                    `json:"allowScaleIn"`
	RecurringDeposit *RecurringDepositRequest `json:"recurringDeposit"`
	OrderSizing      *OrderSizingRequest      `json:"orderSizing"`
	// Portfolio, when given, replays this request over several symbols and reports them together.
	Portfolio *BacktestPortfolioRequest `json:"portfolio"`
}

func (request BacktestExecutionRequest) ToExecutionDto() backtest.BacktestExecutionDto {
	return backtest.BacktestExecutionDto{
		ExecutionMode:    request.ExecutionMode,
		AllowScaleIn:     request.AllowScaleIn,
		RecurringDeposit: request.RecurringDeposit.ToDto(),
		OrderSizing:      request.OrderSizing.ToDto(),
	}
}
