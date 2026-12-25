package domains_test

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
)

// buildBucketKCandle fills unread figures with values that can't be mistaken for ones under test.
func buildBucketKCandle(
	t *testing.T, openTime string, open string, high string, low string, closePrice string, volume string,
) entities.KCandle {
	t.Helper()

	return entities.KCandle{
		Symbol:              "BTCUSDT",
		OpenTime:            testsupport.MustParseTime(t, openTime),
		Open:                decimal.RequireFromString(open),
		High:                decimal.RequireFromString(high),
		Low:                 decimal.RequireFromString(low),
		Close:               decimal.RequireFromString(closePrice),
		Volume:              decimal.RequireFromString(volume),
		QuoteVolume:         decimal.NewNullDecimal(decimal.RequireFromString(volume).Mul(decimal.NewFromInt(10))),
		TakerBuyBaseVolume:  decimal.NewNullDecimal(decimal.RequireFromString(volume).Div(decimal.NewFromInt(2))),
		TakerBuyQuoteVolume: decimal.NewNullDecimal(decimal.RequireFromString(volume).Mul(decimal.NewFromInt(5))),
	}
}

func TestKCandleBucketDomainMergesTheCandlesItHolds(t *testing.T) {
	bucketStart := testsupport.MustParseTime(t, "2026-09-02T10:00:00Z")
	bucketDomain := domains.NewKCandleBucketDomain(bucketStart, []entities.KCandle{
		buildBucketKCandle(t, "2026-09-02T10:00:00Z", "100", "130", "95", "120", "3"),
		buildBucketKCandle(t, "2026-09-02T10:05:00Z", "120", "140", "90", "110", "7"),
	})

	mergedKCandle := bucketDomain.ToDto()

	assert.Equal(t, "BTCUSDT", mergedKCandle.Symbol)
	assert.Equal(t, bucketStart, mergedKCandle.OpenTime)
	assert.True(t, decimal.RequireFromString("100").Equal(mergedKCandle.Open), "open comes from the earliest candle")
	assert.True(t, decimal.RequireFromString("140").Equal(mergedKCandle.High), "high is the highest high")
	assert.True(t, decimal.RequireFromString("90").Equal(mergedKCandle.Low), "low is the lowest low")
	assert.True(t, decimal.RequireFromString("110").Equal(mergedKCandle.Close), "close comes from the latest candle")
	assert.True(t, decimal.RequireFromString("10").Equal(mergedKCandle.Volume), "volume is the sum")
	assert.True(t, decimal.RequireFromString("100").Equal(mergedKCandle.QuoteVolume.Decimal))
	assert.True(t, decimal.RequireFromString("5").Equal(mergedKCandle.TakerBuyBaseVolume.Decimal))
	assert.True(t, decimal.RequireFromString("50").Equal(mergedKCandle.TakerBuyQuoteVolume.Decimal))
}

func TestKCandleBucketDomainKeepsUnreportedFiguresUnreported(t *testing.T) {
	// A market without turnover must merge to absent turnover, not a confident zero.
	unreportingKCandle := func(openTime string, volume string) entities.KCandle {
		kCandle := buildBucketKCandle(t, openTime, "100", "130", "95", "120", volume)
		kCandle.QuoteVolume = decimal.NullDecimal{}
		kCandle.TakerBuyBaseVolume = decimal.NullDecimal{}
		kCandle.TakerBuyQuoteVolume = decimal.NullDecimal{}

		return kCandle
	}

	bucketDomain := domains.NewKCandleBucketDomain(
		testsupport.MustParseTime(t, "2026-09-02T10:00:00Z"),
		[]entities.KCandle{
			unreportingKCandle("2026-09-02T10:00:00Z", "3"),
			unreportingKCandle("2026-09-02T10:05:00Z", "7"),
		})

	mergedKCandle := bucketDomain.ToDto()

	assert.False(t, mergedKCandle.QuoteVolume.Valid)
	assert.False(t, mergedKCandle.TakerBuyBaseVolume.Valid)
	assert.False(t, mergedKCandle.TakerBuyQuoteVolume.Valid)
	assert.True(t, decimal.RequireFromString("10").Equal(mergedKCandle.Volume))
}

