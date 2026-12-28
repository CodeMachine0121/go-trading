package contractkcandle

import (
	"slices"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// ContractKCandleSeriesDomain merges contract K candles one per interval bucket; an index or premium-index line missing from any candle is absent for the whole bucket rather than silently merged over a gap.
type ContractKCandleSeriesDomain struct {
	symbol   string
	interval market.AggregationIntervalDomain
	kCandles []ContractKCandle
}

func NewContractKCandleSeriesDomain(
	symbol string, interval market.AggregationIntervalDomain, kCandles []ContractKCandle,
) ContractKCandleSeriesDomain {
	return ContractKCandleSeriesDomain{symbol: symbol, interval: interval, kCandles: kCandles}
}

// ToDto returns buckets earliest first; empty buckets are not filled.
func (seriesDomain ContractKCandleSeriesDomain) ToDto() ContractKCandleSeriesDto {
	kCandlesByBucketStart := make(map[time.Time][]ContractKCandle)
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

	mergedKCandles := make([]ContractKCandleDto, 0, len(bucketStarts))
	for _, bucketStart := range bucketStarts {
		mergedKCandles = append(mergedKCandles,
			NewContractKCandleBucketDomain(bucketStart, kCandlesByBucketStart[bucketStart]).ToDto())
	}

	return ContractKCandleSeriesDto{
		Symbol:   seriesDomain.symbol,
		Interval: string(seriesDomain.interval.Value()),
		KCandles: mergedKCandles,
	}
}

// ContractKCandleBucketDomain merges the candles of one bucket, at least one of them, whatever order they come in.
type ContractKCandleBucketDomain struct {
	bucketStart time.Time
	kCandles    []ContractKCandle
}

func NewContractKCandleBucketDomain(bucketStart time.Time, kCandles []ContractKCandle) ContractKCandleBucketDomain {
	return ContractKCandleBucketDomain{bucketStart: bucketStart, kCandles: kCandles}
}

// ToDto merges the bucket into one candle stamped with the bucket's start.
func (bucketDomain ContractKCandleBucketDomain) ToDto() ContractKCandleDto {
	kCandles := slices.Clone(bucketDomain.kCandles)
	slices.SortFunc(kCandles, func(former ContractKCandle, latter ContractKCandle) int {
		return former.OpenTime.Compare(latter.OpenTime)
	})
	earliest, latest := kCandles[0], kCandles[len(kCandles)-1]

	merged := ContractKCandleDto{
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
