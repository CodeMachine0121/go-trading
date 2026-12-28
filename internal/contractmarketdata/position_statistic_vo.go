package contractmarketdata

import (
	"time"

	"github.com/shopspring/decimal"
)

// ContractPositionStatisticArchiveVo is one five-minute statistic from the venue's daily archive, which keeps
// long/short ratios rather than shares; any figure may be blank.
type ContractPositionStatisticArchiveVo struct {
	Symbol        string
	StatisticTime time.Time

	OpenInterest      decimal.NullDecimal
	OpenInterestValue decimal.NullDecimal

	AccountLongShortRatio           decimal.NullDecimal
	TopTraderPositionLongShortRatio decimal.NullDecimal
}

// ContractPositionStatisticSyncDayVo is one UTC calendar day (how the archive files them) with its first and last
// statistic times.
type ContractPositionStatisticSyncDayVo struct {
	Day                time.Time
	FirstStatisticTime time.Time
	LastStatisticTime  time.Time
}

// ContractPositionStatisticVo is one five-minute statistic aligned on its time; open interest is always present, while
// each long/short split may be absent.
type ContractPositionStatisticVo struct {
	Symbol            string
	StatisticTime     time.Time
	OpenInterest      decimal.Decimal
	OpenInterestValue decimal.Decimal

	AccountLongShare      decimal.NullDecimal
	AccountShortShare     decimal.NullDecimal
	AccountLongShortRatio decimal.NullDecimal

	TopTraderPositionLongShare      decimal.NullDecimal
	TopTraderPositionShortShare     decimal.NullDecimal
	TopTraderPositionLongShortRatio decimal.NullDecimal
}
