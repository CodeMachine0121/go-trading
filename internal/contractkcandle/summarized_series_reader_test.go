package contractkcandle

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type summarizedContractSeriesUnderTest struct {
	useCase              *KCandleContractUseCase
	kCandleRepository    *MockKCandleContractRepository
	summaryDayRepository *MockKCandleContractSummaryDayRepository
}

func newSummarizedContractSeriesUnderTest(t *testing.T) summarizedContractSeriesUnderTest {
	t.Helper()

	mockController := gomock.NewController(t)
	kCandleRepository := NewMockKCandleContractRepository(mockController)
	summaryDayRepository := NewMockKCandleContractSummaryDayRepository(mockController)
	now := func() time.Time { return summarizedSeriesNow }

	return summarizedContractSeriesUnderTest{
		useCase: NewKCandleContractUseCase(kCandleRepository, summaryDayRepository,
			tradingsymbol.NewMockContractTradingSymbolRepository(mockController), now,
			market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}), 1000, nil),
		kCandleRepository:    kCandleRepository,
		summaryDayRepository: summaryDayRepository,
	}
}

func (underTest summarizedContractSeriesUnderTest) series(
	t *testing.T, interval string, startTime time.Time, endTime time.Time,
) (KCandleContractSeriesDto, error) {
	return underTest.useCase.GetKCandleContractSeries(t.Context(), kcandle.KCandleSeriesQueryDto{
		Symbol: "BTCUSDT", StartTime: startTime, EndTime: endTime, Interval: interval,
	})
}

// expectMinutes answers one minute read of exactly this stretch with these minutes.
func (underTest summarizedContractSeriesUnderTest) expectMinutes(
	startTime time.Time, endTime time.Time, expectedLimit int, minutes []KCandleContract, readError error,
) *gomock.Call {
	return underTest.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(startTime, endTime), expectedLimit).
		Return(minutes, readError)
}

// expectProbe answers the one-row look for any stored minute from the first missing day to the summarized end.
func (underTest summarizedContractSeriesUnderTest) expectProbe(firstMissingDay time.Time, summarizedEnd time.Time) *gomock.Call {
	return underTest.expectMinutes(firstMissingDay, summarizedEnd.Add(-time.Microsecond), 1,
		[]KCandleContract{contractMinuteAt(firstMissingDay, "100", "1")}, nil)
}

func contractSummaryAt(interval market.AggregationIntervalVo, openTime time.Time, openPrice string, closePrice string, volume string) KCandleContractSummary {
	return KCandleContractSummary{
		Symbol: "BTCUSDT", Interval: string(interval), OpenTime: openTime,
		Open: decimal.RequireFromString(openPrice), High: decimal.RequireFromString("200"),
		Low: decimal.RequireFromString("50"), Close: decimal.RequireFromString(closePrice),
		Volume: decimal.RequireFromString(volume), TradeCount: 1,
		MarkClose: decimal.RequireFromString(closePrice),
	}
}

func summarizedContractDay(day time.Time, summaries ...KCandleContractSummary) KCandleContractSummaryDay {
	return KCandleContractSummaryDay{
		Symbol: "BTCUSDT", Day: day, Revision: 1, Summarized: true, Summaries: summaries,
	}
}

func TestDailySeriesOfSummarizedDaysIsTakenFromTheSummaries(t *testing.T) {
	underTest := newSummarizedContractSeriesUnderTest(t)
	underTest.summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(10), octoberDay(13)).
		Return([]KCandleContractSummaryDay{
			summarizedContractDay(octoberDay(10), contractSummaryAt(market.AggregationIntervalOneDay, octoberDay(10), "100", "101", "10")),
			summarizedContractDay(octoberDay(11), contractSummaryAt(market.AggregationIntervalOneDay, octoberDay(11), "101", "102", "11")),
			summarizedContractDay(octoberDay(12), contractSummaryAt(market.AggregationIntervalOneDay, octoberDay(12), "102", "103", "12")),
		}, nil)
	underTest.expectMinutes(octoberDay(13), octoberDay(13), 1, nil, nil)

	series, seriesError := underTest.series(t, "1d", octoberDay(10), octoberDay(13))
	require.NoError(t, seriesError)

	require.Len(t, series.KCandles, 3)
	for index, expectedClose := range []string{"101", "102", "103"} {
		assert.Equal(t, octoberDay(10+index), series.KCandles[index].OpenTime)
		assert.True(t, series.KCandles[index].Close.Equal(decimal.RequireFromString(expectedClose)))
	}
	assert.True(t, series.KCandles[2].Volume.Equal(decimal.RequireFromString("12")))
}

