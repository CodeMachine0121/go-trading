package indicator

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// ContractKCandleAlignmentDomain lines funding settlements and position statistics up with finished contract bars for a
// script. Every figure on a bar comes from strictly before its close (a record stamped at the close belongs to the next
// bar), and missing figures are zero, as ContractKCandleVo documents.
type ContractKCandleAlignmentDomain struct {
	interval market.AggregationIntervalDomain
	// buckets are oldest first and never empty.
	buckets []contractkcandle.ContractKCandleDto
}

// NewContractKCandleAlignmentDomain takes buckets oldest first; only buckets with a contract K candle become bars,
// whatever settlements or statistics the stretch holds.
func NewContractKCandleAlignmentDomain(
	interval market.AggregationIntervalDomain, buckets []contractkcandle.ContractKCandleDto,
) ContractKCandleAlignmentDomain {
	return ContractKCandleAlignmentDomain{interval: interval, buckets: buckets}
}

// Buckets are the finished bars, oldest first and never empty.
func (c ContractKCandleAlignmentDomain) Buckets() []contractkcandle.ContractKCandleDto {
	return c.buckets
}

func (c ContractKCandleAlignmentDomain) OpenTimes() []time.Time {
	openTimes := make([]time.Time, 0, len(c.buckets))
	for _, bucket := range c.buckets {
		openTimes = append(openTimes, bucket.OpenTime.UTC())
	}

	return openTimes
}

// SettlementLeadInCutoff is the first bar's open; the latest settlement before it (the rate in force at the start) must
// be queried separately since it may be arbitrarily far back.
func (c ContractKCandleAlignmentDomain) SettlementLeadInCutoff() time.Time {
	return c.buckets[0].OpenTime.UTC()
}

// SettlementQuery spans from the first bar's open to the last bar's close.
func (c ContractKCandleAlignmentDomain) SettlementQuery() kcandle.KCandleQueryDomain {
	return c.queryReachingBack(0)
}

// SettlementReadLimit assumes no contract settles more often than hourly.
func (c ContractKCandleAlignmentDomain) SettlementReadLimit() int {
	return c.readLimitReachingBack(0, time.Hour)
}

// StatisticQuery reaches one statistic interval before the first bar, the furthest a finer bar may look back.
func (c ContractKCandleAlignmentDomain) StatisticQuery() kcandle.KCandleQueryDomain {
	return c.queryReachingBack(contractmarketdata.ContractPositionStatisticInterval)
}

func (c ContractKCandleAlignmentDomain) StatisticReadLimit() int {
	return c.readLimitReachingBack(contractmarketdata.ContractPositionStatisticInterval, contractmarketdata.ContractPositionStatisticInterval)
}

// Aligning gives each bar the rate of the latest settlement before its close, whether one fell inside the bar, and the
// latest position statistic before its close if inside the bar or within one statistic interval of the close (else
// zeros, so stale data never looks current). Inputs may arrive in any order; the settlements should include the lead-in
// one from SettlementLeadInCutoff.
func (c ContractKCandleAlignmentDomain) Aligning(
	settlements []contractmarketdata.ContractFundingRateSettlement,
	statistics []contractmarketdata.ContractPositionStatistic,
) []contractkcandle.ContractKCandleVo {
	settlementTimeline := newTimelineDomain(settlements, func(settlement contractmarketdata.ContractFundingRateSettlement) time.Time {
		return settlement.SettlementTime
	})
	statisticTimeline := newTimelineDomain(statistics, func(statistic contractmarketdata.ContractPositionStatistic) time.Time {
		return statistic.StatisticTime
	})

	contractKCandleVos := make([]contractkcandle.ContractKCandleVo, 0, len(c.buckets))
	for _, bucket := range c.buckets {
		bucketStart := bucket.OpenTime.UTC()
		bucketEnd := bucketStart.Add(c.interval.Duration())
		contractKCandleVo := bucket.ToVo()

		if latestSettlement, isSettled := settlementTimeline.latestBefore(bucketEnd); isSettled {
			contractKCandleVo.FundingRate = latestSettlement.FundingRate.InexactFloat64()
			contractKCandleVo.FundingSettledInBar = !latestSettlement.SettlementTime.Before(bucketStart)
		}

		if latestStatistic, isMeasured := statisticTimeline.latestBefore(bucketEnd); isMeasured &&
			c.isRecentEnoughStatistic(latestStatistic.StatisticTime, bucketStart, bucketEnd) {
			contractKCandleVo.OpenInterest = latestStatistic.OpenInterest.InexactFloat64()
			contractKCandleVo.OpenInterestValue = latestStatistic.OpenInterestValue.InexactFloat64()
			contractKCandleVo.AccountLongShare = latestStatistic.AccountLongShare.InexactFloat64()
			contractKCandleVo.AccountShortShare = latestStatistic.AccountShortShare.InexactFloat64()
			contractKCandleVo.AccountLongShortRatio = latestStatistic.AccountLongShortRatio.InexactFloat64()
			contractKCandleVo.TopTraderPositionLongShare = latestStatistic.TopTraderPositionLongShare.InexactFloat64()
			contractKCandleVo.TopTraderPositionShortShare = latestStatistic.TopTraderPositionShortShare.InexactFloat64()
			contractKCandleVo.TopTraderPositionLongShortRatio = latestStatistic.TopTraderPositionLongShortRatio.InexactFloat64()
		}

		contractKCandleVos = append(contractKCandleVos, contractKCandleVo)
	}

	return contractKCandleVos
}

