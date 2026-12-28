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
func (o *OrderSizingRequest) ToDto() *OrderSizingDto {
	if o == nil {
		return nil
	}

	return &OrderSizingDto{Mode: o.Mode, Value: o.Value.ToDecimal()}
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
func (r *RecurringDepositRequest) ToDto() *RecurringDepositDto {
	if r == nil {
		return nil
	}

	return &RecurringDepositDto{
		Amount:                   r.Amount.ToDecimal(),
		Interval:                 r.Interval,
		DepositDay:               r.DepositDay,
		ForceDeployDaysBeforeEnd: r.ForceDeployDaysBeforeEnd,
	}
}