func TestFourHourSeriesIsMergedFromHourlySummaries(t *testing.T) {
	underTest := newSummarizedContractSeriesUnderTest(t)
	hourlySummaries := make([]KCandleContractSummary, 0, 24)
	for hour := range 24 {
		price := decimal.NewFromInt(int64(100 + hour)).String()
		hourlySummaries = append(hourlySummaries, contractSummaryAt(market.AggregationIntervalOneHour,
			octoberDay(10).Add(time.Duration(hour)*time.Hour), price, price, decimal.NewFromInt(int64(hour+1)).String()))
	}
	underTest.summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneHour, octoberDay(10), octoberDay(11)).
		Return([]KCandleContractSummaryDay{summarizedContractDay(octoberDay(10), hourlySummaries...)}, nil)
	underTest.expectMinutes(octoberDay(11), octoberDay(11), 1, nil, nil)

	series, seriesError := underTest.series(t, "4h", octoberDay(10), octoberDay(11))
	require.NoError(t, seriesError)

	require.Len(t, series.KCandles, 6)
	assert.True(t, series.KCandles[0].Open.Equal(decimal.RequireFromString("100")))
	assert.True(t, series.KCandles[0].Close.Equal(decimal.RequireFromString("103")))
	assert.True(t, series.KCandles[0].Volume.Equal(decimal.RequireFromString("10")))
	assert.Equal(t, int64(4), series.KCandles[0].TradeCount)
	assert.Equal(t, octoberDay(10).Add(20*time.Hour), series.KCandles[5].OpenTime)
}

func TestTodaysDailyCandleIsMergedFromTodaysMinutes(t *testing.T) {
	underTest := newSummarizedContractSeriesUnderTest(t)
	underTest.summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(17), octoberDay(18)).
		Return([]KCandleContractSummaryDay{
			summarizedContractDay(octoberDay(17), contractSummaryAt(market.AggregationIntervalOneDay, octoberDay(17), "100", "101", "10")),
		}, nil)
	underTest.expectMinutes(octoberDay(18), summarizedSeriesNow, 621, []KCandleContract{
		contractMinuteAt(octoberDay(18).Add(10*time.Hour+19*time.Minute), "108", "2"),
		contractMinuteAt(octoberDay(18).Add(time.Minute), "104", "1"),
	}, nil)

	series, seriesError := underTest.series(t, "1d", octoberDay(17), summarizedSeriesNow)
	require.NoError(t, seriesError)

	require.Len(t, series.KCandles, 2)
	assert.True(t, series.KCandles[0].Close.Equal(decimal.RequireFromString("101")))
	assert.Equal(t, octoberDay(18), series.KCandles[1].OpenTime)
	assert.True(t, series.KCandles[1].Open.Equal(decimal.RequireFromString("104")))
	assert.True(t, series.KCandles[1].Close.Equal(decimal.RequireFromString("108")))
	assert.True(t, series.KCandles[1].Volume.Equal(decimal.RequireFromString("3")))
}

func TestTodaysHourlyCandlesAreMergedFromTodaysMinutes(t *testing.T) {
	underTest := newSummarizedContractSeriesUnderTest(t)
	underTest.summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneHour, octoberDay(17), octoberDay(18)).
		Return([]KCandleContractSummaryDay{summarizedContractDay(octoberDay(17),
			contractSummaryAt(market.AggregationIntervalOneHour, octoberDay(17).Add(23*time.Hour), "100", "101", "10"))}, nil)
	underTest.expectMinutes(octoberDay(18), summarizedSeriesNow, 621, []KCandleContract{
		contractMinuteAt(octoberDay(18), "104", "1"),
		contractMinuteAt(octoberDay(18).Add(10*time.Hour+5*time.Minute), "108", "2"),
	}, nil)

	series, seriesError := underTest.series(t, "1h", octoberDay(17), summarizedSeriesNow)
	require.NoError(t, seriesError)

	require.Len(t, series.KCandles, 3)
	assert.Equal(t, octoberDay(17).Add(23*time.Hour), series.KCandles[0].OpenTime)
	assert.Equal(t, octoberDay(18), series.KCandles[1].OpenTime)
	assert.Equal(t, octoberDay(18).Add(10*time.Hour), series.KCandles[2].OpenTime)
	assert.True(t, series.KCandles[2].Close.Equal(decimal.RequireFromString("108")))
}

