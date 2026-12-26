package kcandle

import (
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
)

// The contract features set up the same moments and stretches; each side keeps its own.

const (
	roundCandleCount = 5
	lookback         = 24 * time.Hour
)

const (
	minutesInADay         = 1440
	lastMicrosecondOfADay = 24*time.Hour - time.Microsecond
)

var (
	errSourceUnreachable = errors.New("market source unreachable")
	summarizedSeriesNow  = time.Date(2026, 10, 18, 10, 20, 0, 0, time.UTC)
	summaryDay           = time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
)

func ingestionAt(hour int, minute int, second int) time.Time {
	return time.Date(2026, 8, 30, hour, minute, second, 0, time.UTC)
}

func octoberDay(day int) time.Time {
	return time.Date(2026, 10, day, 0, 0, 0, 0, time.UTC)
}

type stretchMatcher struct{ startTime, endTime time.Time }

func stretchOf(startTime time.Time, endTime time.Time) gomock.Matcher {
	return stretchMatcher{startTime: startTime, endTime: endTime}
}

func (matcher stretchMatcher) Matches(candidate any) bool {
	query, isQuery := candidate.(KCandleQueryDomain)

	return isQuery && query.StartTime().Equal(matcher.startTime) && query.EndTime().Equal(matcher.endTime)
}

func (matcher stretchMatcher) String() string {
	return "stretch " + matcher.startTime.String() + " – " + matcher.endTime.String()
}

func summaryFigure(text string) decimal.Decimal {
	return decimal.RequireFromString(text)
}

func reportedSummaryFigure(text string) decimal.NullDecimal {
	return decimal.NewNullDecimal(decimal.RequireFromString(text))
}

func assertDecimalEqual(t *testing.T, expected string, actual decimal.Decimal) {
	t.Helper()

	assert.True(t, decimal.RequireFromString(expected).Equal(actual), "expected %s, got %s", expected, actual)
}
