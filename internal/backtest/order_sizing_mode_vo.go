package backtest

// OrderSizingModeVo is how much one buy signal spends while accumulating; see DcaPlanDomain.TrancheFrom.
type OrderSizingModeVo string

const (
	OrderSizingModeFixedAmount         OrderSizingModeVo = "fixedAmount"
	OrderSizingModeHalfRemainingBudget OrderSizingModeVo = "halfRemainingBudget"
)
