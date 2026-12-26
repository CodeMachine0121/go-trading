package backtest

import "github.com/shopspring/decimal"

// BacktestExecutionDto is how a spot replay spends its money, as declared; its zero value is the single position every replay used before accumulation existed.
type BacktestExecutionDto struct {
	ExecutionMode string `json:"executionMode,omitempty"`
	// AllowScaleIn is nil when undeclared, since accumulating defaults it to true.
	AllowScaleIn     *bool                `json:"allowScaleIn,omitempty"`
	RecurringDeposit *RecurringDepositDto `json:"recurringDeposit,omitempty"`
	OrderSizing      *OrderSizingDto      `json:"orderSizing,omitempty"`
}

// ScaledBy is a copy with every fixed amount of money cut to a share, sharing nothing the caller could see change.
func (executionDto BacktestExecutionDto) ScaledBy(share decimal.Decimal) BacktestExecutionDto {
	if executionDto.RecurringDeposit != nil {
		recurringDeposit := *executionDto.RecurringDeposit
		recurringDeposit.Amount = recurringDeposit.Amount.Mul(share)
		executionDto.RecurringDeposit = &recurringDeposit
	}
	if executionDto.OrderSizing != nil {
		orderSizing := *executionDto.OrderSizing
		orderSizing.Value = orderSizing.Value.Mul(share)
		executionDto.OrderSizing = &orderSizing
	}

	return executionDto
}
