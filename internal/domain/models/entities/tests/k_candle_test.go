package entities_test

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
)

func TestKCandleToDto(t *testing.T) {
	openTime := time.Date(2026, 8, 29, 9, 0, 0, 0, time.UTC)

	testCases := []struct {
		name    string
		kCandle entities.KCandle
	}{
		{
			name: "carries the symbol, the open time and every price and volume figure",
			kCandle: entities.KCandle{
				Symbol:              "BTCUSDT",
				OpenTime:            openTime,
				Open:                decimal.RequireFromString("100.1"),
				High:                decimal.RequireFromString("120.2"),
				Low:                 decimal.RequireFromString("90.3"),
				Close:               decimal.RequireFromString("110.4"),
				Volume:              decimal.RequireFromString("11.5"),
				QuoteVolume:         decimal.NewNullDecimal(decimal.RequireFromString("1200.6")),
				TakerBuyBaseVolume:  decimal.NewNullDecimal(decimal.RequireFromString("5.7")),
				TakerBuyQuoteVolume: decimal.NewNullDecimal(decimal.RequireFromString("600.8")),
			},
		},
		{
			name: "keeps the smallest storable fraction without losing precision",
			kCandle: entities.KCandle{
				Symbol:              "ETHUSDT",
				OpenTime:            openTime,
				Open:                decimal.RequireFromString("0.000000000000000001"),
				High:                decimal.RequireFromString("0.000000000000000002"),
				Low:                 decimal.RequireFromString("0.000000000000000001"),
				Close:               decimal.RequireFromString("0.000000000000000002"),
				Volume:              decimal.RequireFromString("0.000000000000000003"),
				QuoteVolume:         decimal.NewNullDecimal(decimal.RequireFromString("0.000000000000000004")),
				TakerBuyBaseVolume:  decimal.NewNullDecimal(decimal.RequireFromString("0.000000000000000005")),
				TakerBuyQuoteVolume: decimal.NewNullDecimal(decimal.RequireFromString("0.000000000000000006")),
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			kCandleDto := testCase.kCandle.ToDto()

			assert.Equal(t, testCase.kCandle.Symbol, kCandleDto.Symbol)
			assert.Equal(t, testCase.kCandle.OpenTime, kCandleDto.OpenTime)
			assert.True(t, testCase.kCandle.Open.Equal(kCandleDto.Open))
			assert.True(t, testCase.kCandle.High.Equal(kCandleDto.High))
			assert.True(t, testCase.kCandle.Low.Equal(kCandleDto.Low))
			assert.True(t, testCase.kCandle.Close.Equal(kCandleDto.Close))
			assert.True(t, testCase.kCandle.Volume.Equal(kCandleDto.Volume))
			assert.True(t, testCase.kCandle.QuoteVolume.Decimal.Equal(kCandleDto.QuoteVolume.Decimal))
			assert.True(t, testCase.kCandle.TakerBuyBaseVolume.Decimal.Equal(kCandleDto.TakerBuyBaseVolume.Decimal))
			assert.True(t, testCase.kCandle.TakerBuyQuoteVolume.Decimal.Equal(kCandleDto.TakerBuyQuoteVolume.Decimal))
		})
	}
}

func TestKCandleToDtoHandsOutTheOpenTimeInUniversalTime(t *testing.T) {
	elsewhere := time.FixedZone("UTC+8", 8*60*60)
	openTimeElsewhere := time.Date(2026, 8, 29, 17, 0, 0, 0, elsewhere)

	kCandleDto := entities.KCandle{Symbol: "BTCUSDT", OpenTime: openTimeElsewhere}.ToDto()

	assert.Equal(t, time.UTC, kCandleDto.OpenTime.Location())
	assert.Equal(t, "2026-08-29T09:00:00Z", kCandleDto.OpenTime.Format(time.RFC3339))
	assert.True(t, openTimeElsewhere.Equal(kCandleDto.OpenTime))
}
