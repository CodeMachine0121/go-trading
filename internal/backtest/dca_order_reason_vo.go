package backtest

// DcaOrderReasonVo is why an accumulating account bought.
type DcaOrderReasonVo string

const (
	DcaOrderReasonSignal                 DcaOrderReasonVo = "signal"
	DcaOrderReasonForceDeployAtPeriodEnd DcaOrderReasonVo = "forceDeployAtPeriodEnd"
)