func TestFineSeriesStillMergesEveryMinute(t *testing.T) {
	underTest := newSummarizedContractSeriesUnderTest(t)
	// The unchanged source limit: four round-the-clock buckets plus the spare one, fifteen minutes each.
	underTest.expectMinutes(octoberDay(13), octoberDay(13).Add(time.Hour), 75, []KCandleContract{
		contractMinuteAt(octoberDay(13).Add(time.Minute), "104", "1"),
	}, nil)

	series, seriesError := underTest.series(t, "15m", octoberDay(13), octoberDay(13).Add(time.Hour))
	require.NoError(t, seriesError)

	require.Len(t, series.KCandles, 1)
	assert.True(t, series.KCandles[0].Close.Equal(decimal.RequireFromString("104")))
}

func TestMissingDaysAreMergedFromTheirMinutesAndStored(t *testing.T) {
	testCases := []struct {
		name             string
		missingDayState  []KCandleContractSummaryDay
		expectedRevision int64
		isStored         bool
	}{
		{"a day never summarized", nil, 0, true},
		{"a day voided since it was summarized", []KCandleContractSummaryDay{
			{Symbol: "BTCUSDT", Day: octoberDay(11), Revision: 3},
		}, 3, true},
		{"a day changed while it was merged is still answered", nil, 0, false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newSummarizedContractSeriesUnderTest(t)
			underTest.summaryDayRepository.EXPECT().
				FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(10), octoberDay(12)).
				Return(append([]KCandleContractSummaryDay{
					summarizedContractDay(octoberDay(10), contractSummaryAt(market.AggregationIntervalOneDay, octoberDay(10), "100", "101", "10")),
				}, testCase.missingDayState...), nil)
			underTest.expectProbe(octoberDay(11), octoberDay(12))
			underTest.expectMinutes(octoberDay(11), octoberDay(11).Add(lastMicrosecondOfADay), minutesInADay,
				[]KCandleContract{
					contractMinuteAt(octoberDay(11).Add(9*time.Hour), "105", "2"),
					contractMinuteAt(octoberDay(11).Add(9*time.Hour+30*time.Minute), "107", "3"),
				}, nil)
			underTest.summaryDayRepository.EXPECT().
				SaveSummarized(gomock.Any(), gomock.Cond(func(summaryDay KCandleContractSummaryDay) bool {
					return summaryDay.Day.Equal(octoberDay(11)) && summaryDay.Revision == testCase.expectedRevision &&
						summaryDay.Summarized && len(summaryDay.Summaries) == 2
				})).
				Return(testCase.isStored, nil)
			underTest.expectMinutes(octoberDay(12), octoberDay(12), 1, nil, nil)

			series, seriesError := underTest.series(t, "1d", octoberDay(10), octoberDay(12))
			require.NoError(t, seriesError)

			require.Len(t, series.KCandles, 2)
			assert.True(t, series.KCandles[0].Close.Equal(decimal.RequireFromString("101")))
			assert.Equal(t, octoberDay(11), series.KCandles[1].OpenTime)
			assert.True(t, series.KCandles[1].Open.Equal(decimal.RequireFromString("105")))
			assert.True(t, series.KCandles[1].Close.Equal(decimal.RequireFromString("107")))
			assert.True(t, series.KCandles[1].Volume.Equal(decimal.RequireFromString("5")))
		})
	}
}

