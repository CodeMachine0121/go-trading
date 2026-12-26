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

var summaryDay = time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)

func summaryFigure(text string) decimal.Decimal {
	return decimal.RequireFromString(text)
}

func reportedSummaryFigure(text string) decimal.NullDecimal {
	return decimal.NewNullDecimal(decimal.RequireFromString(text))
}

func contractMinute(hour int, minute int, withIndex bool) entities.KCandleContract {
	kCandle := entities.KCandleContract{
		Symbol: "BTCUSDT", OpenTime: summaryDay.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute),
		Open: summaryFigure("100"), High: summaryFigure("110"), Low: summaryFigure("90"), Close: summaryFigure("105"),
		Volume: summaryFigure("1"), TradeCount: 7,
		MarkOpen: summaryFigure("101"), MarkHigh: summaryFigure("111"), MarkLow: summaryFigure("91"), MarkClose: summaryFigure("106"),
		PremiumIndexOpen: reportedSummaryFigure("0.1"), PremiumIndexHigh: reportedSummaryFigure("0.2"),
		PremiumIndexLow: reportedSummaryFigure("0.0"), PremiumIndexClose: reportedSummaryFigure("0.1"),
	}
	if withIndex {
		kCandle.IndexOpen, kCandle.IndexHigh = reportedSummaryFigure("102"), reportedSummaryFigure("112")
		kCandle.IndexLow, kCandle.IndexClose = reportedSummaryFigure("92"), reportedSummaryFigure("107")
	}

	return kCandle
}

func TestContractDayWithOneMinuteMissingTheIndexHasNoIndexForThatDay(t *testing.T) {
	minutes := []entities.KCandleContract{contractMinute(3, 0, true), contractMinute(3, 1, false), contractMinute(4, 0, true)}

	summaryDayEntity := domains.NewKCandleContractSummaryDayDomain("BTCUSDT", summaryDay, 2, minutes).ToEntity()

	assert.True(t, summaryDayEntity.Summarized)
	assert.Equal(t, int64(2), summaryDayEntity.Revision)
	require.Len(t, summaryDayEntity.Summaries, 3)
	for _, summary := range summaryDayEntity.Summaries {
		switch {
		case summary.Interval == "1d":
			assert.False(t, summary.IndexOpen.Valid, "the day holds the minute without an index")
			assert.True(t, summary.PremiumIndexOpen.Valid)
			assert.True(t, summary.MarkClose.Equal(summaryFigure("106")))
			assert.Equal(t, int64(21), summary.TradeCount)
		case summary.OpenTime.Equal(summaryDay.Add(3 * time.Hour)):
			assert.False(t, summary.IndexOpen.Valid, "03:00 holds the minute without an index")
		default:
			assert.True(t, summary.IndexClose.Valid, "04:00 has every minute's index")
			assert.True(t, summary.IndexClose.Decimal.Equal(summaryFigure("107")))
		}
	}
}

func everyFigureContractMinute() entities.KCandleContract {
	return entities.KCandleContract{
		Symbol: "BTCUSDT", OpenTime: summaryDay.Add(5 * time.Hour),
		Open: summaryFigure("1"), High: summaryFigure("2"), Low: summaryFigure("3"), Close: summaryFigure("4"),
		Volume: summaryFigure("5"), QuoteVolume: summaryFigure("6"),
		TakerBuyBaseVolume: summaryFigure("7"), TakerBuyQuoteVolume: summaryFigure("8"), TradeCount: 9,
		MarkOpen: summaryFigure("10"), MarkHigh: summaryFigure("11"), MarkLow: summaryFigure("12"), MarkClose: summaryFigure("13"),
		IndexOpen: reportedSummaryFigure("14"), IndexHigh: reportedSummaryFigure("15"),
		IndexLow: reportedSummaryFigure("16"), IndexClose: reportedSummaryFigure("17"),
		PremiumIndexOpen: reportedSummaryFigure("18"), PremiumIndexHigh: reportedSummaryFigure("19"),
		PremiumIndexLow: reportedSummaryFigure("20"), PremiumIndexClose: reportedSummaryFigure("21"),
	}
}

func TestSummaryOfASingleContractMinuteCarriesEveryFigure(t *testing.T) {
	minute := everyFigureContractMinute()

	summaryDayEntity := domains.NewKCandleContractSummaryDayDomain(
		"BTCUSDT", summaryDay, 0, []entities.KCandleContract{minute}).ToEntity()

	require.Len(t, summaryDayEntity.Summaries, 2)
	for _, summary := range summaryDayEntity.Summaries {
		roundTripped := summary.ToKCandleContract()
		roundTripped.OpenTime = minute.OpenTime
		assert.Equal(t, minute.ToDto(), roundTripped.ToDto(), summary.Interval)
	}
}
