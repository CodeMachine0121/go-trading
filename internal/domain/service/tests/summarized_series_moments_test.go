package service_test

import (
	"time"

	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

const (
	minutesInADay         = 1440
	lastMicrosecondOfADay = 24*time.Hour - time.Microsecond
)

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
