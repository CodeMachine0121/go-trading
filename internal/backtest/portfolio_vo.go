package backtest

import (
	"time"

	"github.com/shopspring/decimal"
)

// DailyCloseVo is a symbol's last price on one of its market's own dates, written as UTC midnight.
type DailyCloseVo struct {
	Date  time.Time
	Close decimal.Decimal
}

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

// Covering stretches over another replay of the same month, whose first or last candle may lie outside this one's.
func (replayMonthVo ReplayMonthVo) Covering(other ReplayMonthVo) ReplayMonthVo {
	if other.FirstOpenTime.Before(replayMonthVo.FirstOpenTime) {
		replayMonthVo.FirstOpenTime = other.FirstOpenTime
	}
	if other.LastOpenTime.After(replayMonthVo.LastOpenTime) {
		replayMonthVo.LastOpenTime = other.LastOpenTime
	}

	return replayMonthVo
}
