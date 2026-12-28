package kcandle

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

func spotMinute(hour int, minute int, open string, high string, low string, closePrice string, volume string) KCandle {
	return KCandle{
		Symbol: "BTCUSDT", OpenTime: summaryDay.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute),
		Open: summaryFigure(open), High: summaryFigure(high), Low: summaryFigure(low), Close: summaryFigure(closePrice), Volume: summaryFigure(volume),
	}
}

func summaryOf(t *testing.T, summaryDayEntity KCandleSummaryDay, interval string, openTime time.Time) KCandleSummary {
	t.Helper()

	for _, summary := range summaryDayEntity.Summaries {
		if summary.Interval == interval && summary.OpenTime.Equal(openTime) {
			return summary
		}
	}
	require.Failf(t, "summary missing", "%s at %s", interval, openTime)

	return KCandleSummary{}
}

func TestKCandleSummaryDayDomain_SpotDayMergesEachHourAndTheWholeDay(t *testing.T) {
	minutes := []KCandle{
		spotMinute(14, 30, "103", "108", "101", "106", "2"),
		spotMinute(14, 5, "100", "105", "99", "103", "1"),
		spotMinute(15, 10, "106", "112", "104", "110", "4"),
	}

	summaryDayEntity := NewKCandleSummaryDayDomain("BTCUSDT", summaryDay, 3, minutes).ToEntity()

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

func TestKCandleSummaryDayDomain_DayWithoutMinutesIsSummarizedWithNoCandles(t *testing.T) {
	summaryDayEntity := NewKCandleSummaryDayDomain("2330", summaryDay, 0, nil).ToEntity()

	assert.True(t, summaryDayEntity.Summarized)
	assert.Empty(t, summaryDayEntity.Summaries)
}

func TestKCandleSummaryDayDomain_SpotDayKeepsFiguresTheMarketDoesNotReportUnreported(t *testing.T) {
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

			summaryDayEntity := NewKCandleSummaryDayDomain(
				"2330", summaryDay, 0, []KCandle{first, second}).ToEntity()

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

func TestKCandle_SummaryOfASingleSpotMinuteCarriesEveryFigure(t *testing.T) {
	minute := KCandle{
		Symbol: "BTCUSDT", OpenTime: summaryDay.Add(5 * time.Hour),
		Open: summaryFigure("1"), High: summaryFigure("2"), Low: summaryFigure("3"), Close: summaryFigure("4"),
		Volume: summaryFigure("5"), QuoteVolume: reportedSummaryFigure("6"),
		TakerBuyBaseVolume: reportedSummaryFigure("7"), TakerBuyQuoteVolume: reportedSummaryFigure("8"),
	}

	summaryDayEntity := NewKCandleSummaryDayDomain(
		"BTCUSDT", summaryDay, 0, []KCandle{minute}).ToEntity()

	require.Len(t, summaryDayEntity.Summaries, 2)
	for _, summary := range summaryDayEntity.Summaries {
		roundTripped := summary.ToKCandle()
		roundTripped.OpenTime = minute.OpenTime
		assert.Equal(t, minute.ToDto(), roundTripped.ToDto(), summary.Interval)
	}
}

var summaryPlanNow = time.Date(2026, 10, 18, 10, 20, 0, 0, time.UTC)

func summaryPlanAt(t *testing.T, interval string, startTime time.Time, endTime time.Time) KCandleSummaryPlanDomain {
	t.Helper()

	seriesQueryDomain, err := NewKCandleSeriesQueryDomain(
		KCandleSeriesQueryDto{Symbol: "BTCUSDT", StartTime: startTime, EndTime: endTime, Interval: interval},
		market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}).
			MarketOf(string(market.MarketCrypto)),
		1000,
	)
	require.NoError(t, err)

	return NewKCandleSummaryPlanDomain(seriesQueryDomain, summaryPlanNow)
}

func summaryMoment(text string) time.Time {
	moment, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		panic(err)
	}

	return moment
}

