package vo

import "time"

// ReplayMonthVo is one calendar month a replay covers whole, with the first and last candle replayed in it.
type ReplayMonthVo struct {
	// Month is written as 2026-01.
	Month         string
	FirstOpenTime time.Time
	LastOpenTime  time.Time
}

func (replayMonthVo ReplayMonthVo) Holds(moment time.Time) bool {
	return !moment.Before(replayMonthVo.FirstOpenTime) && !moment.After(replayMonthVo.LastOpenTime)
}
