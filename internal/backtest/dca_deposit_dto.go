package backtest

import (
	"time"

	"github.com/shopspring/decimal"
)

// DcaDepositDto is one recurring deposit with the account as it stood right after it.
type DcaDepositDto struct {
	Symbol      string          `json:"symbol"`
	Time        time.Time       `json:"time"`
	Amount      decimal.Decimal `json:"amount"`
	CashBalance decimal.Decimal `json:"cashBalance"`
	// RemainingBudget is the week's budget when deposits are weekly.
	RemainingBudget       decimal.Decimal `json:"currentMonthRemainingBudget"`
	TotalDepositedCapital decimal.Decimal `json:"totalDepositedCapital"`
}