func TestDayWithoutMinutesIsStoredAsEmptyAndHasNoCandle(t *testing.T) {
	underTest := newSummarizedContractSeriesUnderTest(t)
	underTest.summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(11), octoberDay(13)).
		Return(nil, nil)
	underTest.expectProbe(octoberDay(11), octoberDay(13))
	underTest.expectMinutes(octoberDay(11), octoberDay(11).Add(lastMicrosecondOfADay), minutesInADay, nil, nil)
	underTest.expectMinutes(octoberDay(12), octoberDay(12).Add(lastMicrosecondOfADay), minutesInADay,
		[]KCandleContract{contractMinuteAt(octoberDay(12).Add(time.Hour), "100", "1")}, nil)
	underTest.summaryDayRepository.EXPECT().
		SaveSummarized(gomock.Any(), gomock.Cond(func(summaryDay KCandleContractSummaryDay) bool {
			return summaryDay.Day.Equal(octoberDay(11)) && summaryDay.Summarized && len(summaryDay.Summaries) == 0
		})).
		Return(true, nil)
	underTest.summaryDayRepository.EXPECT().
		SaveSummarized(gomock.Any(), gomock.Cond(func(summaryDay KCandleContractSummaryDay) bool {
			return summaryDay.Day.Equal(octoberDay(12))
		})).
		Return(true, nil)
	underTest.expectMinutes(octoberDay(13), octoberDay(13), 1, nil, nil)

	series, seriesError := underTest.series(t, "1d", octoberDay(11), octoberDay(13))
	require.NoError(t, seriesError)

	require.Len(t, series.KCandles, 1)
	assert.Equal(t, octoberDay(12), series.KCandles[0].OpenTime)
}

func TestStretchWithNoMinutesAtAllIsNeitherMergedNorStored(t *testing.T) {
	underTest := newSummarizedContractSeriesUnderTest(t)
	underTest.summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(1), octoberDay(13)).
		Return(nil, nil)
	underTest.expectMinutes(octoberDay(1), octoberDay(13).Add(-time.Microsecond), 1, nil, nil)
	underTest.summaryDayRepository.EXPECT().SaveSummarized(gomock.Any(), gomock.Any()).Times(0)
	underTest.expectMinutes(octoberDay(13), octoberDay(13), 1, nil, nil)

	series, seriesError := underTest.series(t, "1d", octoberDay(1), octoberDay(13))
	require.NoError(t, seriesError)

	assert.Empty(t, series.KCandles)
}

func TestFillingStopsAtTheFirstDayThatCannotBeReadKeepingTheDaysBefore(t *testing.T) {
	underTest := newSummarizedContractSeriesUnderTest(t)
	readFailure := errors.New("database unreachable")
	underTest.summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(10), octoberDay(13)).
		Return(nil, nil)
	gomock.InOrder(
		underTest.expectProbe(octoberDay(10), octoberDay(13)),
		underTest.expectMinutes(octoberDay(10), octoberDay(10).Add(lastMicrosecondOfADay), minutesInADay, nil, nil),
		underTest.summaryDayRepository.EXPECT().SaveSummarized(gomock.Any(),
			gomock.Cond(func(summaryDay KCandleContractSummaryDay) bool {
				return summaryDay.Day.Equal(octoberDay(10))
			})).Return(true, nil),
		underTest.expectMinutes(octoberDay(11), octoberDay(11).Add(lastMicrosecondOfADay), minutesInADay, nil, readFailure),
	)

	_, seriesError := underTest.series(t, "1d", octoberDay(10), octoberDay(13))

	assert.ErrorIs(t, seriesError, readFailure)
}

