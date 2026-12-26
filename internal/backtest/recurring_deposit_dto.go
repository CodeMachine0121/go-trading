package backtest

import "github.com/shopspring/decimal"

type RecurringDepositDto struct {
	Amount decimal.Decimal `json:"amount"`
	// Interval is monthly (blank) or weekly.
	Interval string `json:"interval,omitempty"`
	// DepositDay is firstTradingDay, blank included.
	DepositDay string `json:"depositDay,omitempty"`
	// ForceDeployDaysBeforeEnd of zero never forces a purchase.
	ForceDeployDaysBeforeEnd int `json:"forceDeployDaysBeforeEnd,omitempty"`
}
