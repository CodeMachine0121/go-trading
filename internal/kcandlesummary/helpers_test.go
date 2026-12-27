package kcandlesummary

import (
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/mock"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// The moments the round is asked about.
const (
	minutesInADay         = 1440
	lastMicrosecondOfADay = 24*time.Hour - time.Microsecond
)

var summarizedSeriesNow = time.Date(2026, 10, 18, 10, 20, 0, 0, time.UTC)

func octoberDay(day int) time.Time {
	return time.Date(2026, 10, day, 0, 0, 0, 0, time.UTC)
}

// stretchOf matches a query for exactly that stretch of time.
func stretchOf(startTime time.Time, endTime time.Time) any {
	return mock.MatchedBy(func(query kcandle.KCandleQueryDomain) bool {
		return query.StartTime().Equal(startTime) && query.EndTime().Equal(endTime)
	})
}

func contractMinuteAt(openTime time.Time, closePrice string, volume string) contractkcandle.KCandleContract {
	return contractkcandle.KCandleContract{
		Symbol: "BTCUSDT", OpenTime: openTime,
		Open: decimal.RequireFromString(closePrice), High: decimal.RequireFromString(closePrice),
		Low: decimal.RequireFromString(closePrice), Close: decimal.RequireFromString(closePrice),
		Volume: decimal.RequireFromString(volume), TradeCount: 1,
		MarkClose: decimal.RequireFromString(closePrice),
	}
}