func TestCoarseSeriesReportsWhicheverReadFails(t *testing.T) {
	failure := errors.New("storage unreachable")
	testCases := []struct {
		name    string
		arrange func(underTest summarizedContractSeriesUnderTest)
	}{
		{"reading the day states", func(underTest summarizedContractSeriesUnderTest) {
			underTest.summaryDayRepository.EXPECT().FindDaysInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil, failure)
		}},
		{"probing for any stored minute", func(underTest summarizedContractSeriesUnderTest) {
			underTest.summaryDayRepository.EXPECT().FindDaysInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil, nil)
			underTest.expectMinutes(octoberDay(11), octoberDay(12).Add(-time.Microsecond), 1, nil, failure)
		}},
		{"storing a merged day", func(underTest summarizedContractSeriesUnderTest) {
			underTest.summaryDayRepository.EXPECT().FindDaysInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil, nil)
			underTest.expectProbe(octoberDay(11), octoberDay(12))
			underTest.expectMinutes(octoberDay(11), octoberDay(11).Add(lastMicrosecondOfADay), minutesInADay, nil, nil)
			underTest.summaryDayRepository.EXPECT().SaveSummarized(gomock.Any(), gomock.Any()).Return(false, failure)
		}},
		{"reading the partial end", func(underTest summarizedContractSeriesUnderTest) {
			underTest.summaryDayRepository.EXPECT().FindDaysInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				Return([]KCandleContractSummaryDay{{Day: octoberDay(11), Summarized: true}}, nil)
			underTest.expectMinutes(octoberDay(12), octoberDay(12), 1, nil, failure)
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newSummarizedContractSeriesUnderTest(t)
			testCase.arrange(underTest)

			_, seriesError := underTest.series(t, "1d", octoberDay(11), octoberDay(12))

			assert.ErrorIs(t, seriesError, failure)
		})
	}
}

func TestNineHundredSummarizedDaysAnswerEveryFigureOfEachDaysSummary(t *testing.T) {
	underTest := newSummarizedContractSeriesUnderTest(t)
	firstDay := time.Date(2024, 4, 1, 0, 0, 0, 0, time.UTC)
	lastDayEnd := firstDay.Add(900 * kcandle.KCandleSummaryDayLength)
	summaryDays := make([]KCandleContractSummaryDay, 0, 900)
	for dayIndex := range 900 {
		day := firstDay.Add(time.Duration(dayIndex) * kcandle.KCandleSummaryDayLength)
		summary := KCandleContractSummary{
			Symbol: "BTCUSDT", Interval: string(market.AggregationIntervalOneDay), OpenTime: day,
			Open: decimal.NewFromInt(int64(1000 + dayIndex)), High: decimal.NewFromInt(int64(2000 + dayIndex)),
			Low: decimal.NewFromInt(int64(500 + dayIndex)), Close: decimal.NewFromInt(int64(1001 + dayIndex)),
			Volume: decimal.NewFromInt(int64(dayIndex + 1)), QuoteVolume: decimal.NewFromInt(int64(dayIndex + 2)),
			TakerBuyBaseVolume: decimal.NewFromInt(int64(dayIndex + 3)), TakerBuyQuoteVolume: decimal.NewFromInt(int64(dayIndex + 4)),
			TradeCount: int64(dayIndex + 5),
			MarkOpen:   decimal.NewFromInt(int64(1100 + dayIndex)), MarkHigh: decimal.NewFromInt(int64(2100 + dayIndex)),
			MarkLow: decimal.NewFromInt(int64(600 + dayIndex)), MarkClose: decimal.NewFromInt(int64(1101 + dayIndex)),
			IndexOpen:         decimal.NewNullDecimal(decimal.NewFromInt(int64(1200 + dayIndex))),
			IndexHigh:         decimal.NewNullDecimal(decimal.NewFromInt(int64(2200 + dayIndex))),
			IndexLow:          decimal.NewNullDecimal(decimal.NewFromInt(int64(700 + dayIndex))),
			IndexClose:        decimal.NewNullDecimal(decimal.NewFromInt(int64(1201 + dayIndex))),
			PremiumIndexOpen:  decimal.NewNullDecimal(decimal.RequireFromString("0.1")),
			PremiumIndexHigh:  decimal.NewNullDecimal(decimal.RequireFromString("0.3")),
			PremiumIndexLow:   decimal.NewNullDecimal(decimal.RequireFromString("-0.1")),
			PremiumIndexClose: decimal.NewNullDecimal(decimal.RequireFromString("0.2")),
		}
		summaryDays = append(summaryDays, summarizedContractDay(day, summary))
	}
	underTest.summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, firstDay, lastDayEnd).
		Return(summaryDays, nil)
	underTest.expectMinutes(lastDayEnd, lastDayEnd, 1, nil, nil)

	series, seriesError := underTest.series(t, "1d", firstDay, lastDayEnd)
	require.NoError(t, seriesError)

	require.Len(t, series.KCandles, 900)
	for dayIndex, summaryDay := range summaryDays {
		// A day merged from its own single summary must read exactly as that summary.
		assert.Equal(t, summaryDay.Summaries[0].ToKCandleContract().ToDto(), series.KCandles[dayIndex])
	}
}

