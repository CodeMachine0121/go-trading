package domains_test

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
)

func spotMinute(hour int, minute int, open string, high string, low string, closePrice string, volume string) entities.KCandle {
	return entities.KCandle{
		Symbol: "BTCUSDT", OpenTime: summaryDay.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute),
		Open: summaryFigure(open), High: summaryFigure(high), Low: summaryFigure(low), Close: summaryFigure(closePrice), Volume: summaryFigure(volume),
	}
}

func summaryOf(t *testing.T, summaryDayEntity entities.KCandleSummaryDay, interval string, openTime time.Time) entities.KCandleSummary {
	t.Helper()

	for _, summary := range summaryDayEntity.Summaries {
		if summary.Interval == interval && summary.OpenTime.Equal(openTime) {
			return summary
		}
	}
	require.Failf(t, "summary missing", "%s at %s", interval, openTime)

	return entities.KCandleSummary{}
}

func TestSpotDayMergesEachHourAndTheWholeDay(t *testing.T) {
	minutes := []entities.KCandle{
		spotMinute(14, 30, "103", "108", "101", "106", "2"),
		spotMinute(14, 5, "100", "105", "99", "103", "1"),
		spotMinute(15, 10, "106", "112", "104", "110", "4"),
	}

	summaryDayEntity := domains.NewKCandleSummaryDayDomain("BTCUSDT", summaryDay, 3, minutes).ToEntity()

	assert.True(t, summaryDayEntity.Summarized)
	assert.Equal(t, int64(3), summaryDayEntity.Revision)
	assert.Len(t, summaryDayEntity.Summaries, 3)
	fourteenHundred := summaryOf(t, summaryDayEntity, "1h", summaryDay.Add(14*time.Hour))
	assert.True(t, fourteenHundred.Open.Equal(summaryFigure("100")))
	assert.True(t, fourteenHundred.Close.Equal(summaryFigure("106")))
	assert.True(t, fourteenHundred.High.Equal(summaryFigure("108")))
	assert.True(t, fourteenHundred.Low.Equal(summaryFigure("99")))
	assert.True(t, fourteenHundred.Volume.Equal(summaryFigure("3")))
	wholeDay := summaryOf(t, summaryDayEntity, "1d", summaryDay)
	assert.True(t, wholeDay.Open.Equal(summaryFigure("100")))
	assert.True(t, wholeDay.Close.Equal(summaryFigure("110")))
	assert.True(t, wholeDay.High.Equal(summaryFigure("112")))
	assert.True(t, wholeDay.Low.Equal(summaryFigure("99")))
	assert.True(t, wholeDay.Volume.Equal(summaryFigure("7")))
}

func TestDayWithoutMinutesIsSummarizedWithNoCandles(t *testing.T) {
	summaryDayEntity := domains.NewKCandleSummaryDayDomain("2330", summaryDay, 0, nil).ToEntity()

	assert.True(t, summaryDayEntity.Summarized)
	assert.Empty(t, summaryDayEntity.Summaries)
}

func TestSpotDayKeepsFiguresTheMarketDoesNotReportUnreported(t *testing.T) {
	testCases := []struct {
		name                string
		firstQuoteVolume    decimal.NullDecimal
		secondQuoteVolume   decimal.NullDecimal
		expectedQuoteVolume decimal.NullDecimal
	}{
		{"no minute reports it", decimal.NullDecimal{}, decimal.NullDecimal{}, decimal.NullDecimal{}},
		{"only some minutes report it", decimal.NullDecimal{}, reportedSummaryFigure("5"), reportedSummaryFigure("5")},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			first := spotMinute(1, 0, "100", "100", "100", "100", "1")
			first.QuoteVolume = testCase.firstQuoteVolume
			second := spotMinute(1, 1, "100", "100", "100", "100", "1")
			second.QuoteVolume = testCase.secondQuoteVolume

			summaryDayEntity := domains.NewKCandleSummaryDayDomain(
				"2330", summaryDay, 0, []entities.KCandle{first, second}).ToEntity()

			for _, interval := range []string{"1h", "1d"} {
				openTime := summaryDay
				if interval == "1h" {
					openTime = summaryDay.Add(time.Hour)
				}
				quoteVolume := summaryOf(t, summaryDayEntity, interval, openTime).QuoteVolume
				assert.Equal(t, testCase.expectedQuoteVolume.Valid, quoteVolume.Valid, interval)
				if testCase.expectedQuoteVolume.Valid {
					assert.True(t, testCase.expectedQuoteVolume.Decimal.Equal(quoteVolume.Decimal), interval)
				}
			}
		})
	}
}

func TestSummaryOfASingleSpotMinuteCarriesEveryFigure(t *testing.T) {
	minute := entities.KCandle{
		Symbol: "BTCUSDT", OpenTime: summaryDay.Add(5 * time.Hour),
		Open: summaryFigure("1"), High: summaryFigure("2"), Low: summaryFigure("3"), Close: summaryFigure("4"),
		Volume: summaryFigure("5"), QuoteVolume: reportedSummaryFigure("6"),
		TakerBuyBaseVolume: reportedSummaryFigure("7"), TakerBuyQuoteVolume: reportedSummaryFigure("8"),
	}

	summaryDayEntity := domains.NewKCandleSummaryDayDomain(
		"BTCUSDT", summaryDay, 0, []entities.KCandle{minute}).ToEntity()

	require.Len(t, summaryDayEntity.Summaries, 2)
	for _, summary := range summaryDayEntity.Summaries {
		roundTripped := summary.ToKCandle()
		roundTripped.OpenTime = minute.OpenTime
		assert.Equal(t, minute.ToDto(), roundTripped.ToDto(), summary.Interval)
	}
}
