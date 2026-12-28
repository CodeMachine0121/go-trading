package backtest

// DcaOrderReasonVo is why an accumulating account bought.
type DcaOrderReasonVo string

const (
	DcaOrderReasonSignal                 DcaOrderReasonVo = "signal"
	DcaOrderReasonForceDeployAtPeriodEnd DcaOrderReasonVo = "forceDeployAtPeriodEnd"
)

// DepositDayVo is which trading day of its period a recurring deposit lands on.
type DepositDayVo string

const DepositDayFirstTradingDay DepositDayVo = "firstTradingDay"

// DepositIntervalVo is how often a recurring deposit lands; see DepositIntervalDomain.
type DepositIntervalVo string

const (
	DepositIntervalMonthly DepositIntervalVo = "monthly"
	// DepositIntervalWeekly runs Monday to Sunday.
	DepositIntervalWeekly DepositIntervalVo = "weekly"
)

// OrderSizingModeVo is how much one buy signal spends while accumulating; see DcaPlanDomain.TrancheFrom.
type OrderSizingModeVo string

const (
	OrderSizingModeFixedAmount         OrderSizingModeVo = "fixedAmount"
	OrderSizingModeHalfRemainingBudget OrderSizingModeVo = "halfRemainingBudget"
)
