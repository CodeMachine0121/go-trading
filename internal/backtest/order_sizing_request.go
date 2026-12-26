package backtest

import (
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
func (request *OrderSizingRequest) ToDto() *OrderSizingDto {
	if request == nil {
		return nil
	}

	return &OrderSizingDto{Mode: request.Mode, Value: request.Value.ToDecimal()}
}
