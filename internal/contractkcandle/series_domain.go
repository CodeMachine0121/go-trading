package contractkcandle

import (
	"slices"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// KCandleContractSeriesDomain merges contract K candles one per interval bucket; an index or premium-index line missing from any candle is absent for the whole bucket rather than silently merged over a gap.
type KCandleContractSeriesDomain struct {
	symbol   string
	interval market.AggregationIntervalDomain
	kCandles []KCandleContract
}

func NewKCandleContractSeriesDomain(
	symbol string, interval market.AggregationIntervalDomain, kCandles []KCandleContract,
) KCandleContractSeriesDomain {
	return KCandleContractSeriesDomain{symbol: symbol, interval: interval, kCandles: kCandles}
}

// ToDto returns buckets earliest first; empty buckets are not filled.
func (seriesDomain KCandleContractSeriesDomain) ToDto() KCandleContractSeriesDto {
	kCandlesByBucketStart := make(map[time.Time][]KCandleContract)
	bucketStarts := make([]time.Time, 0, len(seriesDomain.kCandles))
	for _, kCandle := range seriesDomain.kCandles {
		bucketStart := seriesDomain.interval.BucketStart(kCandle.OpenTime)
		if _, alreadyOpened := kCandlesByBucketStart[bucketStart]; !alreadyOpened {
			bucketStarts = append(bucketStarts, bucketStart)
		}
		kCandlesByBucketStart[bucketStart] = append(kCandlesByBucketStart[bucketStart], kCandle)
	}
	slices.SortFunc(bucketStarts, func(former time.Time, latter time.Time) int {
		return former.Compare(latter)
	})

	mergedKCandles := make([]KCandleContractDto, 0, len(bucketStarts))
	for _, bucketStart := range bucketStarts {
		mergedKCandles = append(mergedKCandles,
			NewKCandleContractBucketDomain(bucketStart, kCandlesByBucketStart[bucketStart]).ToDto())
	}

	return KCandleContractSeriesDto{
		Symbol:   seriesDomain.symbol,
		Interval: string(seriesDomain.interval.Value()),
		KCandles: mergedKCandles,
	}
}

// KCandleContractBucketDomain merges the candles of one bucket, at least one of them, whatever order they come in.
type KCandleContractBucketDomain struct {
	bucketStart time.Time
	kCandles    []KCandleContract
}

func NewKCandleContractBucketDomain(bucketStart time.Time, kCandles []KCandleContract) KCandleContractBucketDomain {
	return KCandleContractBucketDomain{bucketStart: bucketStart, kCandles: kCandles}
}

// ToDto merges the bucket into one candle stamped with the bucket's start.
func (bucketDomain KCandleContractBucketDomain) ToDto() KCandleContractDto {
	kCandles := slices.Clone(bucketDomain.kCandles)
	slices.SortFunc(kCandles, func(former KCandleContract, latter KCandleContract) int {
		return former.OpenTime.Compare(latter.OpenTime)
	})
	earliest, latest := kCandles[0], kCandles[len(kCandles)-1]

	merged := KCandleContractDto{
		Symbol:   earliest.Symbol,
		OpenTime: bucketDomain.bucketStart.UTC(),
		Open:     earliest.Open, High: earliest.High, Low: earliest.Low, Close: latest.Close,
		MarkOpen: earliest.MarkOpen, MarkHigh: earliest.MarkHigh, MarkLow: earliest.MarkLow,
		MarkClose: latest.MarkClose,
	}
	indexLine := newMergedPriceLine()
	premiumIndexLine := newMergedPriceLine()

	for _, kCandle := range kCandles {
		merged.High = decimal.Max(merged.High, kCandle.High)
		merged.Low = decimal.Min(merged.Low, kCandle.Low)
		merged.Volume = merged.Volume.Add(kCandle.Volume)
		merged.QuoteVolume = merged.QuoteVolume.Add(kCandle.QuoteVolume)
		merged.TakerBuyBaseVolume = merged.TakerBuyBaseVolume.Add(kCandle.TakerBuyBaseVolume)
		merged.TakerBuyQuoteVolume = merged.TakerBuyQuoteVolume.Add(kCandle.TakerBuyQuoteVolume)
		merged.TradeCount += kCandle.TradeCount
		merged.MarkHigh = decimal.Max(merged.MarkHigh, kCandle.MarkHigh)
		merged.MarkLow = decimal.Min(merged.MarkLow, kCandle.MarkLow)
		indexLine = indexLine.including(kCandle.IndexOpen, kCandle.IndexHigh, kCandle.IndexLow, kCandle.IndexClose)
		premiumIndexLine = premiumIndexLine.including(
			kCandle.PremiumIndexOpen, kCandle.PremiumIndexHigh, kCandle.PremiumIndexLow, kCandle.PremiumIndexClose)
	}

	merged.IndexOpen, merged.IndexHigh, merged.IndexLow, merged.IndexClose = indexLine.figures()
	merged.PremiumIndexOpen, merged.PremiumIndexHigh, merged.PremiumIndexLow, merged.PremiumIndexClose =
		premiumIndexLine.figures()

	return merged
}

// mergedPriceLine merges one optional price line in open-time order and stays whole only while every candle had it.
type mergedPriceLine struct {
	isStarted bool
	isBroken  bool
	open      decimal.Decimal
	high      decimal.Decimal
	low       decimal.Decimal
	close     decimal.Decimal
}

func newMergedPriceLine() mergedPriceLine {
	return mergedPriceLine{}
}

// including folds in the next candle; a candle without the line breaks it for the whole bucket.
func (line mergedPriceLine) including(open, high, low, close decimal.NullDecimal) mergedPriceLine {
	if line.isBroken || !open.Valid || !high.Valid || !low.Valid || !close.Valid {
		line.isBroken = true

		return line
	}

	if !line.isStarted {
		return mergedPriceLine{isStarted: true, open: open.Decimal, high: high.Decimal,
			low: low.Decimal, close: close.Decimal}
	}

	line.high = decimal.Max(line.high, high.Decimal)
	line.low = decimal.Min(line.low, low.Decimal)
	line.close = close.Decimal

	return line
}

// figures returns four absent figures when the line is broken or empty.
func (line mergedPriceLine) figures() (decimal.NullDecimal, decimal.NullDecimal, decimal.NullDecimal, decimal.NullDecimal) {
	if line.isBroken || !line.isStarted {
		return decimal.NullDecimal{}, decimal.NullDecimal{}, decimal.NullDecimal{}, decimal.NullDecimal{}
	}

	return decimal.NewNullDecimal(line.open), decimal.NewNullDecimal(line.high),
		decimal.NewNullDecimal(line.low), decimal.NewNullDecimal(line.close)
}
