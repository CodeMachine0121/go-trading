package backtest

import "github.com/shopspring/decimal"

type OrderSizingDto struct {
	Mode string `json:"mode"`
	// Value is ignored when half of the remaining budget is spent.
	Value decimal.Decimal `json:"value"`
}
