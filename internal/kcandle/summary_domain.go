package kcandle

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// KCandleSummaryDayDomain merges one UTC day of spot minutes into its hourly and daily summaries through the series
// merge itself, so a summary can never disagree with merging the minutes live.
type KCandleSummaryDayDomain struct {
	symbol   string
	day      time.Time
	revision int64
	kCandles []KCandle
}

func NewKCandleSummaryDayDomain(
	symbol string, day time.Time, revision int64, kCandles []KCandle,
) KCandleSummaryDayDomain {
	return KCandleSummaryDayDomain{symbol: symbol, day: day.UTC(), revision: revision, kCandles: kCandles}
}

// ToEntity is marked summarized even with no minutes, so a day without trading is not merged again on every request.
func (k KCandleSummaryDayDomain) ToEntity() KCandleSummaryDay {
	summaries := make([]KCandleSummary, 0, 25)
	for _, interval := range market.SummaryAggregationIntervals() {
		for _, bucket := range NewKCandleSeriesDomain(k.symbol, interval, k.kCandles).Buckets() {
			merged := bucket.ToDto()
			summaries = append(summaries, KCandleSummary{
				Symbol:              k.symbol,
				Interval:            string(interval.Value()),
				OpenTime:            merged.OpenTime,
				Open:                merged.Open,
				High:                merged.High,
				Low:                 merged.Low,
				Close:               merged.Close,
				Volume:              merged.Volume,
				QuoteVolume:         merged.QuoteVolume,
				TakerBuyBaseVolume:  merged.TakerBuyBaseVolume,
				TakerBuyQuoteVolume: merged.TakerBuyQuoteVolume,
			})
		}
	}

	return KCandleSummaryDay{
		Symbol:     k.symbol,
		Day:        k.day,
		Revision:   k.revision,
		Summarized: true,
		Summaries:  summaries,
	}
}

// SummarizedDayDomain is one stored UTC day of any market, its summaries in the shape of that market's stored minutes.
type SummarizedDayDomain[Candle IOpenedCandle] struct {
	day          time.Time
	revision     int64
	isSummarized bool
	summaries    []SummarizedCandleVo[Candle]
}

func NewSummarizedDayDomain[Candle IOpenedCandle](
	day time.Time, revision int64, isSummarized bool, summaries []SummarizedCandleVo[Candle],
) SummarizedDayDomain[Candle] {
	return SummarizedDayDomain[Candle]{
		day: day, revision: revision, isSummarized: isSummarized, summaries: summaries,
	}
}

func (s SummarizedDayDomain[Candle]) Day() time.Time {
	return s.day
}

func (s SummarizedDayDomain[Candle]) Revision() int64 {
	return s.revision
}

// IsSummarized is false for a day whose summaries were voided by a later minute write.
func (s SummarizedDayDomain[Candle]) IsSummarized() bool {
	return s.isSummarized
}

func (s SummarizedDayDomain[Candle]) Candles() []Candle {
	candles := make([]Candle, 0, len(s.summaries))
	for _, summary := range s.summaries {
		candles = append(candles, summary.Candle)
	}

	return candles
}

// CandlesWithin leaves out the summaries of a freshly merged day that the plan did not ask for.
func (s SummarizedDayDomain[Candle]) CandlesWithin(planDomain KCandleSummaryPlanDomain) []Candle {
	candles := make([]Candle, 0, len(s.summaries))
	for _, summary := range s.summaries {
		if planDomain.IncludesSummary(summary.Interval, summary.Candle.OpenedAt()) {
			candles = append(candles, summary.Candle)
		}
	}

	return candles
}

// KCandleSummaryDayLength is the unit summaries are filled, invalidated and versioned in: one UTC day, the coarsest
// bucket, so every hour belongs to exactly one day.
const KCandleSummaryDayLength = 24 * time.Hour

// KCandleSummaryPlanDomain splits a coarse series request into finished days' summaries and live-merged minutes at both
// ends, so a request holds about a day of minutes at most. Stretch ends stop one microsecond short, the storage's
// precision, so a boundary minute is never read twice.
type KCandleSummaryPlanDomain struct {
	rangeQuery      KCandleQueryDomain
	summaryInterval market.AggregationIntervalDomain
	usesSummaries   bool
	summarizedStart time.Time
	summarizedEnd   time.Time
}