func TestKCandleSummaryPlanDomain_TakesWholeFinishedBucketsFromSummaries(t *testing.T) {
	testCases := []struct {
		name                    string
		interval                string
		startTime               string
		endTime                 string
		expectedSummaryInterval market.AggregationIntervalVo
		expectedSummarizedStart string
		expectedSummarizedEnd   string
	}{
		{"nine hundred days of daily candles", "1d", "2024-04-25T16:17:48.450Z", "2026-10-12T16:17:48.450Z",
			market.AggregationIntervalOneDay, "2024-04-26T00:00:00Z", "2026-10-12T00:00:00Z"},
		{"four hours come from hourly summaries", "4h", "2026-10-10T00:00:00Z", "2026-10-11T23:59:00Z",
			market.AggregationIntervalOneHour, "2026-10-10T00:00:00Z", "2026-10-11T20:00:00Z"},
		{"daily candles up to now stop before today", "1d", "2026-10-10T00:00:00Z", "2026-10-18T10:20:00Z",
			market.AggregationIntervalOneDay, "2026-10-10T00:00:00Z", "2026-10-18T00:00:00Z"},
		{"hourly candles up to now stop before today", "1h", "2026-10-17T00:00:00Z", "2026-10-18T10:20:00Z",
			market.AggregationIntervalOneHour, "2026-10-17T00:00:00Z", "2026-10-18T00:00:00Z"},
		{"a range ending on a day's last instant summarizes that day", "1d", "2026-10-10T00:00:00Z", "2026-10-15T23:59:59.999999Z",
			market.AggregationIntervalOneDay, "2026-10-10T00:00:00Z", "2026-10-16T00:00:00Z"},
		{"a range ending one instant earlier still merges that day from minutes", "1d", "2026-10-10T00:00:00Z", "2026-10-15T23:59:59.999998Z",
			market.AggregationIntervalOneDay, "2026-10-10T00:00:00Z", "2026-10-15T00:00:00Z"},
		{"a range ending on a four hour bucket's last instant summarizes it", "4h", "2026-10-10T00:00:00Z", "2026-10-10T07:59:59.999999Z",
			market.AggregationIntervalOneHour, "2026-10-10T00:00:00Z", "2026-10-10T08:00:00Z"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			planDomain := summaryPlanAt(t, testCase.interval, summaryMoment(testCase.startTime), summaryMoment(testCase.endTime))

			assert.True(t, planDomain.UsesSummaries())
			assert.Equal(t, testCase.expectedSummaryInterval, planDomain.SummaryInterval())
			assert.Equal(t, summaryMoment(testCase.expectedSummarizedStart), planDomain.SummarizedStart())
			assert.Equal(t, summaryMoment(testCase.expectedSummarizedEnd), planDomain.SummarizedEnd())
		})
	}
}

func TestKCandleQueryDomain_SummaryPlanMergesThePartialEndsFromMinutes(t *testing.T) {
	testCases := []struct {
		name              string
		startTime         string
		endTime           string
		expectedStretches [][2]string
	}{
		{"both ends partial", "2024-04-25T16:17:48.450Z", "2026-10-12T16:17:48.450Z", [][2]string{
			{"2024-04-25T16:17:48.450Z", "2024-04-25T23:59:59.999999Z"},
			{"2026-10-12T00:00:00Z", "2026-10-12T16:17:48.450Z"},
		}},
		{"start on a day edge leaves only today", "2026-10-10T00:00:00Z", "2026-10-18T10:20:00Z", [][2]string{
			{"2026-10-18T00:00:00Z", "2026-10-18T10:20:00Z"},
		}},
		{"a range ending with a whole finished day leaves no minutes to merge", "2026-10-10T00:00:00Z", "2026-10-15T23:59:59.999999Z", [][2]string{}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			planDomain := summaryPlanAt(t, "1d", summaryMoment(testCase.startTime), summaryMoment(testCase.endTime))

			stretches := planDomain.MinuteStretches()

			require.Len(t, stretches, len(testCase.expectedStretches))
			for index, expectedStretch := range testCase.expectedStretches {
				assert.Equal(t, summaryMoment(expectedStretch[0]), stretches[index].StartTime())
				assert.Equal(t, summaryMoment(expectedStretch[1]), stretches[index].EndTime())
			}
		})
	}
}

func TestKCandleSummaryPlanDomain_KeepsMergingMinutesWhenNoWholeFinishedBucketFits(t *testing.T) {
	testCases := []struct {
		name      string
		interval  string
		startTime string
		endTime   string
	}{
		{"fifteen minutes over five days", "15m", "2026-10-13T00:00:00Z", "2026-10-18T00:00:00Z"},
		{"daily candles within today", "1d", "2026-10-18T00:30:00Z", "2026-10-18T10:20:00Z"},
		{"hourly candles inside one hour", "1h", "2026-10-17T09:05:00Z", "2026-10-17T09:55:00Z"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			planDomain := summaryPlanAt(t, testCase.interval, summaryMoment(testCase.startTime), summaryMoment(testCase.endTime))

			assert.False(t, planDomain.UsesSummaries())
		})
	}
}

func TestKCandleSummaryPlanDomain_ListsOnlyTheDaysNotYetSummarized(t *testing.T) {
	planDomain := summaryPlanAt(t, "1d", summaryMoment("2026-10-10T00:00:00Z"), summaryMoment("2026-10-14T00:00:00Z"))

	daysToSummarize := planDomain.DaysToSummarize([]time.Time{summaryMoment("2026-10-10T00:00:00Z"), summaryMoment("2026-10-12T00:00:00Z")})

	assert.Equal(t, []time.Time{summaryMoment("2026-10-11T00:00:00Z"), summaryMoment("2026-10-13T00:00:00Z")}, daysToSummarize)
}

func TestKCandleSummaryPlanDomain_IncludesOnlySummariesOfItsIntervalInsideItsStretch(t *testing.T) {
	planDomain := summaryPlanAt(t, "4h", summaryMoment("2026-10-10T04:00:00Z"), summaryMoment("2026-10-11T23:59:00Z"))

	testCases := []struct {
		name     string
		interval market.AggregationIntervalVo
		openTime string
		expected bool
	}{
		{"an hour inside", market.AggregationIntervalOneHour, "2026-10-10T04:00:00Z", true},
		{"a day of the same stretch", market.AggregationIntervalOneDay, "2026-10-11T00:00:00Z", false},
		{"an hour before the stretch", market.AggregationIntervalOneHour, "2026-10-10T03:00:00Z", false},
		{"the hour at the stretch end", market.AggregationIntervalOneHour, "2026-10-11T20:00:00Z", false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.expected, planDomain.IncludesSummary(testCase.interval, summaryMoment(testCase.openTime)))
		})
	}
}

