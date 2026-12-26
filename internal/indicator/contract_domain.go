package indicator

import (
	"slices"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// ContractKCandleAlignmentDomain lines funding settlements and position statistics up with finished contract bars for a script.
// Every figure on a bar comes from strictly before its close (a record stamped at the close belongs to the next bar), and missing figures are zero, as ContractKCandleVo documents.
type ContractKCandleAlignmentDomain struct {
	interval market.AggregationIntervalDomain
	// buckets are oldest first and never empty.
	buckets []contractkcandle.KCandleContractDto
}

// NewContractKCandleAlignmentDomain takes buckets oldest first; only buckets with a contract K candle become bars, whatever settlements or statistics the stretch holds.
func NewContractKCandleAlignmentDomain(
	interval market.AggregationIntervalDomain, buckets []contractkcandle.KCandleContractDto,
) ContractKCandleAlignmentDomain {
	return ContractKCandleAlignmentDomain{interval: interval, buckets: buckets}
}

// Buckets are the finished bars, oldest first and never empty.
func (alignmentDomain ContractKCandleAlignmentDomain) Buckets() []contractkcandle.KCandleContractDto {
	return alignmentDomain.buckets
}

func (alignmentDomain ContractKCandleAlignmentDomain) OpenTimes() []time.Time {
	openTimes := make([]time.Time, 0, len(alignmentDomain.buckets))
	for _, bucket := range alignmentDomain.buckets {
		openTimes = append(openTimes, bucket.OpenTime.UTC())
	}

	return openTimes
}

// SettlementLeadInCutoff is the first bar's open; the latest settlement before it (the rate in force at the start) must be queried separately since it may be arbitrarily far back.
func (alignmentDomain ContractKCandleAlignmentDomain) SettlementLeadInCutoff() time.Time {
	return alignmentDomain.buckets[0].OpenTime.UTC()
}

// SettlementQuery spans from the first bar's open to the last bar's close.
func (alignmentDomain ContractKCandleAlignmentDomain) SettlementQuery() kcandle.KCandleQueryDomain {
	return alignmentDomain.queryReachingBack(0)
}

// SettlementReadLimit assumes no contract settles more often than hourly.
func (alignmentDomain ContractKCandleAlignmentDomain) SettlementReadLimit() int {
	return alignmentDomain.readLimitReachingBack(0, time.Hour)
}

// StatisticQuery reaches one statistic interval before the first bar, the furthest a finer bar may look back.
func (alignmentDomain ContractKCandleAlignmentDomain) StatisticQuery() kcandle.KCandleQueryDomain {
	return alignmentDomain.queryReachingBack(contractmarketdata.ContractPositionStatisticInterval)
}

func (alignmentDomain ContractKCandleAlignmentDomain) StatisticReadLimit() int {
	return alignmentDomain.readLimitReachingBack(contractmarketdata.ContractPositionStatisticInterval, contractmarketdata.ContractPositionStatisticInterval)
}

// Aligning gives each bar the rate of the latest settlement before its close, whether one fell inside the bar, and the latest position statistic before its close if inside the bar or within one statistic interval of the close (else zeros, so stale data never looks current).
// Inputs may arrive in any order; the settlements should include the lead-in one from SettlementLeadInCutoff.
func (alignmentDomain ContractKCandleAlignmentDomain) Aligning(
	settlements []contractmarketdata.ContractFundingRateSettlement,
	statistics []contractmarketdata.ContractPositionStatistic,
) []contractkcandle.ContractKCandleVo {
	earliestFirstSettlements := slices.Clone(settlements)
	slices.SortFunc(earliestFirstSettlements, func(former, latter contractmarketdata.ContractFundingRateSettlement) int {
		return former.SettlementTime.Compare(latter.SettlementTime)
	})
	earliestFirstStatistics := slices.Clone(statistics)
	slices.SortFunc(earliestFirstStatistics, func(former, latter contractmarketdata.ContractPositionStatistic) int {
		return former.StatisticTime.Compare(latter.StatisticTime)
	})

	contractKCandleVos := make([]contractkcandle.ContractKCandleVo, 0, len(alignmentDomain.buckets))
	settlementsBeforeClose := 0
	statisticsBeforeClose := 0
	for _, bucket := range alignmentDomain.buckets {
		bucketStart := bucket.OpenTime.UTC()
		bucketEnd := bucketStart.Add(alignmentDomain.interval.Duration())

		for settlementsBeforeClose < len(earliestFirstSettlements) &&
			earliestFirstSettlements[settlementsBeforeClose].SettlementTime.Before(bucketEnd) {
			settlementsBeforeClose++
		}
		for statisticsBeforeClose < len(earliestFirstStatistics) &&
			earliestFirstStatistics[statisticsBeforeClose].StatisticTime.Before(bucketEnd) {
			statisticsBeforeClose++
		}

		contractKCandleVo := contractkcandle.ContractKCandleVo{
			KCandleVo: kcandle.KCandleVo{
				Symbol:              bucket.Symbol,
				OpenTimeUnixSeconds: bucketStart.Unix(),
				Open:                bucket.Open.InexactFloat64(),
				High:                bucket.High.InexactFloat64(),
				Low:                 bucket.Low.InexactFloat64(),
				Close:               bucket.Close.InexactFloat64(),
				Volume:              bucket.Volume.InexactFloat64(),
				QuoteVolume:         bucket.QuoteVolume.InexactFloat64(),
				TakerBuyBaseVolume:  bucket.TakerBuyBaseVolume.InexactFloat64(),
				TakerBuyQuoteVolume: bucket.TakerBuyQuoteVolume.InexactFloat64(),
			},
			TradeCount: bucket.TradeCount,
			Mark: contractkcandle.PriceLineVo{
				Open:  bucket.MarkOpen.InexactFloat64(),
				High:  bucket.MarkHigh.InexactFloat64(),
				Low:   bucket.MarkLow.InexactFloat64(),
				Close: bucket.MarkClose.InexactFloat64(),
			},
			Index: contractkcandle.PriceLineVo{
				Open:  kcandle.NewOptionalFigureDomain(bucket.IndexOpen).AsScriptFigure(),
				High:  kcandle.NewOptionalFigureDomain(bucket.IndexHigh).AsScriptFigure(),
				Low:   kcandle.NewOptionalFigureDomain(bucket.IndexLow).AsScriptFigure(),
				Close: kcandle.NewOptionalFigureDomain(bucket.IndexClose).AsScriptFigure(),
			},
			PremiumIndex: contractkcandle.PriceLineVo{
				Open:  kcandle.NewOptionalFigureDomain(bucket.PremiumIndexOpen).AsScriptFigure(),
				High:  kcandle.NewOptionalFigureDomain(bucket.PremiumIndexHigh).AsScriptFigure(),
				Low:   kcandle.NewOptionalFigureDomain(bucket.PremiumIndexLow).AsScriptFigure(),
				Close: kcandle.NewOptionalFigureDomain(bucket.PremiumIndexClose).AsScriptFigure(),
			},
		}

		if settlementsBeforeClose > 0 {
			latestSettlement := earliestFirstSettlements[settlementsBeforeClose-1]
			contractKCandleVo.FundingRate = latestSettlement.FundingRate.InexactFloat64()
			contractKCandleVo.FundingSettledInBar = !latestSettlement.SettlementTime.Before(bucketStart)
		}

		if statisticsBeforeClose > 0 {
			latestStatistic := earliestFirstStatistics[statisticsBeforeClose-1]
			if alignmentDomain.isRecentEnoughStatistic(latestStatistic.StatisticTime, bucketStart, bucketEnd) {
				contractKCandleVo.OpenInterest = latestStatistic.OpenInterest.InexactFloat64()
				contractKCandleVo.OpenInterestValue = latestStatistic.OpenInterestValue.InexactFloat64()
				contractKCandleVo.AccountLongShare = latestStatistic.AccountLongShare.InexactFloat64()
				contractKCandleVo.AccountShortShare = latestStatistic.AccountShortShare.InexactFloat64()
				contractKCandleVo.AccountLongShortRatio = latestStatistic.AccountLongShortRatio.InexactFloat64()
				contractKCandleVo.TopTraderPositionLongShare = latestStatistic.TopTraderPositionLongShare.InexactFloat64()
				contractKCandleVo.TopTraderPositionShortShare = latestStatistic.TopTraderPositionShortShare.InexactFloat64()
				contractKCandleVo.TopTraderPositionLongShortRatio = latestStatistic.TopTraderPositionLongShortRatio.InexactFloat64()
			}
		}

		contractKCandleVos = append(contractKCandleVos, contractKCandleVo)
	}

	return contractKCandleVos
}

// StatisticTimesInUse picks, earliest first, the one statistic time each bar would take from these, so only those statistics need reading; Aligning over just them gives the same bars.
func (alignmentDomain ContractKCandleAlignmentDomain) StatisticTimesInUse(statisticTimes []time.Time) []time.Time {
	earliestFirstStatisticTimes := slices.Clone(statisticTimes)
	slices.SortFunc(earliestFirstStatisticTimes, func(former, latter time.Time) int {
		return former.Compare(latter)
	})

	statisticTimesInUse := make([]time.Time, 0, len(alignmentDomain.buckets))
	statisticsBeforeClose := 0
	for _, bucket := range alignmentDomain.buckets {
		bucketStart := bucket.OpenTime.UTC()
		bucketEnd := bucketStart.Add(alignmentDomain.interval.Duration())

		for statisticsBeforeClose < len(earliestFirstStatisticTimes) &&
			earliestFirstStatisticTimes[statisticsBeforeClose].Before(bucketEnd) {
			statisticsBeforeClose++
		}
		if statisticsBeforeClose == 0 {
			continue
		}

		latestStatisticTime := earliestFirstStatisticTimes[statisticsBeforeClose-1]
		// Bars finer than the statistic interval can share one statistic.
		alreadyInUse := len(statisticTimesInUse) > 0 &&
			statisticTimesInUse[len(statisticTimesInUse)-1].Equal(latestStatisticTime)
		if !alreadyInUse && alignmentDomain.isRecentEnoughStatistic(latestStatisticTime, bucketStart, bucketEnd) {
			statisticTimesInUse = append(statisticTimesInUse, latestStatisticTime)
		}
	}

	return statisticTimesInUse
}

// isRecentEnoughStatistic accepts a statistic inside the bar or within one statistic interval of its close, so stale data never looks current.
func (alignmentDomain ContractKCandleAlignmentDomain) isRecentEnoughStatistic(
	statisticTime time.Time, bucketStart time.Time, bucketEnd time.Time,
) bool {
	earliestRecentEnough := bucketStart
	if statisticReach := bucketEnd.Add(-contractmarketdata.ContractPositionStatisticInterval); statisticReach.Before(bucketStart) {
		earliestRecentEnough = statisticReach
	}

	return !statisticTime.Before(earliestRecentEnough)
}

// DeclaredOrderFlowReach is OrderFlowReach at the price step the script declares, or the zero reach when it declares none.
func (alignmentDomain ContractKCandleAlignmentDomain) DeclaredOrderFlowReach(
	parameters strategyscript.StrategyScriptParametersDomain,
) (contractorderflow.OrderFlowReachDomain, error) {
	priceStep, declaresOrderFlow := parameters.OrderFlowPriceStep()
	if !declaresOrderFlow {
		return contractorderflow.OrderFlowReachDomain{}, nil
	}

	return alignmentDomain.OrderFlowReach(priceStep)
}

// OrderFlowReach is the order flow these bars need at a price step: from the first bar's open to the last bar's close, refused past 31 UTC calendar days.
func (alignmentDomain ContractKCandleAlignmentDomain) OrderFlowReach(
	priceStep contractorderflow.OrderFlowPriceStepDomain,
) (contractorderflow.OrderFlowReachDomain, error) {
	query := alignmentDomain.queryReachingBack(0)

	return contractorderflow.NewOrderFlowReachDomain(
		query.Symbol(), priceStep, alignmentDomain.interval.Duration(), query.StartTime(), query.EndTime())
}

// queryReachingBack spans from reach before the first bar to the last bar's close.
func (alignmentDomain ContractKCandleAlignmentDomain) queryReachingBack(reach time.Duration) kcandle.KCandleQueryDomain {
	firstBucket := alignmentDomain.buckets[0]
	lastBucket := alignmentDomain.buckets[len(alignmentDomain.buckets)-1]

	return kcandle.NewKCandleStretchQueryDomain(
		firstBucket.Symbol,
		firstBucket.OpenTime.UTC().Add(-reach),
		lastBucket.OpenTime.UTC().Add(alignmentDomain.interval.Duration()))
}

// readLimitReachingBack is the maximum record count at one per spacing over that stretch, both ends included.
func (alignmentDomain ContractKCandleAlignmentDomain) readLimitReachingBack(
	reach time.Duration, spacing time.Duration,
) int {
	query := alignmentDomain.queryReachingBack(reach)

	return int(query.EndTime().Sub(query.StartTime())/spacing) + 1
}
