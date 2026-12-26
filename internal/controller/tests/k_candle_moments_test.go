package controller_test

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

const queryMaxResults = 1000

func at(hour int, minute int) time.Time {
	return time.Date(2026, 8, 29, hour, minute, 0, 0, time.UTC)
}

func kCandleAt(openTime time.Time, closePrice string) kcandle.KCandle {
	return kcandle.KCandle{
		Symbol: "BTCUSDT", OpenTime: openTime,
		Open:  decimal.RequireFromString("100"),
		High:  decimal.RequireFromString("120"),
		Low:   decimal.RequireFromString("90"),
		Close: decimal.RequireFromString(closePrice),
	}
}