// NewKCandleSummaryPlanDomain keeps today out of the summarized stretch, since only finished days are summarized.
func NewKCandleSummaryPlanDomain(
	seriesQueryDomain KCandleSeriesQueryDomain, now time.Time,
) KCandleSummaryPlanDomain {
	rangeQuery := seriesQueryDomain.rangeQuery
	interval := seriesQueryDomain.interval

	summarizedStart := interval.BucketStart(rangeQuery.startTime)
	if summarizedStart.Before(rangeQuery.startTime) {
		summarizedStart = summarizedStart.Add(interval.Duration())
	}

	// A range ending on a bucket's last instant covers that bucket whole, so it is summarized too.
	summarizedEnd := interval.BucketStart(rangeQuery.endTime.Add(time.Microsecond))
	if todayStart := now.UTC().Truncate(KCandleSummaryDayLength); todayStart.Before(summarizedEnd) {
		summarizedEnd = todayStart
	}

	summaryInterval, hasSummaries := interval.SummaryInterval()

	return KCandleSummaryPlanDomain{
		rangeQuery:      rangeQuery,
		summaryInterval: summaryInterval,
		usesSummaries:   hasSummaries && summarizedStart.Before(summarizedEnd),
		summarizedStart: summarizedStart,
		summarizedEnd:   summarizedEnd,
	}
}

// UsesSummaries is false for fine intervals and for requests too short to contain one whole finished bucket; those keep
// merging minutes as before.
func (k KCandleSummaryPlanDomain) UsesSummaries() bool {
	return k.usesSummaries
}

func (k KCandleSummaryPlanDomain) Symbol() string {
	return k.rangeQuery.symbol
}

func (k KCandleSummaryPlanDomain) SummaryInterval() market.AggregationIntervalVo {
	return k.summaryInterval.Value()
}

func (k KCandleSummaryPlanDomain) SummarizedStart() time.Time {
	return k.summarizedStart
}

func (k KCandleSummaryPlanDomain) SummarizedEnd() time.Time {
	return k.summarizedEnd
}

// MinuteStretches are the partial bucket before the summarized stretch, if any, and everything from its end on, which
// is at most one bucket or today and nothing when the range ends with a summarized bucket.
func (k KCandleSummaryPlanDomain) MinuteStretches() []KCandleQueryDomain {
	stretches := make([]KCandleQueryDomain, 0, 2)
	if k.rangeQuery.startTime.Before(k.summarizedStart) {
		stretches = append(stretches, KCandleQueryDomain{
			symbol:    k.rangeQuery.symbol,
			startTime: k.rangeQuery.startTime,
			endTime:   k.summarizedStart.Add(-time.Microsecond),
		})
	}

	if k.summarizedEnd.After(k.rangeQuery.endTime) {
		return stretches
	}

	return append(stretches, KCandleQueryDomain{
		symbol:    k.rangeQuery.symbol,
		startTime: k.summarizedEnd,
		endTime:   k.rangeQuery.endTime,
	})
}

// DaysToSummarize lists, earliest first, the days the summarized stretch touches that are not among the summarized
// ones.
func (k KCandleSummaryPlanDomain) DaysToSummarize(summarizedDays []time.Time) []time.Time {
	isSummarized := make(map[time.Time]bool, len(summarizedDays))
	for _, summarizedDay := range summarizedDays {
		isSummarized[summarizedDay.UTC()] = true
	}

	daysToSummarize := make([]time.Time, 0)
	for day := k.summarizedStart.UTC().Truncate(KCandleSummaryDayLength); day.Before(k.summarizedEnd); day = day.Add(KCandleSummaryDayLength) {
		if !isSummarized[day] {
			daysToSummarize = append(daysToSummarize, day)
		}
	}

	return daysToSummarize
}

// DaysFromFirstMinute drops the days before the one holding the stretch's earliest minute, which have nothing to merge.
func (k KCandleSummaryPlanDomain) DaysFromFirstMinute(
	daysToSummarize []time.Time, firstMinuteOpenTime time.Time,
) []time.Time {
	firstMinuteDay := firstMinuteOpenTime.UTC().Truncate(KCandleSummaryDayLength)
	daysWithMinutes := make([]time.Time, 0, len(daysToSummarize))
	for _, day := range daysToSummarize {
		if !day.Before(firstMinuteDay) {
			daysWithMinutes = append(daysWithMinutes, day)
		}
	}

	return daysWithMinutes
}

// DayStretch is every minute of one day the plan summarizes, the unit a missing day is merged in.
func (k KCandleSummaryPlanDomain) DayStretch(day time.Time) KCandleQueryDomain {
	return KCandleQueryDomain{
		symbol:    k.rangeQuery.symbol,
		startTime: day,
		endTime:   day.Add(KCandleSummaryDayLength - time.Microsecond),
	}
}

// StretchFromDay is everything from the day up to the summarized end, probed once so a stretch with no minutes at all
// is not merged day by day.
func (k KCandleSummaryPlanDomain) StretchFromDay(day time.Time) KCandleQueryDomain {
	return KCandleQueryDomain{
		symbol:    k.rangeQuery.symbol,
		startTime: day,
		endTime:   k.summarizedEnd.Add(-time.Microsecond),
	}
}

// IncludesSummary tells a freshly merged day's summaries that belong to this request from the rest of that day.
func (k KCandleSummaryPlanDomain) IncludesSummary(
	interval market.AggregationIntervalVo, openTime time.Time,
) bool {
	return interval == k.summaryInterval.Value() &&
		!openTime.Before(k.summarizedStart) && openTime.Before(k.summarizedEnd)
}
