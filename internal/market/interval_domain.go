package market

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// KCandleInterval is the single definition of a stored K candle's length; sources, ingestion, aggregation and session closes all derive from it.
const KCandleInterval = time.Minute

// selectableAggregationInterval keeps each interval and its length together so neither can be declared without the other.
type selectableAggregationInterval struct {
	value    AggregationIntervalVo
	duration time.Duration
}

// selectableAggregationIntervals is ordered shortest first (also the order offered in error messages), and every length must divide a day exactly.
// Buckets are cut from UTC midnight and backfill aligns to the coarsest bucket edge, both of which rely on that invariant.
var selectableAggregationIntervals = []selectableAggregationInterval{
	{value: AggregationIntervalOneMinute, duration: KCandleInterval},
	{value: AggregationIntervalFiveMinutes, duration: 5 * time.Minute},
	{value: AggregationIntervalFifteenMinutes, duration: 15 * time.Minute},
	{value: AggregationIntervalOneHour, duration: time.Hour},
	{value: AggregationIntervalFourHours, duration: 4 * time.Hour},
	{value: AggregationIntervalOneDay, duration: 24 * time.Hour},
}

// AggregationIntervalDomain is one declared interval; its zero value is unusable and only returned with an error.
type AggregationIntervalDomain struct {
	value    AggregationIntervalVo
	duration time.Duration
}

// NewAggregationIntervalDomain defaults an empty declaration to one minute and matches case-insensitively.
// The error has no sentinel of its own so each caller can wrap it in its own validation error.
func NewAggregationIntervalDomain(declared string) (AggregationIntervalDomain, error) {
	normalizedDeclaration := strings.TrimSpace(declared)
	if normalizedDeclaration == "" {
		return newAggregationIntervalDomain(selectableAggregationIntervals[0]), nil
	}

	for _, selectableInterval := range selectableAggregationIntervals {
		if strings.EqualFold(string(selectableInterval.value), normalizedDeclaration) {
			return newAggregationIntervalDomain(selectableInterval), nil
		}
	}

	selectableSpellings := make([]string, 0, len(selectableAggregationIntervals))
	for _, selectableInterval := range selectableAggregationIntervals {
		selectableSpellings = append(selectableSpellings, string(selectableInterval.value))
	}

	return AggregationIntervalDomain{}, fmt.Errorf(
		"彙總刻度只能是 %s 其中之一", strings.Join(selectableSpellings, "、"))
}

// NewCoarsestAggregationIntervalDomain is the interval to align bucket edges to, since its edges are a subset of every other interval's.
// It compares lengths instead of trusting the list order.
func NewCoarsestAggregationIntervalDomain() AggregationIntervalDomain {
	return newAggregationIntervalDomain(coarsestSelectableAggregationInterval())
}

// NewFittingAggregationIntervalDomain returns the finest interval whose trading bucket count fits displayableCandleCount, falling back to the coarsest.
// Buckets are counted over the market's sessions rather than by dividing the duration, since a closed market does not tick evenly.
func NewFittingAggregationIntervalDomain(
	marketDomain MarketDomain,
	startTime time.Time,
	endTime time.Time,
	displayableCandleCount int,
) AggregationIntervalDomain {
	fittingInterval := coarsestSelectableAggregationInterval()
	for _, selectableInterval := range selectableAggregationIntervals {
		candidate := newAggregationIntervalDomain(selectableInterval)
		if candidate.TradingSlotCount(marketDomain, startTime, endTime) > displayableCandleCount {
			continue
		}

		if selectableInterval.duration < fittingInterval.duration {
			fittingInterval = selectableInterval
		}
	}

	return newAggregationIntervalDomain(fittingInterval)
}

// coarsestSelectableAggregationInterval compares lengths rather than trusting the list order.
func coarsestSelectableAggregationInterval() selectableAggregationInterval {
	coarsestInterval := selectableAggregationIntervals[0]
	for _, selectableInterval := range selectableAggregationIntervals {
		if selectableInterval.duration > coarsestInterval.duration {
			coarsestInterval = selectableInterval
		}
	}

	return coarsestInterval
}

// KCandleSummaryIntervalValues lets storage drop exactly the summary rows a day holds without knowing which lengths are stored.
func KCandleSummaryIntervalValues() []AggregationIntervalVo {
	values := make([]AggregationIntervalVo, 0, 2)
	for _, interval := range SummaryAggregationIntervals() {
		values = append(values, interval.value)
	}

	return values
}

// SummaryAggregationIntervals are the lengths summaries are stored at, finest first: the intervals that are their own summary.
func SummaryAggregationIntervals() []AggregationIntervalDomain {
	storedIntervals := make([]AggregationIntervalDomain, 0, 2)
	for _, selectableInterval := range selectableAggregationIntervals {
		candidate := newAggregationIntervalDomain(selectableInterval)
		if summary, hasSummary := candidate.SummaryInterval(); hasSummary && summary.value == candidate.value {
			storedIntervals = append(storedIntervals, candidate)
		}
	}

	return storedIntervals
}

