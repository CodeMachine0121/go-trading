package backtest

import "github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"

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

// RecurringDepositRequest is the money an accumulating replay pays itself every period.
type RecurringDepositRequest struct {
	Amount submitteddecimal.SubmittedDecimalVo `json:"amount"`
	// Interval is monthly (default) or weekly.
	Interval string `json:"interval"`
	// DepositDay is firstTradingDay, the default and only choice.
	DepositDay string `json:"depositDay"`
	// ForceDeployDaysBeforeEnd zero never forces a purchase.
	ForceDeployDaysBeforeEnd int `json:"forceDeployDaysBeforeEnd"`
}

// ToDto is nil for a submit that carries no recurring deposit.
func (request *RecurringDepositRequest) ToDto() *RecurringDepositDto {
	if request == nil {
		return nil
	}

	return &RecurringDepositDto{
		Amount:                   request.Amount.ToDecimal(),
		Interval:                 request.Interval,
		DepositDay:               request.DepositDay,
		ForceDeployDaysBeforeEnd: request.ForceDeployDaysBeforeEnd,
	}
}
