package indicator

import (
	"time"

	"github.com/stretchr/testify/mock"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

const (
	minutesInADay         = 1440
	lastMicrosecondOfADay = 24*time.Hour - time.Microsecond
)

func octoberDay(day int) time.Time {
	return time.Date(2026, 10, day, 0, 0, 0, 0, time.UTC)
}

// stretchOf matches a query for exactly that stretch of time.
func stretchOf(startTime time.Time, endTime time.Time) any {
	return mock.MatchedBy(func(query kcandle.KCandleQueryDomain) bool {
		return query.StartTime().Equal(startTime) && query.EndTime().Equal(endTime)
	})
}