// newAggregationIntervalDomain is the only constructor, so an interval never exists without its length.
func newAggregationIntervalDomain(selectableInterval selectableAggregationInterval) AggregationIntervalDomain {
	return AggregationIntervalDomain(selectableInterval)
}

func (aggregationIntervalDomain AggregationIntervalDomain) Value() AggregationIntervalVo {
	return aggregationIntervalDomain.value
}

func (aggregationIntervalDomain AggregationIntervalDomain) Duration() time.Duration {
	return aggregationIntervalDomain.duration
}

// SummaryInterval is the stored summary a coarse interval is merged from: hours for one and four hours, days for a day; finer intervals have none and keep merging minutes.
func (aggregationIntervalDomain AggregationIntervalDomain) SummaryInterval() (AggregationIntervalDomain, bool) {
	summarizedValue := map[AggregationIntervalVo]AggregationIntervalVo{
		AggregationIntervalOneHour:   AggregationIntervalOneHour,
		AggregationIntervalFourHours: AggregationIntervalOneHour,
		AggregationIntervalOneDay:    AggregationIntervalOneDay,
	}[aggregationIntervalDomain.value]

	for _, selectableInterval := range selectableAggregationIntervals {
		if selectableInterval.value == summarizedValue {
			return newAggregationIntervalDomain(selectableInterval), true
		}
	}

	return AggregationIntervalDomain{}, false
}

func (aggregationIntervalDomain AggregationIntervalDomain) BucketStart(moment time.Time) time.Time {
	return bucketStartOf(moment, aggregationIntervalDomain.duration)
}

// BucketEnd is the last instant of the bucket starting at bucketStart, so a range from one to the other reads exactly one bucket.
func (aggregationIntervalDomain AggregationIntervalDomain) BucketEnd(bucketStart time.Time) time.Time {
	return bucketStart.Add(aggregationIntervalDomain.duration - time.Nanosecond)
}

// bucketStartOf cuts buckets from UTC midnight so a moment always lands in the same bucket; intervals and markets share it to keep that rule in one place.
func bucketStartOf(moment time.Time, bucketDuration time.Duration) time.Time {
	return moment.UTC().Truncate(bucketDuration)
}

// BucketCount includes both ends, so a range within one bucket counts as one.
func (aggregationIntervalDomain AggregationIntervalDomain) BucketCount(
	startTime time.Time, endTime time.Time,
) int {
	firstBucketStart := aggregationIntervalDomain.BucketStart(startTime)
	lastBucketStart := aggregationIntervalDomain.BucketStart(endTime)

	return int(lastBucketStart.Sub(firstBucketStart)/aggregationIntervalDomain.duration) + 1
}

// TradingSlotCount asks the market to count buckets over its sessions, since a bucket catching one minute of trading is a whole candle (a Taiwan day is five hourly buckets, not four).
// The floor of one is load-bearing: series queries over a closed stretch must still get an empty series rather than a refusal.
func (aggregationIntervalDomain AggregationIntervalDomain) TradingSlotCount(
	marketDomain MarketDomain, startTime time.Time, endTime time.Time,
) int {
	return max(1, marketDomain.TradingBucketCountBetween(
		startTime, endTime, aggregationIntervalDomain.duration))
}

// SourceCandleCount is the upper bound of stored K candles the buckets can hold, used as a read limit.
func (aggregationIntervalDomain AggregationIntervalDomain) SourceCandleCount(bucketCount int) int {
	candlesPerBucket := int(aggregationIntervalDomain.duration / KCandleInterval)

	return bucketCount * candlesPerBucket
}

// ErrObservationWindowValidation marks a window with no start or with start not before end; callers wrap it in their own sentinels.
var ErrObservationWindowValidation = errors.New("observation window validation failed")

// ObservationWindowDomain is a settled, ordered stretch no later than now; it knows nothing about candles or markets, so backtests can reuse it.
type ObservationWindowDomain struct {
	startTime time.Time
	endTime   time.Time
}

// NewObservationWindowDomain clamps a missing or future end to now, and refuses a missing start or a start not strictly before the end.
func NewObservationWindowDomain(
	declaredStartTime time.Time, declaredEndTime time.Time, now time.Time,
) (ObservationWindowDomain, error) {
	endTime := declaredEndTime
	if endTime.IsZero() || endTime.After(now) {
		endTime = now
	}

	if declaredStartTime.IsZero() {
		return ObservationWindowDomain{}, fmt.Errorf(
			"%w: 必須指定要看哪一段的起點", ErrObservationWindowValidation)
	}

	if !declaredStartTime.Before(endTime) {
		return ObservationWindowDomain{}, fmt.Errorf(
			"%w: 要看的那一段起點必須早於終點", ErrObservationWindowValidation)
	}

	return ObservationWindowDomain{
		startTime: declaredStartTime.UTC(),
		endTime:   endTime.UTC(),
	}, nil
}

func (observationWindowDomain ObservationWindowDomain) StartTime() time.Time {
	return observationWindowDomain.startTime
}

// EndTime is also the moment anything reading the window computes up to.
func (observationWindowDomain ObservationWindowDomain) EndTime() time.Time {
	return observationWindowDomain.endTime
}
