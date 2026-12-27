package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

func TestContractLatestBucketsAgainstStorage(t *testing.T) {
	database := newTestDatabase(t)
	candles, days := NewKCandleContractRepository(database), NewKCandleContractSummaryDayRepository(database)
	today := time.Date(2026, 8, 29, 0, 0, 0, 0, time.UTC)
	// Two minutes on the 28th, nothing on the 27th, one minute on the 20th.
	for _, stored := range []struct {
		openTime   time.Time
		closePrice string
	}{
		{today.AddDate(0, 0, -1).Add(9 * time.Hour), "110"},
		{today.AddDate(0, 0, -1).Add(10 * time.Hour), "115"},
		{today.AddDate(0, 0, -9).Add(5 * time.Hour), "105"},
	} {
		_, saveError := candles.Save(t.Context(), contractCandleAt("BTCUSDT", stored.openTime, stored.closePrice))
		require.NoError(t, saveError)
	}
	oneDay, intervalError := market.NewAggregationIntervalDomain("1d")
	require.NoError(t, intervalError)

	// The first read merges the days it passes and stores them, the second finds them merged.
	for _, readName := range []string{"merging", "merged"} {
		found, readError := contractkcandle.NewKCandleContractSummarizedSeriesReader(candles, days, nil).ReadLatestBuckets(
			t.Context(), kcandle.NewIndicatorSourceReachDomain("BTCUSDT", oneDay, 2, today), today.Add(12*time.Hour))

		require.NoError(t, readError, readName)
		require.Len(t, found, 2, readName)
		assert.True(t, found[0].OpenTime.Equal(today.AddDate(0, 0, -1)), readName)
		assert.Equal(t, "115", found[0].Close.String(), readName)
		assert.Equal(t, "22", found[0].Volume.String(), readName)
		assert.True(t, found[1].OpenTime.Equal(today.AddDate(0, 0, -9)), readName)
		assert.Equal(t, "105", found[1].Close.String(), readName)
	}

	summarized, findError := days.FindDaysInRange(
		t.Context(), "BTCUSDT", market.AggregationIntervalOneDay, today.AddDate(0, 0, -9), today)
	require.NoError(t, findError)
	summarizedDays := make([]time.Time, 0, len(summarized))
	for _, summaryDay := range summarized {
		assert.True(t, summaryDay.Summarized)
		summarizedDays = append(summarizedDays, summaryDay.Day)
	}
	assert.Equal(t, []time.Time{today.AddDate(0, 0, -9), today.AddDate(0, 0, -1)}, summarizedDays)
}

func TestContractHistorySyncAgainstStorage(t *testing.T) {
	database := newTestDatabase(t)
	candles, runs := NewKCandleContractRepository(database), NewKCandleContractHistorySyncRunRepository(database)
	symbols := NewContractTradingSymbolRepository(database)
	require.NoError(t, symbols.RegisterAll(t.Context(), []tradingsymbol.ContractTradingSymbol{{Symbol: "BTCUSDT"}}))
	controller := gomock.NewController(t)
	venue := contractkcandle.NewMockContractMarketDataProxy(t)
	held := contractCandleAt("BTCUSDT", at(9, 0), "150")
	_, saveError := candles.Save(t.Context(), held)
	require.NoError(t, saveError)
	asked := make([]time.Time, 0, 2)
	venue.EXPECT().FetchKCandles(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, window market.KCandleFetchWindowVo) ([]contractkcandle.ContractMarketKCandleVo, error) {
			asked = append(asked, window.StartTime)
			if len(asked) == 1 {
				return []contractkcandle.ContractMarketKCandleVo{reportedContractCandleAt(at(8, 59).AddDate(0, 0, -1), "120")}, nil
			}

			// One minute already held, one new, one whose high is below its low, one still running.
			return []contractkcandle.ContractMarketKCandleVo{
				reportedContractCandleAt(at(9, 0), "120"), reportedContractCandleAt(at(9, 1), "120"),
				reportedContractCandleAt(at(9, 2), "80"), reportedContractCandleAt(at(12, 0), "120")}, nil
		}).Times(2)
	statistics := contractmarketdata.NewContractPositionStatisticUseCase(
		NewContractPositionStatisticRepository(database), symbols,
		contractmarketdata.NewMockContractPositionStatisticProxy(controller), archiveWithoutStatistics(controller),
		func() time.Time { return at(12, 0) }, 1000)
	ingestion := contractkcandle.NewContractKCandleIngestionUseCase(candles, runs, symbols, venue,
		func() time.Time { return at(12, 0) }, func(time.Duration) {},
		market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
		5, 24*time.Hour, statistics, 2, "replica-under-test")

	started, startError := ingestion.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 1}, 10)
	require.NoError(t, startError)
	require.Eventually(t, func() bool {
		run, findError := ingestion.GetSymbolHistorySync(t.Context(), started.ID)

		return findError == nil && run.Status != "running"
	}, 5*time.Second, 5*time.Millisecond)

	ended, findError := ingestion.GetSymbolHistorySync(t.Context(), started.ID)
	require.NoError(t, findError)
	assert.Equal(t, "succeeded", ended.Status)
	assert.Equal(t, 2, ended.TotalChunks)
	assert.Equal(t, 2, ended.CompletedChunks)
	assert.Equal(t, 2, ended.StoredCount)
	assert.Equal(t, 1, ended.SkippedCount)
	stored, latestError := candles.FindLatest(t.Context(), "BTCUSDT", 10)
	require.NoError(t, latestError)
	require.Len(t, stored, 3)
	assert.True(t, stored[0].OpenTime.Equal(at(9, 1)))
	assert.True(t, stored[1].OpenTime.Equal(at(9, 0)))
	assert.Equal(t, "150", stored[1].Close.String(), "a held candle is left as it was")
	assert.True(t, stored[2].OpenTime.Equal(at(8, 59).AddDate(0, 0, -1)))
}

