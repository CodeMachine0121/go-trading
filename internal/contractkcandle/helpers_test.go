package contractkcandle

import (
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// What several test files of the contract K candles set up the same way.

const queryMaxResults = 1000

func at(hour int, minute int) time.Time {
	return time.Date(2026, 8, 29, hour, minute, 0, 0, time.UTC)
}

const (
	minutesInADay         = 1440
	lastMicrosecondOfADay = 24*time.Hour - time.Microsecond
)

var summarizedSeriesNow = time.Date(2026, 10, 18, 10, 20, 0, 0, time.UTC)

func octoberDay(day int) time.Time {
	return time.Date(2026, 10, day, 0, 0, 0, 0, time.UTC)
}

type stretchMatcher struct{ startTime, endTime time.Time }

func stretchOf(startTime time.Time, endTime time.Time) gomock.Matcher {
	return stretchMatcher{startTime: startTime, endTime: endTime}
}

func (matcher stretchMatcher) Matches(candidate any) bool {
	query, isQuery := candidate.(kcandle.KCandleQueryDomain)

	return isQuery && query.StartTime().Equal(matcher.startTime) && query.EndTime().Equal(matcher.endTime)
}

func (matcher stretchMatcher) String() string {
	return "stretch " + matcher.startTime.String() + " – " + matcher.endTime.String()
}

func contractMinuteAt(openTime time.Time, closePrice string, volume string) KCandleContract {
	return KCandleContract{
		Symbol: "BTCUSDT", OpenTime: openTime,
		Open: decimal.RequireFromString(closePrice), High: decimal.RequireFromString(closePrice),
		Low: decimal.RequireFromString(closePrice), Close: decimal.RequireFromString(closePrice),
		Volume: decimal.RequireFromString(volume), TradeCount: 1,
		MarkClose: decimal.RequireFromString(closePrice),
	}
}