// StatisticTimesInUse picks, earliest first, the one statistic time each bar would take from these, so only those
// statistics need reading; Aligning over just them gives the same bars.
func (c ContractKCandleAlignmentDomain) StatisticTimesInUse(statisticTimes []time.Time) []time.Time {
	statisticTimeline := newTimelineDomain(statisticTimes, func(statisticTime time.Time) time.Time { return statisticTime })

	statisticTimesInUse := make([]time.Time, 0, len(c.buckets))
	for _, bucket := range c.buckets {
		bucketStart := bucket.OpenTime.UTC()
		bucketEnd := bucketStart.Add(c.interval.Duration())

		latestStatisticTime, isMeasured := statisticTimeline.latestBefore(bucketEnd)
		if !isMeasured {
			continue
		}

		// Bars finer than the statistic interval can share one statistic.
		alreadyInUse := len(statisticTimesInUse) > 0 &&
			statisticTimesInUse[len(statisticTimesInUse)-1].Equal(latestStatisticTime)
		if !alreadyInUse && c.isRecentEnoughStatistic(latestStatisticTime, bucketStart, bucketEnd) {
			statisticTimesInUse = append(statisticTimesInUse, latestStatisticTime)
		}
	}

	return statisticTimesInUse
}

// isRecentEnoughStatistic accepts a statistic inside the bar or within one statistic interval of its close, so stale
// data never looks current.
func (c ContractKCandleAlignmentDomain) isRecentEnoughStatistic(
	statisticTime time.Time, bucketStart time.Time, bucketEnd time.Time,
) bool {
	earliestRecentEnough := bucketStart
	if statisticReach := bucketEnd.Add(-contractmarketdata.ContractPositionStatisticInterval); statisticReach.Before(bucketStart) {
		earliestRecentEnough = statisticReach
	}

	return !statisticTime.Before(earliestRecentEnough)
}

// DeclaredOrderFlowReach is OrderFlowReach at the price step the script declares, or the zero reach when it declares
// none.
func (c ContractKCandleAlignmentDomain) DeclaredOrderFlowReach(
	parameters strategyscript.StrategyScriptParametersDomain,
) (contractorderflow.OrderFlowReachDomain, error) {
	priceStep, declaresOrderFlow := parameters.OrderFlowPriceStep()
	if !declaresOrderFlow {
		return contractorderflow.OrderFlowReachDomain{}, nil
	}

	return c.OrderFlowReach(priceStep)
}

// OrderFlowReach is the order flow these bars need at a price step: from the first bar's open to the last bar's close,
// refused past 31 UTC calendar days.
func (c ContractKCandleAlignmentDomain) OrderFlowReach(
	priceStep contractorderflow.OrderFlowPriceStepDomain,
) (contractorderflow.OrderFlowReachDomain, error) {
	query := c.queryReachingBack(0)

	return contractorderflow.NewOrderFlowReachDomain(
		query.Symbol(), priceStep, c.interval.Duration(), query.StartTime(), query.EndTime())
}

// queryReachingBack spans from reach before the first bar to the last bar's close.
func (c ContractKCandleAlignmentDomain) queryReachingBack(reach time.Duration) kcandle.KCandleQueryDomain {
	firstBucket := c.buckets[0]
	lastBucket := c.buckets[len(c.buckets)-1]

	return kcandle.NewKCandleStretchQueryDomain(
		firstBucket.Symbol,
		firstBucket.OpenTime.UTC().Add(-reach),
		lastBucket.OpenTime.UTC().Add(c.interval.Duration()))
}

// readLimitReachingBack is the maximum record count at one per spacing over that stretch, both ends included.
func (c ContractKCandleAlignmentDomain) readLimitReachingBack(
	reach time.Duration, spacing time.Duration,
) int {
	query := c.queryReachingBack(reach)

	return int(query.EndTime().Sub(query.StartTime())/spacing) + 1
}
