package kcandle

import (
	"context"
	"time"
)

// SummarizedSeriesReader gathers a series' source candles for any market that keeps its minutes and their summaries,
// merging missing days one at a time so at most a day of minutes is held.
type SummarizedSeriesReader[Candle IOpenedCandle, SummaryDay ISummaryDay[Candle]] struct {
	candleRepository     ISummarizedCandleRepository[Candle]
	summaryDayRepository ISummaryDayRepository[SummaryDay]
	// mergeDay merges one day's minutes, read at that revision, into the day that is stored.
	mergeDay      func(symbol string, day time.Time, revision int64, minutes []Candle) SummaryDay
	summaryFlight *KCandleSummaryFlight[SummaryDay]
}

// NewSummarizedSeriesReader takes a nil summaryFlight as one of its own, for a reader that shares no merging.
func NewSummarizedSeriesReader[Candle IOpenedCandle, SummaryDay ISummaryDay[Candle]](
	candleRepository ISummarizedCandleRepository[Candle],
	summaryDayRepository ISummaryDayRepository[SummaryDay],
	mergeDay func(symbol string, day time.Time, revision int64, minutes []Candle) SummaryDay,
	summaryFlight *KCandleSummaryFlight[SummaryDay],
) SummarizedSeriesReader[Candle, SummaryDay] {
	if summaryFlight == nil {
		summaryFlight = NewKCandleSummaryFlight[SummaryDay]()
	}

	return SummarizedSeriesReader[Candle, SummaryDay]{
		candleRepository:     candleRepository,
		summaryDayRepository: summaryDayRepository,
		mergeDay:             mergeDay,
		summaryFlight:        summaryFlight,
	}
}

// KCandleSummarizedSeriesReader is the reader of the spot K candles.
type KCandleSummarizedSeriesReader = SummarizedSeriesReader[KCandle, KCandleSummaryDay]

func NewKCandleSummarizedSeriesReader(
	kCandleRepository IKCandleRepository,
	summaryDayRepository IKCandleSummaryDayRepository,
	summaryFlight *KCandleSummaryFlight[KCandleSummaryDay],
) KCandleSummarizedSeriesReader {
	return NewSummarizedSeriesReader(kCandleRepository, summaryDayRepository,
		func(symbol string, day time.Time, revision int64, minutes []KCandle) KCandleSummaryDay {
			return NewKCandleSummaryDayDomain(symbol, day, revision, minutes).ToEntity()
		}, summaryFlight)
}

// Read returns candles in the shape of stored minutes for any interval, so the series merges summaries exactly as it
// merges minutes.
func (reader SummarizedSeriesReader[Candle, SummaryDay]) Read(
	executionContext context.Context, seriesQueryDomain KCandleSeriesQueryDomain, now time.Time,
) ([]Candle, error) {
	planDomain := NewKCandleSummaryPlanDomain(seriesQueryDomain, now)
	if !planDomain.UsesSummaries() {
		return reader.candleRepository.FindInRange(
			executionContext, seriesQueryDomain.RangeQuery(), seriesQueryDomain.SourceCandleLimit())
	}

	sourceCandles, summariesError := reader.Summaries(executionContext, planDomain)
	if summariesError != nil {
		return nil, summariesError
	}

	for _, minuteStretch := range planDomain.MinuteStretches() {
		minutes, findError := reader.candleRepository.FindInRange(
			executionContext, minuteStretch, minuteStretch.MinuteCapacity())
		if findError != nil {
			return nil, findError
		}
		sourceCandles = append(sourceCandles, minutes...)
	}

	return sourceCandles, nil
}

