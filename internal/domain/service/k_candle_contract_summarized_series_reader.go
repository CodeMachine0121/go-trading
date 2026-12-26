package service

import (
	"context"
	"time"

	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// KCandleContractSummarizedSeriesReader gathers a contract series' source candles, merging missing days one at a time so at most a day of minutes is held.
type KCandleContractSummarizedSeriesReader struct {
	kCandleContractRepository domaininterface.IKCandleContractRepository
	summaryDayRepository      domaininterface.IKCandleContractSummaryDayRepository
	summaryFlight             *kcandle.KCandleSummaryFlight[entities.KCandleContractSummaryDay]
}

func NewKCandleContractSummarizedSeriesReader(
	kCandleContractRepository domaininterface.IKCandleContractRepository,
	summaryDayRepository domaininterface.IKCandleContractSummaryDayRepository,
	summaryFlight *kcandle.KCandleSummaryFlight[entities.KCandleContractSummaryDay],
) KCandleContractSummarizedSeriesReader {
	if summaryFlight == nil {
		summaryFlight = kcandle.NewKCandleSummaryFlight[entities.KCandleContractSummaryDay]()
	}
	return KCandleContractSummarizedSeriesReader{
		kCandleContractRepository: kCandleContractRepository,
		summaryDayRepository:      summaryDayRepository,
		summaryFlight:             summaryFlight,
	}
}

func (reader KCandleContractSummarizedSeriesReader) read(
	executionContext context.Context, seriesQueryDomain kcandle.KCandleSeriesQueryDomain, now time.Time,
) ([]entities.KCandleContract, error) {
	planDomain := kcandle.NewKCandleSummaryPlanDomain(seriesQueryDomain, now)
	if !planDomain.UsesSummaries() {
		return reader.kCandleContractRepository.FindInRange(
			executionContext, seriesQueryDomain.RangeQuery(), seriesQueryDomain.SourceCandleLimit())
	}

	summaries, summariesError := reader.Summaries(executionContext, planDomain)
	if summariesError != nil {
		return nil, summariesError
	}

	sourceCandles := make([]entities.KCandleContract, 0, len(summaries))
	for _, summary := range summaries {
		sourceCandles = append(sourceCandles, summary.ToKCandleContract())
	}
	for _, minuteStretch := range planDomain.MinuteStretches() {
		minutes, findError := reader.kCandleContractRepository.FindInRange(
			executionContext, minuteStretch, minuteStretch.MinuteCapacity())
		if findError != nil {
			return nil, findError
		}
		sourceCandles = append(sourceCandles, minutes...)
	}

	return sourceCandles, nil
}

// Summaries uses a day merged while it changed for this answer but leaves storing it to the next request, which will see the change.
func (reader KCandleContractSummarizedSeriesReader) Summaries(
	executionContext context.Context, planDomain kcandle.KCandleSummaryPlanDomain,
) ([]entities.KCandleContractSummary, error) {
	summaryDays, findError := reader.summaryDayRepository.FindDaysInRange(executionContext,
		planDomain.Symbol(), planDomain.SummaryInterval(), planDomain.SummarizedStart(), planDomain.SummarizedEnd())
	if findError != nil {
		return nil, findError
	}

	summaries := make([]entities.KCandleContractSummary, 0)
	summarizedDays := make([]time.Time, 0, len(summaryDays))
	revisionByDay := make(map[time.Time]int64, len(summaryDays))
	for _, summaryDay := range summaryDays {
		revisionByDay[summaryDay.Day] = summaryDay.Revision
		if summaryDay.Summarized {
			summarizedDays = append(summarizedDays, summaryDay.Day)
			summaries = append(summaries, summaryDay.Summaries...)
		}
	}

	daysToSummarize := planDomain.DaysToSummarize(summarizedDays)
	if len(daysToSummarize) > 0 {
		probeStretch := planDomain.StretchFromDay(daysToSummarize[0])
		anyMinute, probeError := reader.kCandleContractRepository.FindInRange(executionContext, probeStretch, 1)
		if probeError != nil {
			return nil, probeError
		}
		// Nothing stored there yet (a mistyped symbol, or history not synced): leave the days for when minutes exist.
		if len(anyMinute) == 0 {
			daysToSummarize = nil
		} else {
			daysToSummarize = planDomain.DaysFromFirstMinute(daysToSummarize, anyMinute[0].OpenTime)
		}
	}

	for _, day := range daysToSummarize {
		dayQuery := planDomain.DayStretch(day)
		revision := revisionByDay[day]
		mergedDay, mergeError := reader.summaryFlight.Do(
			executionContext, planDomain.Symbol(), day,
			func(workContext context.Context) (entities.KCandleContractSummaryDay, error) {
				minutes, minutesError := reader.kCandleContractRepository.FindInRange(
					workContext, dayQuery, dayQuery.MinuteCapacity())
				if minutesError != nil {
					return entities.KCandleContractSummaryDay{}, minutesError
				}

				merged := domains.NewKCandleContractSummaryDayDomain(
					planDomain.Symbol(), day, revision, minutes).ToEntity()
				if _, saveError := reader.summaryDayRepository.SaveSummarized(workContext, merged); saveError != nil {
					return entities.KCandleContractSummaryDay{}, saveError
				}

				return merged, nil
			})
		if mergeError != nil {
			return nil, mergeError
		}

		for _, summary := range mergedDay.Summaries {
			if planDomain.IncludesSummary(market.AggregationIntervalVo(summary.Interval), summary.OpenTime) {
				summaries = append(summaries, summary)
			}
		}
	}

	return summaries, nil
}

// ReadLatestBuckets gathers the source candles of the latest finished buckets an indicator calculation needs, reading summaries stretch by stretch and jumping over stretches with no candles until enough buckets are found or history runs out.
func (reader KCandleContractSummarizedSeriesReader) ReadLatestBuckets(
	executionContext context.Context, reachDomain kcandle.IndicatorSourceReachDomain, now time.Time,
) ([]entities.KCandleContract, error) {
	if !reachDomain.ReadsSummaries() {
		return reader.kCandleContractRepository.FindLatestBefore(
			executionContext, reachDomain.Symbol(), reachDomain.Cutoff(), reachDomain.SourceCandleLimit())
	}

	sourceCandles := make([]entities.KCandleContract, 0)
	for {
		stretchCandles, readError := reader.read(executionContext, reachDomain.SeriesQuery(), now)
		if readError != nil {
			return nil, readError
		}
		sourceCandles = append(sourceCandles, stretchCandles...)

		openTimes := make([]time.Time, 0, len(stretchCandles))
		for _, stretchCandle := range stretchCandles {
			openTimes = append(openTimes, stretchCandle.OpenTime)
		}
		reachDomain = reachDomain.CountingOpenTimes(openTimes)
		if reachDomain.IsCovered() {
			return sourceCandles, nil
		}

		earlierCandles, probeError := reader.kCandleContractRepository.FindLatestBefore(
			executionContext, reachDomain.Symbol(), reachDomain.EarlierCutoff(), 1)
		if probeError != nil {
			return nil, probeError
		}
		if len(earlierCandles) == 0 {
			return sourceCandles, nil
		}

		reachDomain = reachDomain.ReachingBackTo(earlierCandles[0].OpenTime)
	}
}