func TestKCandleQueryDomain_MinuteCapacityCountsEveryMinuteOfTheStretch(t *testing.T) {
	queryDomain, err := NewKCandleQueryDomain(KCandleQueryDto{
		Symbol: "BTCUSDT", StartTime: summaryMoment("2026-10-10T00:00:00Z"), EndTime: summaryMoment("2026-10-10T23:59:59.999999Z"),
	})
	require.NoError(t, err)

	assert.Equal(t, 1440, queryDomain.MinuteCapacity())
}

func TestKCandleQueryDomain_SummaryPlanMergesAMissingDayFromEveryMinuteOfIt(t *testing.T) {
	planDomain := summaryPlanAt(t, "1d", summaryMoment("2026-10-10T00:00:00Z"), summaryMoment("2026-10-14T00:00:00Z"))

	dayStretch := planDomain.DayStretch(summaryMoment("2026-10-11T00:00:00Z"))

	assert.Equal(t, "BTCUSDT", dayStretch.Symbol())
	assert.Equal(t, summaryMoment("2026-10-11T00:00:00Z"), dayStretch.StartTime())
	assert.Equal(t, summaryMoment("2026-10-11T23:59:59.999999Z"), dayStretch.EndTime())
	assert.Equal(t, 1440, dayStretch.MinuteCapacity())
}

func TestKCandleQueryDomain_SummaryPlanNeverReadsMoreThanADayOfMinutesPerStretch(t *testing.T) {
	testCases := []struct {
		name      string
		interval  string
		startTime string
		endTime   string
	}{
		{"nine hundred days ending inside a day", "1d", "2024-04-25T16:17:48.450Z", "2026-10-12T16:17:48.450Z"},
		{"four hours up to now", "4h", "2026-09-01T03:10:00Z", "2026-10-18T10:20:00Z"},
		{"hours reaching into the future", "1h", "2026-10-01T00:00:00Z", "2026-11-05T00:00:00Z"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			planDomain := summaryPlanAt(t, testCase.interval, summaryMoment(testCase.startTime), summaryMoment(testCase.endTime))

			for _, stretch := range planDomain.MinuteStretches() {
				stretchEnd := stretch.EndTime()
				if stretchEnd.After(summaryPlanNow) {
					stretchEnd = summaryPlanNow
				}
				assert.LessOrEqual(t, int(stretchEnd.Sub(stretch.StartTime())/time.Minute)+1, 1440)
			}
		})
	}
}

func TestKCandleQueryDomain_SummaryPlanProbesFromAMissingDayToTheSummarizedEnd(t *testing.T) {
	planDomain := summaryPlanAt(t, "1d", summaryMoment("2026-10-10T00:00:00Z"), summaryMoment("2026-10-14T00:00:00Z"))

	probeStretch := planDomain.StretchFromDay(summaryMoment("2026-10-11T00:00:00Z"))

	assert.Equal(t, summaryMoment("2026-10-11T00:00:00Z"), probeStretch.StartTime())
	assert.Equal(t, summaryMoment("2026-10-13T23:59:59.999999Z"), probeStretch.EndTime())
}

func TestStoredSummaryLengths_AreHoursAndDays(t *testing.T) {
	assert.Equal(t, []market.AggregationIntervalVo{market.AggregationIntervalOneHour, market.AggregationIntervalOneDay},
		market.KCandleSummaryIntervalValues())
}

func TestKCandleSummaryPlanDomain_LeavesOutTheDaysBeforeTheFirstMinute(t *testing.T) {
	planDomain := summaryPlanAt(t, "1d", summaryMoment("2026-10-10T00:00:00Z"), summaryMoment("2026-10-14T00:00:00Z"))
	missingDays := []time.Time{
		summaryMoment("2026-10-10T00:00:00Z"), summaryMoment("2026-10-11T00:00:00Z"),
		summaryMoment("2026-10-12T00:00:00Z"), summaryMoment("2026-10-13T00:00:00Z"),
	}

	testCases := []struct {
		name                string
		firstMinuteOpenTime string
		expectedDays        []time.Time
	}{
		{"history starting mid-stretch keeps its first day even when it starts late in it", "2026-10-12T15:30:00Z",
			[]time.Time{summaryMoment("2026-10-12T00:00:00Z"), summaryMoment("2026-10-13T00:00:00Z")}},
		{"history starting on the first missing day keeps every day", "2026-10-10T00:00:00Z", missingDays},
		{"history starting late on the first missing day keeps every day", "2026-10-10T23:59:00Z",
			missingDays},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.expectedDays,
				planDomain.DaysFromFirstMinute(missingDays, summaryMoment(testCase.firstMinuteOpenTime)))
		})
	}
}
