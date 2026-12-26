package kcandle

import (
	"fmt"
	"slices"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

type KCandleQueryDomain struct {
	symbol    string
	startTime time.Time
	endTime   time.Time
}

// NewKCandleQueryDomain deliberately does not require start and end to sit on a K candle boundary.
func NewKCandleQueryDomain(queryDto KCandleQueryDto) (KCandleQueryDomain, error) {
	tradingSymbol, symbolError := market.NewTradingSymbolDomain(queryDto.Symbol)
	if symbolError != nil {
		return KCandleQueryDomain{}, fmt.Errorf("%w: %w", ErrKCandleValidation, symbolError)
	}

	startTime := queryDto.StartTime.UTC()
	endTime := queryDto.EndTime.UTC()
	if endTime.Before(startTime) {
		return KCandleQueryDomain{}, fmt.Errorf("%w: 結束時間不得早於開始時間", ErrKCandleValidation)
	}

	return KCandleQueryDomain{
		symbol: tradingSymbol.Value(), startTime: startTime, endTime: endTime,
	}, nil
}

// NewKCandleStretchQueryDomain asks for a stretch whose symbol and order are already settled, so it cannot be refused.
func NewKCandleStretchQueryDomain(symbol string, startTime time.Time, endTime time.Time) KCandleQueryDomain {
	return KCandleQueryDomain{symbol: symbol, startTime: startTime, endTime: endTime}
}

func (kCandleQueryDomain KCandleQueryDomain) Symbol() string {
	return kCandleQueryDomain.symbol
}

func (kCandleQueryDomain KCandleQueryDomain) StartTime() time.Time {
	return kCandleQueryDomain.startTime
}

func (kCandleQueryDomain KCandleQueryDomain) EndTime() time.Time {
	return kCandleQueryDomain.endTime
}

// MinuteCapacity bounds a read of the stretch's stored minutes, both ends included.
func (kCandleQueryDomain KCandleQueryDomain) MinuteCapacity() int {
	return int(kCandleQueryDomain.endTime.Sub(kCandleQueryDomain.startTime)/market.KCandleInterval) + 1
}

// KCandleSeriesQueryDomain is a range query plus a coarseness, given either as an interval or a displayable count but never both, with the bucket count capped per query.
// Buckets are counted by walking market sessions rather than dividing a duration, which would undercount for markets that close.
type KCandleSeriesQueryDomain struct {
	rangeQuery  KCandleQueryDomain
	interval    market.AggregationIntervalDomain
	bucketCount int
}

// NewKCandleSeriesQueryDomain validates and settles the interval; the over-large refusal names both narrowing the range and coarsening the interval.
func NewKCandleSeriesQueryDomain(
	seriesQueryDto KCandleSeriesQueryDto, marketDomain market.MarketDomain, maxBucketCount int,
) (KCandleSeriesQueryDomain, error) {
	rangeQuery, rangeValidationError := NewKCandleQueryDomain(seriesQueryDto.ToQueryDto())
	if rangeValidationError != nil {
		return KCandleSeriesQueryDomain{}, rangeValidationError
	}

	interval, intervalError := intervalFor(
		seriesQueryDto, marketDomain, rangeQuery.StartTime(), rangeQuery.EndTime(), maxBucketCount)
	if intervalError != nil {
		return KCandleSeriesQueryDomain{}, intervalError
	}

	bucketCount := interval.TradingSlotCount(
		marketDomain, rangeQuery.StartTime(), rangeQuery.EndTime())
	if bucketCount > maxBucketCount {
		return KCandleSeriesQueryDomain{}, fmt.Errorf(
			"%w: 時間區間過大，請縮小區間；若指定了彙總刻度，也可以改用更長的一種（單次最多 %d 根）",
			ErrKCandleValidation, maxBucketCount)
	}

	return KCandleSeriesQueryDomain{
		rangeQuery:  rangeQuery,
		interval:    interval,
		bucketCount: bucketCount,
	}, nil
}

// intervalFor settles the interval from an explicit interval, a displayable count, or nothing, refusing the first two together.
// A chosen interval is capped by the per-query ceiling so the system never picks one its own ceiling would refuse.
func intervalFor(
	seriesQueryDto KCandleSeriesQueryDto,
	marketDomain market.MarketDomain,
	startTime time.Time,
	endTime time.Time,
	maxBucketCount int,
) (market.AggregationIntervalDomain, error) {
	if seriesQueryDto.DisplayableCandleCount != nil && seriesQueryDto.Interval != "" {
		return market.AggregationIntervalDomain{}, fmt.Errorf(
			"%w: 彙總刻度與可顯示根數只能挑一種說法", ErrKCandleValidation)
	}

	if seriesQueryDto.Interval != "" {
		interval, intervalValidationError := market.NewAggregationIntervalDomain(seriesQueryDto.Interval)
		if intervalValidationError != nil {
			return market.AggregationIntervalDomain{}, fmt.Errorf(
				"%w: %w", ErrKCandleValidation, intervalValidationError)
		}

		return interval, nil
	}

	if seriesQueryDto.DisplayableCandleCount != nil {
		displayableCandleCount := *seriesQueryDto.DisplayableCandleCount
		if displayableCandleCount <= 0 {
			return market.AggregationIntervalDomain{}, fmt.Errorf(
				"%w: 可顯示根數必須大於零", ErrKCandleValidation)
		}

		return market.NewFittingAggregationIntervalDomain(
			marketDomain, startTime, endTime,
			min(displayableCandleCount, maxBucketCount)), nil
	}

	// Kept separate from the displayable-count branch on purpose: if the ceiling changes, this branch should follow it and that one should not.
	return market.NewFittingAggregationIntervalDomain(
		marketDomain, startTime, endTime, maxBucketCount), nil
}

func (kCandleSeriesQueryDomain KCandleSeriesQueryDomain) RangeQuery() KCandleQueryDomain {
	return kCandleSeriesQueryDomain.rangeQuery
}

func (kCandleSeriesQueryDomain KCandleSeriesQueryDomain) Interval() market.AggregationIntervalDomain {
	return kCandleSeriesQueryDomain.interval
}

// SeriesOf keeps the series' symbol and interval with the query; callers only supply the candles.
func (kCandleSeriesQueryDomain KCandleSeriesQueryDomain) SeriesOf(
	kCandles []KCandle,
) KCandleSeriesDomain {
	return NewKCandleSeriesDomain(
		kCandleSeriesQueryDomain.rangeQuery.Symbol(), kCandleSeriesQueryDomain.interval, kCandles)
}

// SourceCandleLimit is the source-candle capacity of the buckets plus one spare bucket, because a read returns the earliest candles and a tight limit would drop the newest bar.
func (kCandleSeriesQueryDomain KCandleSeriesQueryDomain) SourceCandleLimit() int {
	return kCandleSeriesQueryDomain.interval.SourceCandleCount(
		kCandleSeriesQueryDomain.bucketCount + 1)
}

// KCandleBucketDomain is the single place candles in one grid bucket are merged; earliest and latest are decided by open time, so input order does not matter.
type KCandleBucketDomain struct {
	bucketStart time.Time
	kCandles    []KCandle
}

func NewKCandleBucketDomain(bucketStart time.Time, kCandles []KCandle) KCandleBucketDomain {
	return KCandleBucketDomain{bucketStart: bucketStart, kCandles: kCandles}
}

// OpenTime is the bucket's own start rather than any candle's, so readings of the same stretch line up.
func (kCandleBucketDomain KCandleBucketDomain) OpenTime() time.Time {
	return kCandleBucketDomain.bucketStart
}

// ToDto merges the bucket into one candle stamped with the bucket's start.
func (kCandleBucketDomain KCandleBucketDomain) ToDto() KCandleDto {
	mergedKCandle := KCandleDto{OpenTime: kCandleBucketDomain.bucketStart}

	earliestKCandle := KCandle{}
	latestKCandle := KCandle{}
	// Optional figures stay absent when no candle reports them, rather than becoming a confident zero.
	quoteVolume := OptionalFigureDomain{}
	takerBuyBaseVolume := OptionalFigureDomain{}
	takerBuyQuoteVolume := OptionalFigureDomain{}

	for index, kCandle := range kCandleBucketDomain.kCandles {
		if index == 0 || kCandle.OpenTime.Before(earliestKCandle.OpenTime) {
			earliestKCandle = kCandle
		}
		if index == 0 || kCandle.OpenTime.After(latestKCandle.OpenTime) {
			latestKCandle = kCandle
		}
		if index == 0 || kCandle.High.GreaterThan(mergedKCandle.High) {
			mergedKCandle.High = kCandle.High
		}
		if index == 0 || kCandle.Low.LessThan(mergedKCandle.Low) {
			mergedKCandle.Low = kCandle.Low
		}

		mergedKCandle.Volume = mergedKCandle.Volume.Add(kCandle.Volume)
		quoteVolume = quoteVolume.Plus(kCandle.QuoteVolume)
		takerBuyBaseVolume = takerBuyBaseVolume.Plus(kCandle.TakerBuyBaseVolume)
		takerBuyQuoteVolume = takerBuyQuoteVolume.Plus(kCandle.TakerBuyQuoteVolume)
	}

	mergedKCandle.Symbol = earliestKCandle.Symbol
	mergedKCandle.Open = earliestKCandle.Open
	mergedKCandle.Close = latestKCandle.Close
	mergedKCandle.QuoteVolume = quoteVolume.Value()
	mergedKCandle.TakerBuyBaseVolume = takerBuyBaseVolume.Value()
	mergedKCandle.TakerBuyQuoteVolume = takerBuyQuoteVolume.Value()

	return mergedKCandle
}

// ToVo is ToDto's merge in script shape, with the open time as Unix seconds so scripts cannot reach the clock and cannot tell aggregated candles from stored ones.
func (kCandleBucketDomain KCandleBucketDomain) ToVo() KCandleVo {
	mergedKCandle := kCandleBucketDomain.ToDto()

	return KCandleVo{
		Symbol:              mergedKCandle.Symbol,
		OpenTimeUnixSeconds: mergedKCandle.OpenTime.UTC().Unix(),
		Open:                mergedKCandle.Open.InexactFloat64(),
		High:                mergedKCandle.High.InexactFloat64(),
		Low:                 mergedKCandle.Low.InexactFloat64(),
		Close:               mergedKCandle.Close.InexactFloat64(),
		Volume:              mergedKCandle.Volume.InexactFloat64(),
		QuoteVolume:         NewOptionalFigureDomain(mergedKCandle.QuoteVolume).AsScriptFigure(),
		TakerBuyBaseVolume:  NewOptionalFigureDomain(mergedKCandle.TakerBuyBaseVolume).AsScriptFigure(),
		TakerBuyQuoteVolume: NewOptionalFigureDomain(mergedKCandle.TakerBuyQuoteVolume).AsScriptFigure(),
	}
}

// KCandleSeriesDomain groups K candles into interval buckets, earliest first; empty buckets are omitted rather than invented, since no trade is not a flat trade.
type KCandleSeriesDomain struct {
	symbol   string
	interval market.AggregationIntervalDomain
	kCandles []KCandle
}

func NewKCandleSeriesDomain(
	symbol string, interval market.AggregationIntervalDomain, kCandles []KCandle,
) KCandleSeriesDomain {
	return KCandleSeriesDomain{symbol: symbol, interval: interval, kCandles: kCandles}
}

// Buckets is the single place candles become a grid, shared by queries and indicator calculations so they never disagree on bucket starts.
func (kCandleSeriesDomain KCandleSeriesDomain) Buckets() []KCandleBucketDomain {
	kCandlesByBucketStart := make(map[time.Time][]KCandle)
	bucketStarts := make([]time.Time, 0, len(kCandleSeriesDomain.kCandles))

	for _, kCandle := range kCandleSeriesDomain.kCandles {
		bucketStart := kCandleSeriesDomain.interval.BucketStart(kCandle.OpenTime)
		if _, alreadyOpened := kCandlesByBucketStart[bucketStart]; !alreadyOpened {
			bucketStarts = append(bucketStarts, bucketStart)
		}

		kCandlesByBucketStart[bucketStart] = append(kCandlesByBucketStart[bucketStart], kCandle)
	}

	slices.SortFunc(bucketStarts, func(former time.Time, latter time.Time) int {
		return former.Compare(latter)
	})

	buckets := make([]KCandleBucketDomain, 0, len(bucketStarts))
	for _, bucketStart := range bucketStarts {
		buckets = append(
			buckets, NewKCandleBucketDomain(bucketStart, kCandlesByBucketStart[bucketStart]))
	}

	return buckets
}

// ToDto returns the merged series earliest first; no candles is a legitimate empty series.
func (kCandleSeriesDomain KCandleSeriesDomain) ToDto() KCandleSeriesDto {
	buckets := kCandleSeriesDomain.Buckets()

	aggregatedKCandles := make([]KCandleDto, 0, len(buckets))
	for _, bucket := range buckets {
		aggregatedKCandles = append(aggregatedKCandles, bucket.ToDto())
	}

	return KCandleSeriesDto{
		Symbol:   kCandleSeriesDomain.symbol,
		Interval: string(kCandleSeriesDomain.interval.Value()),
		KCandles: aggregatedKCandles,
	}
}

// sourceReachSpareBucketCount is the extra bucket a read by count reaches over, so the earliest bucket the limit may cut in half is never among those handed over.
const sourceReachSpareBucketCount = 1

// IndicatorSourceReachDomain is how far back an indicator calculation reads: stretch by stretch, each ending on a bucket edge, until the latest candleCount buckets holding candles are found or history runs out.
// It finds exactly the buckets a count-limited read of the latest minutes would keep, since a bucket holds at most its minute capacity and only the earliest one read could be cut short.
type IndicatorSourceReachDomain struct {
	symbol      string
	interval    market.AggregationIntervalDomain
	candleCount int
	cutoff      time.Time
	// stretchStart and stretchEnd bound the stretch to read next, end excluded, both on bucket edges.
	stretchStart            time.Time
	stretchEnd              time.Time
	foundBucketCount        int
	stretchFoundBucketCount int
}

// NewIndicatorSourceReachDomain starts with the stretch of candleCount buckets just before the cutoff, which is all a market trading every minute needs.
func NewIndicatorSourceReachDomain(
	symbol string, interval market.AggregationIntervalDomain, candleCount int, cutoff time.Time,
) IndicatorSourceReachDomain {
	return IndicatorSourceReachDomain{
		symbol:       symbol,
		interval:     interval,
		candleCount:  candleCount,
		cutoff:       cutoff,
		stretchStart: cutoff.Add(-time.Duration(candleCount) * interval.Duration()),
		stretchEnd:   cutoff,
	}
}

// ReadsSummaries is false for intervals with no stored summaries; those keep reading the latest minutes by count.
func (reachDomain IndicatorSourceReachDomain) ReadsSummaries() bool {
	_, hasSummaries := reachDomain.interval.SummaryInterval()

	return hasSummaries
}

func (reachDomain IndicatorSourceReachDomain) Symbol() string {
	return reachDomain.symbol
}

// Cutoff is the start of the bucket holding the end time; nothing opened at or after it is read.
func (reachDomain IndicatorSourceReachDomain) Cutoff() time.Time {
	return reachDomain.cutoff
}

// SourceCandleLimit is the minute count read when summaries are not used: the requested buckets plus one spare.
func (reachDomain IndicatorSourceReachDomain) SourceCandleLimit() int {
	return reachDomain.interval.SourceCandleCount(reachDomain.candleCount + sourceReachSpareBucketCount)
}

// SeriesQuery is the current stretch in the shape the summarized series reader takes.
func (reachDomain IndicatorSourceReachDomain) SeriesQuery() KCandleSeriesQueryDomain {
	return KCandleSeriesQueryDomain{
		rangeQuery: KCandleQueryDomain{
			symbol:    reachDomain.symbol,
			startTime: reachDomain.stretchStart,
			endTime:   reachDomain.stretchEnd.Add(-time.Microsecond),
		},
		interval:    reachDomain.interval,
		bucketCount: int(reachDomain.stretchEnd.Sub(reachDomain.stretchStart) / reachDomain.interval.Duration()),
	}
}

// CountingKCandles adds the buckets the current stretch's spot candles fill.
func (reachDomain IndicatorSourceReachDomain) CountingKCandles(kCandles []KCandle) IndicatorSourceReachDomain {
	openTimes := make([]time.Time, 0, len(kCandles))
	for _, kCandle := range kCandles {
		openTimes = append(openTimes, kCandle.OpenTime)
	}

	return reachDomain.CountingOpenTimes(openTimes)
}

// CountingOpenTimes adds the buckets the current stretch's candles fill, given when each of them opened.
func (reachDomain IndicatorSourceReachDomain) CountingOpenTimes(openTimes []time.Time) IndicatorSourceReachDomain {
	bucketStarts := make(map[time.Time]bool, len(openTimes))
	for _, openTime := range openTimes {
		bucketStarts[reachDomain.interval.BucketStart(openTime)] = true
	}

	reachDomain.foundBucketCount += len(bucketStarts)
	reachDomain.stretchFoundBucketCount = len(bucketStarts)

	return reachDomain
}

func (reachDomain IndicatorSourceReachDomain) IsCovered() bool {
	return reachDomain.foundBucketCount >= reachDomain.candleCount
}

// EarlierCutoff is where to look for the latest candle older than everything read so far.
func (reachDomain IndicatorSourceReachDomain) EarlierCutoff() time.Time {
	return reachDomain.stretchStart
}

// ReachingBackTo jumps over the empty stretch to the bucket holding the earlier candle, sized by how densely the last stretch held buckets so closed markets and halts need few stretches.
// The length only affects how much is read; extra buckets are dropped by the selection, and each step finds at least the earlier candle's bucket, so the reach always ends.
func (reachDomain IndicatorSourceReachDomain) ReachingBackTo(earlierOpenTime time.Time) IndicatorSourceReachDomain {
	remainingBucketCount := reachDomain.candleCount - reachDomain.foundBucketCount
	stretchBucketCount := int(reachDomain.stretchEnd.Sub(reachDomain.stretchStart) / reachDomain.interval.Duration())
	nextStretchBucketCount := remainingBucketCount
	if reachDomain.stretchFoundBucketCount > 0 {
		nextStretchBucketCount = max(remainingBucketCount,
			(remainingBucketCount*stretchBucketCount+reachDomain.stretchFoundBucketCount-1)/
				reachDomain.stretchFoundBucketCount)
	}

	reachDomain.stretchEnd = reachDomain.interval.BucketStart(earlierOpenTime).Add(reachDomain.interval.Duration())
	reachDomain.stretchStart = reachDomain.stretchEnd.Add(
		-time.Duration(nextStretchBucketCount) * reachDomain.interval.Duration())

	return reachDomain
}

// maximumSplitSuspension outlasts any halt a split needs; across a longer gap an ordinary market could have moved that far.
const maximumSplitSuspension = 15 * 24 * time.Hour

// PriceAdjustmentDomain restates prices from before a stock split on the scale of the newest one, so a split is never read as a crash.
// Nothing records the splits: where a market limits how far a price moves in a day, an overnight jump beyond it can only be one. Dividends are left in.
type PriceAdjustmentDomain struct {
	market market.MarketDomain
}

func NewPriceAdjustmentDomain(market market.MarketDomain) PriceAdjustmentDomain {
	return PriceAdjustmentDomain{market: market}
}

// Adjusted takes candles oldest first and never changes what it was given; without a split it hands the same candles back.
func (priceAdjustmentDomain PriceAdjustmentDomain) Adjusted(kCandles []KCandle) []KCandle {
	dailyPriceLimitRate := priceAdjustmentDomain.market.DailyPriceLimitRate()
	if !dailyPriceLimitRate.IsPositive() {
		return kCandles
	}

	adjustedKCandles := kCandles
	// The scale is kept as a fraction so a 1-for-3 split divides once instead of multiplying by a rounded third.
	whole := decimal.NewFromInt(1)
	numerator, denominator := whole, whole
	for candleIndex := len(kCandles) - 2; candleIndex >= 0; candleIndex-- {
		earlier, later := kCandles[candleIndex], kCandles[candleIndex+1]
		suspension := priceAdjustmentDomain.market.CalendarDateOf(later.OpenTime).
			Sub(priceAdjustmentDomain.market.CalendarDateOf(earlier.OpenTime))
		lowerPrice, higherPrice := decimal.Min(earlier.Close, later.Open), decimal.Max(earlier.Close, later.Open)
		if suspension > 0 && suspension <= maximumSplitSuspension && lowerPrice.IsPositive() {
			// The jump may differ from the whole ratio by no more than one day's ordinary move; an ordinary day is a ratio of one, which changes nothing.
			splitRatio := higherPrice.Div(lowerPrice).Round(0)
			splitPrice := lowerPrice.Mul(splitRatio)
			isSplit := higherPrice.GreaterThanOrEqual(splitPrice.Mul(whole.Sub(dailyPriceLimitRate))) &&
				higherPrice.LessThanOrEqual(splitPrice.Mul(whole.Add(dailyPriceLimitRate)))
			switch {
			case isSplit && later.Open.LessThan(earlier.Close):
				denominator = denominator.Mul(splitRatio)
			case isSplit:
				numerator = numerator.Mul(splitRatio)
			}
		}
		if numerator.Equal(denominator) {
			continue
		}

		if &adjustedKCandles[0] == &kCandles[0] {
			adjustedKCandles = append([]KCandle(nil), kCandles...)
		}
		adjusted := &adjustedKCandles[candleIndex]
		adjusted.Open = earlier.Open.Mul(numerator).Div(denominator)
		adjusted.High = earlier.High.Mul(numerator).Div(denominator)
		adjusted.Low = earlier.Low.Mul(numerator).Div(denominator)
		adjusted.Close = earlier.Close.Mul(numerator).Div(denominator)
		// Units move the other way, while quote volumes are money and stay.
		adjusted.Volume = earlier.Volume.Mul(denominator).Div(numerator)
		adjusted.TakerBuyBaseVolume.Decimal = earlier.TakerBuyBaseVolume.Decimal.Mul(denominator).Div(numerator)
	}

	return adjustedKCandles
}
