package kcandle

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// KCandleSummaryDayDomain merges one UTC day of spot minutes into its hourly and daily summaries through the series merge itself, so a summary can never disagree with merging the minutes live.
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
func (summaryDayDomain KCandleSummaryDayDomain) ToEntity() KCandleSummaryDay {
	summaries := make([]KCandleSummary, 0, 25)
	for _, interval := range market.SummaryAggregationIntervals() {
		for _, bucket := range NewKCandleSeriesDomain(summaryDayDomain.symbol, interval, summaryDayDomain.kCandles).Buckets() {
			merged := bucket.ToDto()
			summaries = append(summaries, KCandleSummary{
				Symbol:              summaryDayDomain.symbol,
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
		Symbol:     summaryDayDomain.symbol,
		Day:        summaryDayDomain.day,
		Revision:   summaryDayDomain.revision,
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

func (dayDomain SummarizedDayDomain[Candle]) Day() time.Time {
	return dayDomain.day
}

func (dayDomain SummarizedDayDomain[Candle]) Revision() int64 {
	return dayDomain.revision
}

// IsSummarized is false for a day whose summaries were voided by a later minute write.
func (dayDomain SummarizedDayDomain[Candle]) IsSummarized() bool {
	return dayDomain.isSummarized
}

func (dayDomain SummarizedDayDomain[Candle]) Candles() []Candle {
	candles := make([]Candle, 0, len(dayDomain.summaries))
	for _, summary := range dayDomain.summaries {
		candles = append(candles, summary.Candle)
	}

	return candles
}

// CandlesWithin leaves out the summaries of a freshly merged day that the plan did not ask for.
func (dayDomain SummarizedDayDomain[Candle]) CandlesWithin(planDomain KCandleSummaryPlanDomain) []Candle {
	candles := make([]Candle, 0, len(dayDomain.summaries))
	for _, summary := range dayDomain.summaries {
		if planDomain.IncludesSummary(summary.Interval, summary.Candle.OpenedAt()) {
			candles = append(candles, summary.Candle)
		}
	}

	return candles
}

// KCandleSummaryDayLength is the unit summaries are filled, invalidated and versioned in: one UTC day, the coarsest bucket, so every hour belongs to exactly one day.
const KCandleSummaryDayLength = 24 * time.Hour

// KCandleSummaryPlanDomain splits a coarse series request into finished days' summaries and live-merged minutes at both ends, so a request holds about a day of minutes at most.
// Stretch ends stop one microsecond short, the storage's precision, so a boundary minute is never read twice.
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

// UsesSummaries is false for fine intervals and for requests too short to contain one whole finished bucket; those keep merging minutes as before.
func (planDomain KCandleSummaryPlanDomain) UsesSummaries() bool {
	return planDomain.usesSummaries
}

func (planDomain KCandleSummaryPlanDomain) Symbol() string {
	return planDomain.rangeQuery.symbol
}

func (planDomain KCandleSummaryPlanDomain) SummaryInterval() market.AggregationIntervalVo {
	return planDomain.summaryInterval.Value()
}

func (planDomain KCandleSummaryPlanDomain) SummarizedStart() time.Time {
	return planDomain.summarizedStart
}

func (planDomain KCandleSummaryPlanDomain) SummarizedEnd() time.Time {
	return planDomain.summarizedEnd
}

// MinuteStretches are the partial bucket before the summarized stretch, if any, and everything from its end on, which is at most one bucket or today and nothing when the range ends with a summarized bucket.
func (planDomain KCandleSummaryPlanDomain) MinuteStretches() []KCandleQueryDomain {
	stretches := make([]KCandleQueryDomain, 0, 2)
	if planDomain.rangeQuery.startTime.Before(planDomain.summarizedStart) {
		stretches = append(stretches, KCandleQueryDomain{
			symbol:    planDomain.rangeQuery.symbol,
			startTime: planDomain.rangeQuery.startTime,
			endTime:   planDomain.summarizedStart.Add(-time.Microsecond),
		})
	}

	if planDomain.summarizedEnd.After(planDomain.rangeQuery.endTime) {
		return stretches
	}

	return append(stretches, KCandleQueryDomain{
		symbol:    planDomain.rangeQuery.symbol,
		startTime: planDomain.summarizedEnd,
		endTime:   planDomain.rangeQuery.endTime,
	})
}

// DaysToSummarize lists, earliest first, the days the summarized stretch touches that are not among the summarized ones.
func (planDomain KCandleSummaryPlanDomain) DaysToSummarize(summarizedDays []time.Time) []time.Time {
	isSummarized := make(map[time.Time]bool, len(summarizedDays))
	for _, summarizedDay := range summarizedDays {
		isSummarized[summarizedDay.UTC()] = true
	}

	daysToSummarize := make([]time.Time, 0)
	for day := planDomain.summarizedStart.UTC().Truncate(KCandleSummaryDayLength); day.Before(planDomain.summarizedEnd); day = day.Add(KCandleSummaryDayLength) {
		if !isSummarized[day] {
			daysToSummarize = append(daysToSummarize, day)
		}
	}

	return daysToSummarize
}

// DaysFromFirstMinute drops the days before the one holding the stretch's earliest minute, which have nothing to merge.
func (planDomain KCandleSummaryPlanDomain) DaysFromFirstMinute(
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
func (planDomain KCandleSummaryPlanDomain) DayStretch(day time.Time) KCandleQueryDomain {
	return KCandleQueryDomain{
		symbol:    planDomain.rangeQuery.symbol,
		startTime: day,
		endTime:   day.Add(KCandleSummaryDayLength - time.Microsecond),
	}
}

// StretchFromDay is everything from the day up to the summarized end, probed once so a stretch with no minutes at all is not merged day by day.
func (planDomain KCandleSummaryPlanDomain) StretchFromDay(day time.Time) KCandleQueryDomain {
	return KCandleQueryDomain{
		symbol:    planDomain.rangeQuery.symbol,
		startTime: day,
		endTime:   planDomain.summarizedEnd.Add(-time.Microsecond),
	}
}

// IncludesSummary tells a freshly merged day's summaries that belong to this request from the rest of that day.
func (planDomain KCandleSummaryPlanDomain) IncludesSummary(
	interval market.AggregationIntervalVo, openTime time.Time,
) bool {
	return interval == planDomain.summaryInterval.Value() &&
		!openTime.Before(planDomain.summarizedStart) && openTime.Before(planDomain.summarizedEnd)
}
