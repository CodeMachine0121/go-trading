package backtest

// DepositIntervalVo is how often a recurring deposit lands; see DepositIntervalDomain.
type DepositIntervalVo string

const (
	DepositIntervalMonthly DepositIntervalVo = "monthly"
	// DepositIntervalWeekly runs Monday to Sunday.
	DepositIntervalWeekly DepositIntervalVo = "weekly"
)
