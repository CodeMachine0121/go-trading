package models

import (
	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
)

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
func (request *RecurringDepositRequest) ToDto() *backtest.RecurringDepositDto {
	if request == nil {
		return nil
	}

	return &backtest.RecurringDepositDto{
		Amount:                   request.Amount.ToDecimal(),
		Interval:                 request.Interval,
		DepositDay:               request.DepositDay,
		ForceDeployDaysBeforeEnd: request.ForceDeployDaysBeforeEnd,
	}
}
