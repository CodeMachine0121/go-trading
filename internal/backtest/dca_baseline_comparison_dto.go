package backtest

import "github.com/shopspring/decimal"

// DcaBaselineComparisonDto sets a strategy beside spending every deposit in full the day it lands; averages include costs and are null when nothing was bought.
type DcaBaselineComparisonDto struct {
	BaselineAverageEntryPrice decimal.NullDecimal `json:"baselineAvgEntryPrice"`
	StrategyAverageEntryPrice decimal.NullDecimal `json:"strategyAvgEntryPrice"`
	// CostReductionRate is 0.02 when the strategy paid 2% less per share.
	CostReductionRate *float64        `json:"costReductionPct"`
	ExcessShares      decimal.Decimal `json:"excessShares"`
}
