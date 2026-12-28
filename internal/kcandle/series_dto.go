package kcandle

import "time"

// KCandleQueryDto is a stretch as asked for, both ends included.
type KCandleQueryDto struct {
	Symbol    string
	StartTime time.Time
	EndTime   time.Time
}

// KCandleSeriesQueryDto takes either an Interval or a DisplayableCandleCount, never both;
// neither means one minute.
type KCandleSeriesQueryDto struct {
	Symbol    string
	StartTime time.Time
	EndTime   time.Time
	// Interval is raw caller input; empty means none was declared.
	Interval string
	// DisplayableCandleCount is a pointer so an explicit zero, which is refused, is
	// distinguishable from not given.
	DisplayableCandleCount *int
}

// ToQueryDto drops the interval so the plain range query's validation rules apply unchanged.
func (k KCandleSeriesQueryDto) ToQueryDto() KCandleQueryDto {
	return KCandleQueryDto{
		Symbol:    k.Symbol,
		StartTime: k.StartTime,
		EndTime:   k.EndTime,
	}
}

// KCandleSeriesDto candles are earliest first, and empty buckets are omitted.
type KCandleSeriesDto struct {
	Symbol   string       `json:"symbol"`
	Interval string       `json:"interval"`
	KCandles []KCandleDto `json:"kCandles"`
}
