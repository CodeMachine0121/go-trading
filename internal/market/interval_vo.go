package market

import "time"

// AggregationIntervalVo is how long one aggregated K candle covers; parsing and alignment live in AggregationIntervalDomain.
type AggregationIntervalVo string

const (
	// AggregationIntervalOneMinute is the default and matches a stored K candle, so aggregating at it changes nothing.
	AggregationIntervalOneMinute      AggregationIntervalVo = "1m"
	AggregationIntervalFiveMinutes    AggregationIntervalVo = "5m"
	AggregationIntervalFifteenMinutes AggregationIntervalVo = "15m"
	AggregationIntervalOneHour        AggregationIntervalVo = "1h"
	AggregationIntervalFourHours      AggregationIntervalVo = "4h"
	AggregationIntervalOneDay         AggregationIntervalVo = "1d"
)

// KCandleFetchWindowVo is one stretch of time to fetch K candles for; its Market field lets a routing source pick the right venue.
type KCandleFetchWindowVo struct {
	Symbol    string
	Market    MarketVo
	StartTime time.Time
	EndTime   time.Time
}

// NewKCandleFetchWindowVo normalizes both ends to UTC.
func NewKCandleFetchWindowVo(
	symbol string, market MarketVo, startTime time.Time, endTime time.Time,
) KCandleFetchWindowVo {
	return KCandleFetchWindowVo{
		Symbol:    symbol,
		Market:    market,
		StartTime: startTime.UTC(),
		EndTime:   endTime.UTC(),
	}
}

// IsEmpty reports a window that covers no K candle, e.g. a backfill with no gap.
func (kCandleFetchWindowVo KCandleFetchWindowVo) IsEmpty() bool {
	return kCandleFetchWindowVo.StartTime.After(kCandleFetchWindowVo.EndTime)
}
