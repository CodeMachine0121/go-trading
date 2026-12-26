package position

import "github.com/shopspring/decimal"

// PurchaseVo is what one amount of money bought once slippage and the entry cost were taken out of it.
type PurchaseVo struct {
	Price           decimal.Decimal
	Units           decimal.Decimal
	TransactionCost decimal.Decimal
}
