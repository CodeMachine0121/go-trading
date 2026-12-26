package backtest

import (
	"time"

	"github.com/shopspring/decimal"
)

// DcaOrderDto is one purchase with the account as it stood right after it.
type DcaOrderDto struct {
	Symbol string    `json:"symbol"`
	Time   time.Time `json:"time"`
	// Reason is signal or forceDeployAtPeriodEnd.
	Reason string `json:"reason"`
	// Amount is all that left the cash, the transaction cost included.
	Amount          decimal.Decimal `json:"amount"`
	Price           decimal.Decimal `json:"price"`
	Units           decimal.Decimal `json:"units"`
	TransactionCost decimal.Decimal `json:"transactionCost"`
	CashBalance     decimal.Decimal `json:"cashBalance"`
	// RemainingBudget is the week's budget when deposits are weekly.
	RemainingBudget decimal.Decimal `json:"currentMonthRemainingBudget"`
	// AverageEntryPrice is everything spent so far, costs included, over every unit held.
	AverageEntryPrice decimal.Decimal `json:"avgEntryPrice"`
}