func TestKCandleBucketDomainDecidesOpenAndCloseByOpenTimeNotByPosition(t *testing.T) {
	bucketDomain := domains.NewKCandleBucketDomain(
		testsupport.MustParseTime(t, "2026-09-02T10:00:00Z"),
		[]entities.KCandle{
			buildBucketKCandle(t, "2026-09-02T10:05:00Z", "120", "140", "90", "110", "7"),
			buildBucketKCandle(t, "2026-09-02T10:00:00Z", "100", "130", "95", "120", "3"),
		})

	mergedKCandle := bucketDomain.ToDto()

	assert.True(t, decimal.RequireFromString("100").Equal(mergedKCandle.Open))
	assert.True(t, decimal.RequireFromString("110").Equal(mergedKCandle.Close))
}

func TestKCandleBucketDomainHoldingOneCandleKeepsItsFiguresAsTheyAre(t *testing.T) {
	bucketStart := testsupport.MustParseTime(t, "2026-09-02T10:00:00Z")
	bucketDomain := domains.NewKCandleBucketDomain(bucketStart, []entities.KCandle{
		buildBucketKCandle(t, "2026-09-02T10:35:00Z", "100", "110", "90", "105", "4"),
	})

	mergedKCandle := bucketDomain.ToDto()

	assert.Equal(t, bucketStart, mergedKCandle.OpenTime, "the bucket's start, not the candle's")
	assert.True(t, decimal.RequireFromString("100").Equal(mergedKCandle.Open))
	assert.True(t, decimal.RequireFromString("110").Equal(mergedKCandle.High))
	assert.True(t, decimal.RequireFromString("90").Equal(mergedKCandle.Low))
	assert.True(t, decimal.RequireFromString("105").Equal(mergedKCandle.Close))
	assert.True(t, decimal.RequireFromString("4").Equal(mergedKCandle.Volume))
}

func TestKCandleBucketDomainToVoIsTheSameMergeInTheShapeAScriptSees(t *testing.T) {
	bucketStart := testsupport.MustParseTime(t, "2026-09-02T10:00:00Z")
	bucketDomain := domains.NewKCandleBucketDomain(bucketStart, []entities.KCandle{
		buildBucketKCandle(t, "2026-09-02T10:00:00Z", "100", "130", "95", "120", "3"),
		buildBucketKCandle(t, "2026-09-02T10:05:00Z", "120", "140", "90", "110", "7"),
	})

	kCandleVo := bucketDomain.ToVo()

	assert.Equal(t, "BTCUSDT", kCandleVo.Symbol)
	assert.InDelta(t, 100.0, kCandleVo.Open, 0.0001, "open comes from the earliest candle")
	assert.InDelta(t, 140.0, kCandleVo.High, 0.0001, "high is the highest high")
	assert.InDelta(t, 90.0, kCandleVo.Low, 0.0001, "low is the lowest low")
	assert.InDelta(t, 110.0, kCandleVo.Close, 0.0001, "close comes from the latest candle")
	assert.InDelta(t, 10.0, kCandleVo.Volume, 0.0001, "volume is the sum")
	assert.InDelta(t, 100.0, kCandleVo.QuoteVolume, 0.0001)
	assert.InDelta(t, 5.0, kCandleVo.TakerBuyBaseVolume, 0.0001)
	assert.InDelta(t, 50.0, kCandleVo.TakerBuyQuoteVolume, 0.0001)
}

func TestKCandleBucketDomainToVoCarriesTheBucketsOpenTimeAsSeconds(t *testing.T) {
	// Scripts get the bucket's start as seconds so they can't reach the clock through a time value.
	bucketStart := testsupport.MustParseTime(t, "2026-09-02T10:00:00Z")
	bucketDomain := domains.NewKCandleBucketDomain(bucketStart, []entities.KCandle{
		buildBucketKCandle(t, "2026-09-02T10:35:00Z", "100", "110", "90", "105", "1"),
	})

	assert.Equal(t, bucketStart.Unix(), bucketDomain.ToVo().OpenTimeUnixSeconds)
}
