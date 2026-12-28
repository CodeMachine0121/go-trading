package backtest

import (
	"time"

	"github.com/shopspring/decimal"
)

// DcaBaselineComparisonDto sets a strategy beside spending every deposit in full the day it lands; averages include
// costs and are null when nothing was bought.
type DcaBaselineComparisonDto struct {
	BaselineAverageEntryPrice decimal.NullDecimal `json:"baselineAvgEntryPrice"`
	StrategyAverageEntryPrice decimal.NullDecimal `json:"strategyAvgEntryPrice"`
	// CostReductionRate is 0.02 when the strategy paid 2% less per share.
	CostReductionRate *float64        `json:"costReductionPct"`
	ExcessShares      decimal.Decimal `json:"excessShares"`
}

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

// DcaReportDto is what only an accumulating replay reports; it is embedded as a pointer so any other report gains no
// key.
type DcaReportDto struct {
	TotalDepositedCapital decimal.Decimal `json:"totalDepositedCapital"`
	TimeWeightedReturn    float64         `json:"twr"`
	// MoneyWeightedReturn is annualised, and nil when no rate balances the deposits with the final equity.
	MoneyWeightedReturn *float64 `json:"xirr"`
	// MonthlyWinRate is nil when no month was covered whole.
	MonthlyWinRate *float64 `json:"monthlyWinRate"`
	// DcaBaselineComparison is nil in a portfolio's combined report, where shares of different symbols cannot be added.
	DcaBaselineComparison *DcaBaselineComparisonDto `json:"dcaBaselineComparison"`
	// MonthlyStats holds only months covered whole, oldest first.
	MonthlyStats []MonthlyStatDto `json:"monthlyStats"`
	Deposits     []DcaDepositDto  `json:"deposits"`
	Orders       []DcaOrderDto    `json:"orders"`
}

// OrderSizingDto says how much of the budget one purchase of an accumulating replay spends.
type OrderSizingDto struct {
	Mode string `json:"mode"`
	// Value is ignored when half of the remaining budget is spent.
	Value decimal.Decimal `json:"value"`
}

// RecurringDepositDto says how much capital arrives, how often and on which day.
type RecurringDepositDto struct {
	Amount decimal.Decimal `json:"amount"`
	// Interval is monthly (blank) or weekly.
	Interval string `json:"interval,omitempty"`
	// DepositDay is firstTradingDay, blank included.
	DepositDay string `json:"depositDay,omitempty"`
	// ForceDeployDaysBeforeEnd of zero never forces a purchase.
	ForceDeployDaysBeforeEnd int `json:"forceDeployDaysBeforeEnd,omitempty"`
}