func reportedContractCandleAt(openTime time.Time, highPrice string) contractkcandle.ContractMarketKCandleVo {
	figure := decimal.NewFromInt(100)
	reportedFigure := decimal.NewNullDecimal(figure)

	return contractkcandle.ContractMarketKCandleVo{Symbol: "BTCUSDT", OpenTime: openTime,
		Open: figure, High: decimal.RequireFromString(highPrice), Low: decimal.NewFromInt(90),
		Close: decimal.NewFromInt(110), Volume: decimal.NewFromInt(11), QuoteVolume: figure,
		TakerBuyBaseVolume: decimal.NewFromInt(5), TakerBuyQuoteVolume: figure, TradeCount: 7,
		MarkOpen: reportedFigure, MarkHigh: reportedFigure, MarkLow: reportedFigure, MarkClose: reportedFigure,
		IndexOpen: reportedFigure, IndexHigh: reportedFigure, IndexLow: reportedFigure, IndexClose: reportedFigure,
		PremiumIndexOpen: reportedFigure, PremiumIndexHigh: reportedFigure,
		PremiumIndexLow: reportedFigure, PremiumIndexClose: reportedFigure}
}

func archiveWithoutStatistics(
	controller *gomock.Controller,
) *contractmarketdata.MockContractPositionStatisticArchiveProxy {
	archive := contractmarketdata.NewMockContractPositionStatisticArchiveProxy(controller)
	archive.EXPECT().FetchDailyPositionStatistics(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, false, nil).AnyTimes()

	return archive
}

// The contract twin of TestGetKCandleSeriesAgainstStorage: the storage range filter decides what a half-covered
// bucket holds.
func TestGetKCandleContractSeriesAgainstStorage(t *testing.T) {
	testCases := []struct {
		name          string
		startTime     time.Time
		expectedHours []time.Time
		expectedClose []string
	}{
		{"a range covering both candles gives each its own hour", at(9, 50),
			[]time.Time{at(9, 0), at(10, 0)}, []string{"150", "250"}},
		{"a range starting after a candle leaves that candle out of its bucket", at(9, 58),
			[]time.Time{at(10, 0)}, []string{"250"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			database := newTestDatabase(t)
			candles := NewKCandleContractRepository(database)
			for openTime, closePrice := range map[time.Time]string{at(9, 55): "150", at(10, 0): "250"} {
				_, saveError := candles.Save(t.Context(), contractCandleAt("BTCUSDT", openTime, closePrice))
				require.NoError(t, saveError)
			}
			service := contractkcandle.NewKCandleContractUseCase(
				candles, NewKCandleContractSummaryDayRepository(database), NewContractTradingSymbolRepository(database),
				func() time.Time { return at(12, 0) },
				market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
				1000, nil)

			series, seriesError := service.GetKCandleContractSeries(t.Context(), kcandle.KCandleSeriesQueryDto{
				Symbol: "BTCUSDT", StartTime: testCase.startTime, EndTime: at(10, 30), Interval: "1h"})

			require.NoError(t, seriesError)
			hours, closes := make([]time.Time, 0, 2), make([]string, 0, 2)
			for _, bucket := range series.KCandles {
				hours, closes = append(hours, bucket.OpenTime), append(closes, bucket.Close.String())
			}
			assert.Equal(t, testCase.expectedHours, hours)
			assert.Equal(t, testCase.expectedClose, closes)
		})
	}
}
