package kcandle

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
)

func validWriteDto() KCandleWriteDto {
	return KCandleWriteDto{
		Symbol:              "BTCUSDT",
		OpenTime:            time.Date(2026, 8, 29, 9, 0, 0, 0, time.UTC),
		Open:                decimal.RequireFromString("100"),
		High:                decimal.RequireFromString("120"),
		Low:                 decimal.RequireFromString("90"),
		Close:               decimal.RequireFromString("110"),
		Volume:              decimal.RequireFromString("11"),
		QuoteVolume:         decimal.NewNullDecimal(decimal.RequireFromString("1200")),
		TakerBuyBaseVolume:  decimal.NewNullDecimal(decimal.RequireFromString("5")),
		TakerBuyQuoteVolume: decimal.NewNullDecimal(decimal.RequireFromString("600")),
	}
}

func TestKCandleDomain_AcceptsACandleFromAMarketThatReportsFewerFigures(t *testing.T) {
	// Missing turnover is not a broken candle; it stays absent through storage instead of becoming zero.
	writeDto := validWriteDto()
	writeDto.QuoteVolume = decimal.NullDecimal{}
	writeDto.TakerBuyBaseVolume = decimal.NullDecimal{}
	writeDto.TakerBuyQuoteVolume = decimal.NullDecimal{}

	kCandleDomain, err := NewKCandleDomain(
		writeDto, time.Date(2026, 8, 29, 9, 0, 0, 0, time.UTC))

	assert.NoError(t, err)

	storedKCandle := kCandleDomain.ToEntity()
	assert.False(t, storedKCandle.QuoteVolume.Valid)
	assert.False(t, storedKCandle.TakerBuyBaseVolume.Valid)
	assert.False(t, storedKCandle.TakerBuyQuoteVolume.Valid)
	assert.True(t, decimal.RequireFromString("11").Equal(storedKCandle.Volume))
}

func TestKCandleDomain_AcceptsAnyWholeMinute(t *testing.T) {
	// Candles now align to one minute, which still accepts times on the old five-minute mark.
	currentTime := time.Date(2026, 8, 29, 9, 0, 0, 0, time.UTC)

	testCases := []struct {
		name     string
		openTime time.Time
	}{
		{name: "a whole minute", openTime: time.Date(2026, 8, 29, 8, 7, 0, 0, time.UTC)},
		{name: "an exact hour is also a whole minute", openTime: time.Date(2026, 8, 29, 8, 0, 0, 0, time.UTC)},
		{name: "a time on the old five minute mark", openTime: time.Date(2026, 8, 29, 8, 5, 0, 0, time.UTC)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := validWriteDto()
			writeDto.OpenTime = testCase.openTime

			kCandleDomain, err := NewKCandleDomain(writeDto, currentTime)

			assert.NoError(t, err)
			assert.Equal(t, testCase.openTime, kCandleDomain.ToEntity().OpenTime)
		})
	}
}

func TestKCandleDomain_RejectsBrokenRules(t *testing.T) {
	currentTime := time.Date(2026, 8, 29, 9, 0, 0, 0, time.UTC)

	testCases := []struct {
		name           string
		mutate         func(writeDto *KCandleWriteDto)
		expectedReason string
	}{
		{
			name:           "no trading symbol",
			mutate:         func(writeDto *KCandleWriteDto) { writeDto.Symbol = "" },
			expectedReason: "必須指定交易標的",
		},
		{
			name: "open time carrying seconds",
			mutate: func(writeDto *KCandleWriteDto) {
				writeDto.OpenTime = time.Date(2026, 8, 29, 8, 7, 59, 0, time.UTC)
			},
			expectedReason: "起始時間必須落在1分鐘刻度上",
		},
		{
			name: "open time carrying less than a second",
			mutate: func(writeDto *KCandleWriteDto) {
				writeDto.OpenTime = time.Date(2026, 8, 29, 8, 7, 0, 1, time.UTC)
			},
			expectedReason: "起始時間必須落在1分鐘刻度上",
		},
		{
			name: "open time pointing into the future",
			mutate: func(writeDto *KCandleWriteDto) {
				writeDto.OpenTime = time.Date(2026, 8, 29, 9, 5, 0, 0, time.UTC)
			},
			expectedReason: "起始時間不得指向未來",
		},
		{
			name: "highest price below the lowest price",
			mutate: func(writeDto *KCandleWriteDto) {
				writeDto.High = decimal.RequireFromString("90")
				writeDto.Low = decimal.RequireFromString("100")
			},
			expectedReason: "最高價不得低於最低價",
		},
		{
			name:           "negative volume",
			mutate:         func(writeDto *KCandleWriteDto) { writeDto.Volume = decimal.RequireFromString("-5") },
			expectedReason: "價格與成交數字不得為負數",
		},
		{
			name:           "negative open price",
			mutate:         func(writeDto *KCandleWriteDto) { writeDto.Open = decimal.RequireFromString("-1") },
			expectedReason: "價格與成交數字不得為負數",
		},
		{
			name: "negative taker buy quote volume",
			mutate: func(writeDto *KCandleWriteDto) {
				writeDto.TakerBuyQuoteVolume = decimal.NewNullDecimal(decimal.RequireFromString("-1"))
			},
			expectedReason: "價格與成交數字不得為負數",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := validWriteDto()
			testCase.mutate(&writeDto)

			_, err := NewKCandleDomain(writeDto, currentTime)

			assert.ErrorIs(t, err, ErrKCandleValidation)
			assert.Contains(t, err.Error(), testCase.expectedReason)
		})
	}
}