// Summaries returns the plan's summaries in the shape of stored minutes, merging and storing the days that miss
// theirs. A day that changed while it was merged is used for this answer, but storing it is left to the next request,
// which will see the change.
func (reader SummarizedSeriesReader[Candle, SummaryDay]) Summaries(
	executionContext context.Context, planDomain KCandleSummaryPlanDomain,
) ([]Candle, error) {
	storedDays, findError := reader.summaryDayRepository.FindDaysInRange(executionContext,
		planDomain.Symbol(), planDomain.SummaryInterval(), planDomain.SummarizedStart(), planDomain.SummarizedEnd())
	if findError != nil {
		return nil, findError
	}

	summaries := make([]Candle, 0)
	summarizedDays := make([]time.Time, 0, len(storedDays))
	revisionByDay := make(map[time.Time]int64, len(storedDays))
	for _, storedDay := range storedDays {
		dayDomain := storedDay.ToDomain()
		revisionByDay[dayDomain.Day()] = dayDomain.Revision()
		if dayDomain.IsSummarized() {
			summarizedDays = append(summarizedDays, dayDomain.Day())
			summaries = append(summaries, dayDomain.Candles()...)
		}
	}

	daysToSummarize := planDomain.DaysToSummarize(summarizedDays)
	if len(daysToSummarize) > 0 {
		anyMinute, probeError := reader.candleRepository.FindInRange(
			executionContext, planDomain.StretchFromDay(daysToSummarize[0]), 1)
		if probeError != nil {
			return nil, probeError
		}
		// Nothing stored there yet (a mistyped symbol, or history not synced): leave the days for when minutes exist.
		if len(anyMinute) == 0 {
			return summaries, nil
		}
		daysToSummarize = planDomain.DaysFromFirstMinute(daysToSummarize, anyMinute[0].OpenedAt())
	}

	for _, day := range daysToSummarize {
		mergedDay, mergeError := reader.summaryFlight.Do(executionContext, planDomain.Symbol(), day,
			func(workContext context.Context) (SummaryDay, error) {
				var nothingMerged SummaryDay
				dayStretch := planDomain.DayStretch(day)
				minutes, minutesError := reader.candleRepository.FindInRange(
					workContext, dayStretch, dayStretch.MinuteCapacity())
				if minutesError != nil {
					return nothingMerged, minutesError
				}

				merged := reader.mergeDay(planDomain.Symbol(), day, revisionByDay[day], minutes)
				if _, saveError := reader.summaryDayRepository.SaveSummarized(workContext, merged); saveError != nil {
					return nothingMerged, saveError
				}

				return merged, nil
			})
		if mergeError != nil {
			return nil, mergeError
		}

		summaries = append(summaries, mergedDay.ToDomain().CandlesWithin(planDomain)...)
	}

	return summaries, nil
}

// ReadLatestBuckets gathers the source candles of the latest finished buckets an indicator calculation needs, reading
// summaries stretch by stretch and jumping over stretches with no candles until enough buckets are found or history
// runs out.
func (reader SummarizedSeriesReader[Candle, SummaryDay]) ReadLatestBuckets(
	executionContext context.Context, reachDomain IndicatorSourceReachDomain, now time.Time,
) ([]Candle, error) {
	if !reachDomain.ReadsSummaries() {
		return reader.candleRepository.FindLatestBefore(
			executionContext, reachDomain.Symbol(), reachDomain.Cutoff(), reachDomain.SourceCandleLimit())
	}

	sourceCandles := make([]Candle, 0)
	for {
		stretchCandles, readError := reader.Read(executionContext, reachDomain.SeriesQuery(), now)
		if readError != nil {
			return nil, readError
		}
		sourceCandles = append(sourceCandles, stretchCandles...)

		openTimes := make([]time.Time, 0, len(stretchCandles))
		for _, stretchCandle := range stretchCandles {
			openTimes = append(openTimes, stretchCandle.OpenedAt())
		}
		reachDomain = reachDomain.CountingOpenTimes(openTimes)
		if reachDomain.IsCovered() {
			return sourceCandles, nil
		}

		earlierCandles, probeError := reader.candleRepository.FindLatestBefore(
			executionContext, reachDomain.Symbol(), reachDomain.EarlierCutoff(), 1)
		if probeError != nil {
			return nil, probeError
		}
		if len(earlierCandles) == 0 {
			return sourceCandles, nil
		}

		reachDomain = reachDomain.ReachingBackTo(earlierCandles[0].OpenedAt())
	}
}
