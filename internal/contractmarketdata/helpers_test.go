package contractmarketdata

import (
	"time"

	"github.com/shopspring/decimal"
)

// What several test files of the contract market data set up the same way.

const queryMaxResults = 1000

func at(hour int, minute int) time.Time {
	return time.Date(2026, 8, 29, hour, minute, 0, 0, time.UTC)
}

func figure(value string) decimal.NullDecimal {
	return decimal.NewNullDecimal(decimal.RequireFromString(value))
}