func TestFourHourBucketWithOneHourMissingThePremiumHasNoPremium(t *testing.T) {
	underTest := newSummarizedContractSeriesUnderTest(t)
	hourlySummaries := make([]KCandleContractSummary, 0, 24)
	for hour := range 24 {
		price := decimal.NewFromInt(int64(100 + hour)).String()
		summary := contractSummaryAt(market.AggregationIntervalOneHour,
			octoberDay(10).Add(time.Duration(hour)*time.Hour), price, price, "1")
		if hour != 1 {
			summary.PremiumIndexOpen = decimal.NewNullDecimal(decimal.RequireFromString("0.1"))
			summary.PremiumIndexHigh = decimal.NewNullDecimal(decimal.RequireFromString("0.2"))
			summary.PremiumIndexLow = decimal.NewNullDecimal(decimal.RequireFromString("0.0"))
			summary.PremiumIndexClose = decimal.NewNullDecimal(decimal.RequireFromString("0.1"))
		}
		hourlySummaries = append(hourlySummaries, summary)
	}
	underTest.summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneHour, octoberDay(10), octoberDay(11)).
		Return([]KCandleContractSummaryDay{summarizedContractDay(octoberDay(10), hourlySummaries...)}, nil)
	underTest.expectMinutes(octoberDay(11), octoberDay(11), 1, nil, nil)

	series, seriesError := underTest.series(t, "4h", octoberDay(10), octoberDay(11))
	require.NoError(t, seriesError)

	require.Len(t, series.KCandles, 6)
	assert.False(t, series.KCandles[0].PremiumIndexOpen.Valid, "the 01:00 hour has no premium index")
	assert.True(t, series.KCandles[0].MarkClose.Equal(decimal.RequireFromString("103")))
	assert.True(t, series.KCandles[0].Volume.Equal(decimal.RequireFromString("4")))
	assert.True(t, series.KCandles[1].PremiumIndexClose.Valid, "04:00–08:00 has every hour's premium index")
}

func TestWeekWithTwoDaysWithoutMinutesHasFiveDailyCandles(t *testing.T) {
	underTest := newSummarizedContractSeriesUnderTest(t)
	underTest.summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(10), octoberDay(17)).
		Return(nil, nil)
	underTest.expectProbe(octoberDay(10), octoberDay(17))
	for day := 10; day < 17; day++ {
		minutes := []KCandleContract{contractMinuteAt(octoberDay(day).Add(time.Hour), "100", "1")}
		if day == 11 || day == 12 {
			minutes = nil
		}
		underTest.expectMinutes(octoberDay(day), octoberDay(day).Add(lastMicrosecondOfADay), minutesInADay, minutes, nil)
	}
	storedEmptyDays := 0
	underTest.summaryDayRepository.EXPECT().SaveSummarized(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, summaryDay KCandleContractSummaryDay) (bool, error) {
			if len(summaryDay.Summaries) == 0 {
				storedEmptyDays++
			}

			return true, nil
		}).Times(7)
	underTest.expectMinutes(octoberDay(17), octoberDay(17), 1, nil, nil)

	series, seriesError := underTest.series(t, "1d", octoberDay(10), octoberDay(17))
	require.NoError(t, seriesError)

	require.Len(t, series.KCandles, 5)
	for _, kCandle := range series.KCandles {
		assert.NotEqual(t, octoberDay(11), kCandle.OpenTime)
		assert.NotEqual(t, octoberDay(12), kCandle.OpenTime)
	}
	assert.Equal(t, 2, storedEmptyDays, "the two empty days hold no summary candle")
}

