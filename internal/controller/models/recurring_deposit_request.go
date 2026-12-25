package models

import (
	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
)

// RecurringDepositRequest is the money an accumulating replay pays itself every period.
type RecurringDepositRequest struct {
	Amount decimal.Decimal `json:"amount"`
	// Interval is monthly (default) or weekly.
	Interval string `json:"interval"`
	// DepositDay is firstTradingDay, the default and only choice.
	DepositDay string `json:"depositDay"`
	// ForceDeployDaysBeforeEnd zero never forces a purchase.
	ForceDeployDaysBeforeEnd int `json:"forceDeployDaysBeforeEnd"`
}

// ToDto is nil for a submit that carries no recurring deposit.
func (request *RecurringDepositRequest) ToDto() *dto.RecurringDepositDto {
	if request == nil {
		return nil
	}

	return &dto.RecurringDepositDto{
		Amount:                   request.Amount,
		Interval:                 request.Interval,
		DepositDay:               request.DepositDay,
		ForceDeployDaysBeforeEnd: request.ForceDeployDaysBeforeEnd,
	}
}