func TestKCandleDomain_AcceptsValidCandles(t *testing.T) {
	currentTime := time.Date(2026, 8, 29, 9, 0, 0, 0, time.UTC)

	testCases := []struct {
		name     string
		openTime time.Time
	}{
		{
			name:     "open time already in the past",
			openTime: time.Date(2026, 8, 29, 8, 55, 0, 0, time.UTC),
		},
		{
			name:     "open time exactly at the current time",
			openTime: time.Date(2026, 8, 29, 9, 0, 0, 0, time.UTC),
		},
		{
			name:     "open time on a mark other than the hour",
			openTime: time.Date(2026, 8, 29, 8, 45, 0, 0, time.UTC),
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := validWriteDto()
			writeDto.OpenTime = testCase.openTime

			kCandleDomain, err := NewKCandleDomain(writeDto, currentTime)

			assert.NoError(t, err)
			kCandle := kCandleDomain.ToEntity()
			assert.Equal(t, "BTCUSDT", kCandle.Symbol)
			assert.Equal(t, testCase.openTime, kCandle.OpenTime)
			assert.True(t, decimal.RequireFromString("110").Equal(kCandle.Close))
			assert.True(t, decimal.RequireFromString("600").Equal(kCandle.TakerBuyQuoteVolume.Decimal))
		})
	}
}

func reportedFigure(value string) decimal.NullDecimal {
	return decimal.NewNullDecimal(decimal.RequireFromString(value))
}

// unreportedFigure differs from zero: zero means none traded, this means the market never said.
func unreportedFigure() decimal.NullDecimal {
	return decimal.NullDecimal{}
}

func TestOptionalFigureDomain_AnUnreportedFigureIsNotZero(t *testing.T) {
	unreported := NewOptionalFigureDomain(unreportedFigure())
	tradedNone := NewOptionalFigureDomain(reportedFigure("0"))

	assert.False(t, unreported.Value().Valid)
	assert.True(t, tradedNone.Value().Valid)
	assert.True(t, tradedNone.Value().Decimal.IsZero())
}

func TestOptionalFigureDomain_PlusKeepsAnUnreportedFigureUnreported(t *testing.T) {
	testCases := []struct {
		name             string
		accumulated      decimal.NullDecimal
		added            decimal.NullDecimal
		expectedReported bool
		expectedValue    string
	}{
		{
			name:        "nothing reported stays nothing reported",
			accumulated: unreportedFigure(), added: unreportedFigure(),
			expectedReported: false,
		},
		{
			name:        "two reported readings add up",
			accumulated: reportedFigure("100"), added: reportedFigure("23.5"),
			expectedReported: true, expectedValue: "123.5",
		},
		{
			// A later reading after an unreported slot is kept rather than discarded.
			name:        "a first reading arriving after nothing is that reading",
			accumulated: unreportedFigure(), added: reportedFigure("42"),
			expectedReported: true, expectedValue: "42",
		},
		{
			name:        "nothing added to a reading leaves it alone",
			accumulated: reportedFigure("42"), added: unreportedFigure(),
			expectedReported: true, expectedValue: "42",
		},
		{
			name:        "a reported zero is still reported",
			accumulated: unreportedFigure(), added: reportedFigure("0"),
			expectedReported: true, expectedValue: "0",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			summed := NewOptionalFigureDomain(testCase.accumulated).Plus(testCase.added)

			assert.Equal(t, testCase.expectedReported, summed.Value().Valid)
			if testCase.expectedReported {
				assert.Equal(t, testCase.expectedValue, summed.Value().Decimal.String())
			}
		})
	}
}

func TestOptionalFigureDomain_OnlyAReportedFigureCanBreakTheNoNegativesRule(t *testing.T) {
	testCases := []struct {
		name               string
		figure             decimal.NullDecimal
		expectedIsNegative bool
	}{
		{name: "a negative reading", figure: reportedFigure("-1"), expectedIsNegative: true},
		{name: "zero", figure: reportedFigure("0"), expectedIsNegative: false},
		{name: "a positive reading", figure: reportedFigure("12"), expectedIsNegative: false},
		{name: "nothing reported", figure: unreportedFigure(), expectedIsNegative: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			isNegative := NewOptionalFigureDomain(testCase.figure).IsNegative()

			assert.Equal(t, testCase.expectedIsNegative, isNegative)
		})
	}
}

func TestOptionalFigureDomain_AnUnreportedFigureReachesAScriptAsZero(t *testing.T) {
	// Scripts receive plain numbers, so "not reported" knowingly becomes zero here.
	assert.InDelta(t, 0.0,
		NewOptionalFigureDomain(unreportedFigure()).AsScriptFigure(), 0)
	assert.InDelta(t, 12.5,
		NewOptionalFigureDomain(reportedFigure("12.5")).AsScriptFigure(), 0)
}