func TestContractSummaryFlightCoalescesConcurrentDifferentIntervals(t *testing.T) {
	mockController := gomock.NewController(t)
	kCandleRepository := NewMockKCandleContractRepository(mockController)
	summaryDayRepository := NewMockKCandleContractSummaryDayRepository(mockController)
	now := func() time.Time { return summarizedSeriesNow }

	contractFlight := kcandle.NewKCandleSummaryFlight[KCandleContractSummaryDay]()
	contractUseCase := NewKCandleContractUseCase(
		kCandleRepository, summaryDayRepository, tradingsymbol.NewMockContractTradingSymbolRepository(mockController),
		now, market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}), 1000, contractFlight)

	dayMinutes := []KCandleContract{
		contractMinuteAt(octoberDay(11).Add(time.Hour), "100", "1"),
		contractMinuteAt(octoberDay(11).Add(5*time.Hour), "110", "2"),
	}

	summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", gomock.Any(), octoberDay(11), octoberDay(12)).
		Return(nil, nil).Times(2)

	probeCount := atomic.Int32{}
	secondProbed := make(chan struct{})
	kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(11), octoberDay(12).Add(-time.Microsecond)), 1).
		DoAndReturn(func(_ context.Context, _ kcandle.KCandleQueryDomain, _ int) ([]KCandleContract, error) {
			if probeCount.Add(1) == 2 {
				close(secondProbed)
			}
			return []KCandleContract{dayMinutes[0]}, nil
		}).Times(2)

	inFlightEntered := make(chan struct{})
	releaseFlight := make(chan struct{})
	kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(11), octoberDay(11).Add(lastMicrosecondOfADay)), minutesInADay).
		DoAndReturn(func(_ context.Context, _ kcandle.KCandleQueryDomain, _ int) ([]KCandleContract, error) {
			close(inFlightEntered)
			<-releaseFlight
			return dayMinutes, nil
		}).Times(1)
	summaryDayRepository.EXPECT().
		SaveSummarized(gomock.Any(), gomock.Any()).Return(true, nil).Times(1)
	kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(12), octoberDay(12)), 1).
		Return(nil, nil).Times(2)

	var dailySeries, fourHourSeries KCandleContractSeriesDto
	var dailyErr, fourHourErr error
	var waitGroup sync.WaitGroup
	waitGroup.Add(2)

	go func() {
		defer waitGroup.Done()
		dailySeries, dailyErr = contractUseCase.GetKCandleContractSeries(t.Context(), kcandle.KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: octoberDay(11), EndTime: octoberDay(12), Interval: "1d",
		})
	}()

	<-inFlightEntered

	go func() {
		defer waitGroup.Done()
		fourHourSeries, fourHourErr = contractUseCase.GetKCandleContractSeries(t.Context(), kcandle.KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: octoberDay(11), EndTime: octoberDay(12), Interval: "4h",
		})
	}()

	<-secondProbed
	time.Sleep(30 * time.Millisecond)
	close(releaseFlight)
	waitGroup.Wait()

	require.NoError(t, dailyErr)
	require.NoError(t, fourHourErr)
	require.Len(t, dailySeries.KCandles, 1)
	require.Len(t, fourHourSeries.KCandles, 2)
}

// latestBuckets reaches for the last two finished buckets before the running one, 2026-10-18.
func latestBuckets(t *testing.T, interval string) kcandle.IndicatorSourceReachDomain {
	t.Helper()

	intervalDomain, intervalError := market.NewAggregationIntervalDomain(interval)
	require.NoError(t, intervalError)

	return kcandle.NewIndicatorSourceReachDomain("BTCUSDT", intervalDomain, 2, octoberDay(18))
}

func bucketOpenTimes(candles []KCandleContract) []time.Time {
	openTimes := make([]time.Time, 0, len(candles))
	for _, candle := range candles {
		openTimes = append(openTimes, candle.OpenTime)
	}

	return openTimes
}

