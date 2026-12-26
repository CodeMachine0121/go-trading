package models

import (
	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
)

// OrderSizingRequest is how much one buy signal spends while accumulating.
type OrderSizingRequest struct {
	// Mode is fixedAmount or halfRemainingBudget.
	Mode string `json:"mode"`
	// Value is read only for fixedAmount.
	Value submitteddecimal.SubmittedDecimalVo `json:"value"`
}

// ToDto is nil for a submit that carries no order sizing.
func (request *OrderSizingRequest) ToDto() *backtest.OrderSizingDto {
	if request == nil {
		return nil
	}

	return &backtest.OrderSizingDto{Mode: request.Mode, Value: request.Value.ToDecimal()}
}
