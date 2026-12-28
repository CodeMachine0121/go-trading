package contractmarketdata

import (
	"time"

	"github.com/shopspring/decimal"
)

// ContractPositionStatisticDto is how the whole market was positioned in one contract at one moment.
type ContractPositionStatisticDto struct {
	Symbol                          string          `json:"symbol"`
	StatisticTime                   time.Time       `json:"statisticTime"`
	OpenInterest                    decimal.Decimal `json:"openInterest"`
	OpenInterestValue               decimal.Decimal `json:"openInterestValue"`
	AccountLongShare                decimal.Decimal `json:"accountLongShare"`
	AccountShortShare               decimal.Decimal `json:"accountShortShare"`
	AccountLongShortRatio           decimal.Decimal `json:"accountLongShortRatio"`
	TopTraderPositionLongShare      decimal.Decimal `json:"topTraderPositionLongShare"`
	TopTraderPositionShortShare     decimal.Decimal `json:"topTraderPositionShortShare"`
	TopTraderPositionLongShortRatio decimal.Decimal `json:"topTraderPositionLongShortRatio"`
}

// ContractPositionStatisticSyncProgressDto is tracked separately from candle progress and
// never summed with it.
type ContractPositionStatisticSyncProgressDto struct {
	// TotalDays and CompletedDays count days, the unit the venue archive stores statistics in.
	TotalDays     int `json:"totalDays"`
	CompletedDays int `json:"completedDays"`
	StoredCount   int `json:"storedCount"`
	SkippedCount  int `json:"skippedCount"`
	// FetchFailureReason stops only the statistics and does not fail the run.
	FetchFailureReason string `json:"fetchFailureReason"`
}