func TestContractLatestBucketsAreReadStretchByStretch(t *testing.T) {
	failure := errors.New("storage unreachable")
	dailySummaryOf := func(day int) KCandleContractSummaryDay {
		return KCandleContractSummaryDay{Symbol: "BTCUSDT", Day: octoberDay(day), Revision: 1, Summarized: true,
			Summaries: []KCandleContractSummary{{Symbol: "BTCUSDT", Interval: "1d", OpenTime: octoberDay(day)}}}
	}
	emptyDay := func(day int) KCandleContractSummaryDay {
		return KCandleContractSummaryDay{Symbol: "BTCUSDT", Day: octoberDay(day), Revision: 1, Summarized: true}
	}
	daysBetween := func(days *MockKCandleContractSummaryDayRepository, firstDay int, endDay int) *gomock.Call {
		return days.EXPECT().FindDaysInRange(
			gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(firstDay), octoberDay(endDay))
	}
	testCases := []struct {
		name     string
		interval string
		arrange  func(candles *MockKCandleContractRepository, days *MockKCandleContractSummaryDayRepository)
		expected []time.Time
		failure  error
	}{
		{"an interval without summaries counts back over the stored minutes", "15m",
			func(candles *MockKCandleContractRepository, _ *MockKCandleContractSummaryDayRepository) {
				candles.EXPECT().FindLatestBefore(gomock.Any(), "BTCUSDT", octoberDay(18), 45).
					Return([]KCandleContract{{OpenTime: octoberDay(17)}}, nil)
			}, []time.Time{octoberDay(17)}, nil},
		{"one stretch is enough when every bucket holds candles", "1d",
			func(_ *MockKCandleContractRepository, days *MockKCandleContractSummaryDayRepository) {
				daysBetween(days, 16, 18).Return([]KCandleContractSummaryDay{dailySummaryOf(16), dailySummaryOf(17)}, nil)
			}, []time.Time{octoberDay(16), octoberDay(17)}, nil},
		{"an empty stretch is jumped over to the candle before it", "1d",
			func(candles *MockKCandleContractRepository, days *MockKCandleContractSummaryDayRepository) {
				gomock.InOrder(
					daysBetween(days, 16, 18).Return([]KCandleContractSummaryDay{emptyDay(16), dailySummaryOf(17)}, nil),
					candles.EXPECT().FindLatestBefore(gomock.Any(), "BTCUSDT", octoberDay(16), 1).
						Return([]KCandleContract{{OpenTime: octoberDay(12).Add(5 * time.Hour)}}, nil),
					daysBetween(days, 11, 13).Return([]KCandleContractSummaryDay{emptyDay(11), dailySummaryOf(12)}, nil),
				)
			}, []time.Time{octoberDay(17), octoberDay(12)}, nil},
		{"history running out ends it with what was found", "1d",
			func(candles *MockKCandleContractRepository, days *MockKCandleContractSummaryDayRepository) {
				gomock.InOrder(
					daysBetween(days, 16, 18).Return([]KCandleContractSummaryDay{emptyDay(16), dailySummaryOf(17)}, nil),
					candles.EXPECT().FindLatestBefore(gomock.Any(), "BTCUSDT", octoberDay(16), 1).Return(nil, nil),
				)
			}, []time.Time{octoberDay(17)}, nil},
		{"a stretch that cannot be read is reported", "1d",
			func(_ *MockKCandleContractRepository, days *MockKCandleContractSummaryDayRepository) {
				daysBetween(days, 16, 18).Return(nil, failure)
			}, []time.Time{}, failure},
		{"an earlier candle that cannot be looked for is reported", "1d",
			func(candles *MockKCandleContractRepository, days *MockKCandleContractSummaryDayRepository) {
				daysBetween(days, 16, 18).Return([]KCandleContractSummaryDay{emptyDay(16), dailySummaryOf(17)}, nil)
				candles.EXPECT().FindLatestBefore(gomock.Any(), "BTCUSDT", octoberDay(16), 1).Return(nil, failure)
			}, []time.Time{}, failure},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			mockController := gomock.NewController(t)
			candles := NewMockKCandleContractRepository(mockController)
			days := NewMockKCandleContractSummaryDayRepository(mockController)
			testCase.arrange(candles, days)

			found, readError := NewKCandleContractSummarizedSeriesReader(candles, days, nil).
				ReadLatestBuckets(t.Context(), latestBuckets(t, testCase.interval), summarizedSeriesNow)

			assert.ErrorIs(t, readError, testCase.failure)
			assert.Equal(t, testCase.expected, bucketOpenTimes(found))
		})
	}
}
