package service_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const (
	roundCandleCount = 5
	lookback         = 24 * time.Hour
)

var errSourceUnreachable = errors.New("market source unreachable")

func ingestionAt(hour int, minute int, second int) time.Time {
	return time.Date(2026, 8, 30, hour, minute, second, 0, time.UTC)
}

const contractHistoryCeilingDays = 3650

// reportedContractCandle is a proxy-reported contract candle with its mark price present.
func reportedContractCandle(openTime time.Time) vo.ContractMarketKCandleVo {
	return vo.ContractMarketKCandleVo{
		Symbol:              "BTCUSDT",
		OpenTime:            openTime,
		Open:                decimal.RequireFromString("100"),
		High:                decimal.RequireFromString("120"),
		Low:                 decimal.RequireFromString("90"),
		Close:               decimal.RequireFromString("110"),
		Volume:              decimal.RequireFromString("11"),
		QuoteVolume:         decimal.RequireFromString("1200"),
		TakerBuyBaseVolume:  decimal.RequireFromString("5"),
		TakerBuyQuoteVolume: decimal.RequireFromString("600"),
		TradeCount:          7,
		MarkOpen:            decimal.NewNullDecimal(decimal.RequireFromString("101")),
		MarkHigh:            decimal.NewNullDecimal(decimal.RequireFromString("121")),
		MarkLow:             decimal.NewNullDecimal(decimal.RequireFromString("91")),
		MarkClose:           decimal.NewNullDecimal(decimal.RequireFromString("111")),
		IndexOpen:           decimal.NewNullDecimal(decimal.RequireFromString("102")),
		IndexHigh:           decimal.NewNullDecimal(decimal.RequireFromString("122")),
		IndexLow:            decimal.NewNullDecimal(decimal.RequireFromString("92")),
		IndexClose:          decimal.NewNullDecimal(decimal.RequireFromString("112")),
		PremiumIndexOpen:    decimal.NewNullDecimal(decimal.RequireFromString("-0.0001")),
		PremiumIndexHigh:    decimal.NewNullDecimal(decimal.RequireFromString("0.0002")),
		PremiumIndexLow:     decimal.NewNullDecimal(decimal.RequireFromString("-0.0003")),
		PremiumIndexClose:   decimal.NewNullDecimal(decimal.RequireFromString("0.0001")),
	}
}

// reportedContractCandleWithoutMarkPrice is the same minute when the venue answered the traded read but not the mark price read.
func reportedContractCandleWithoutMarkPrice(openTime time.Time) vo.ContractMarketKCandleVo {
	contractCandle := reportedContractCandle(openTime)
	contractCandle.MarkOpen = decimal.NullDecimal{}
	contractCandle.MarkHigh = decimal.NullDecimal{}
	contractCandle.MarkLow = decimal.NullDecimal{}
	contractCandle.MarkClose = decimal.NullDecimal{}

	return contractCandle
}

type contractIngestionUnderTest struct {
	service                   *service.ContractKCandleIngestionService
	kCandleContractRepository *mocks.MockIKCandleContractRepository
	syncRunRepository         *mocks.MockIKCandleContractHistorySyncRunRepository
	symbolRepository          *tradingsymbol.MockContractTradingSymbolRepository
	marketDataProxy           *mocks.MockIContractMarketDataProxy
	clockProxy                *mocks.MockIClockProxy
	statisticRepository       *contractmarketdata.MockContractPositionStatisticRepository
	archiveProxy              *contractmarketdata.MockContractPositionStatisticArchiveProxy
}

// newContractIngestionUnderTest is for candle cases: the archive and statistics store hold nothing, so the statistics half stores nothing.
func newContractIngestionUnderTest(t *testing.T, currentTime time.Time) contractIngestionUnderTest {
	t.Helper()

	return newContractIngestionUnderTestAlongside(t, currentTime, 0)
}

// newContractIngestionUnderTestAlongside counts otherRunningSyncs already running whenever a sync asks for a place.
func newContractIngestionUnderTestAlongside(
	t *testing.T, currentTime time.Time, otherRunningSyncs int,
) contractIngestionUnderTest {
	t.Helper()

	return newContractIngestionUnderTestCounting(t, currentTime,
		func(context.Context) (int, error) { return otherRunningSyncs, nil })
}

func newContractIngestionUnderTestCounting(
	t *testing.T, currentTime time.Time, countRunning func(context.Context) (int, error),
) contractIngestionUnderTest {
	t.Helper()

	underTest := newContractHistorySyncUnderTestCounting(t, currentTime, countRunning)
	underTest.archiveProxy.EXPECT().
		FetchDailyPositionStatistics(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, false, nil).AnyTimes()
	underTest.statisticRepository.EXPECT().
		CountInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(0, nil).AnyTimes()

	return underTest
}

// newContractHistorySyncUnderTest is for the position statistics half: nothing is pre-expected, so each case states what the archive and store answer.
func newContractHistorySyncUnderTest(t *testing.T, currentTime time.Time) contractIngestionUnderTest {
	t.Helper()

	return newContractHistorySyncUnderTestAlongside(t, currentTime, 0)
}

func newContractHistorySyncUnderTestAlongside(
	t *testing.T, currentTime time.Time, otherRunningSyncs int,
) contractIngestionUnderTest {
	t.Helper()

	return newContractHistorySyncUnderTestCounting(t, currentTime,
		func(context.Context) (int, error) { return otherRunningSyncs, nil })
}

func newContractHistorySyncUnderTestCounting(
	t *testing.T, currentTime time.Time, countRunning func(context.Context) (int, error),
) contractIngestionUnderTest {
	t.Helper()

	mockController := gomock.NewController(t)
	kCandleContractRepository := mocks.NewMockIKCandleContractRepository(mockController)
	syncRunRepository := mocks.NewMockIKCandleContractHistorySyncRunRepository(mockController)
	syncRunRepository.EXPECT().CountRunning(gomock.Any()).DoAndReturn(countRunning).AnyTimes()
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
	marketDataProxy := mocks.NewMockIContractMarketDataProxy(mockController)
	statisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(mockController)
	archiveProxy := contractmarketdata.NewMockContractPositionStatisticArchiveProxy(mockController)
	clockProxy := mocks.NewMockIClockProxy(mockController)
	clockProxy.EXPECT().Now().Return(currentTime).AnyTimes()
	clockProxy.EXPECT().Sleep(gomock.Any()).AnyTimes()

	return contractIngestionUnderTest{
		service: service.NewContractKCandleIngestionService(
			kCandleContractRepository, syncRunRepository, symbolRepository,
			marketDataProxy, clockProxy,
			market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
			roundCandleCount, lookback,
			contractmarketdata.NewContractPositionStatisticService(
				statisticRepository, symbolRepository,
				contractmarketdata.NewMockContractPositionStatisticProxy(mockController),
				archiveProxy, clockProxy.Now, 1000), 2, "replica-under-test"),
		kCandleContractRepository: kCandleContractRepository,
		syncRunRepository:         syncRunRepository,
		symbolRepository:          symbolRepository,
		marketDataProxy:           marketDataProxy,
		clockProxy:                clockProxy,
		statisticRepository:       statisticRepository,
		archiveProxy:              archiveProxy,
	}
}

func (underTest contractIngestionUnderTest) watching(symbols ...string) {
	watchedSymbols := make([]tradingsymbol.ContractTradingSymbol, 0, len(symbols))
	for _, symbol := range symbols {
		watchedSymbols = append(watchedSymbols,
			tradingsymbol.ContractTradingSymbol{Symbol: symbol, IsWatched: true})
	}

	underTest.symbolRepository.EXPECT().
		FindWatched(gomock.Any()).Return(watchedSymbols, nil).AnyTimes()
}

func (underTest contractIngestionUnderTest) registered(symbol string) {
	underTest.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), symbol).Return(
		tradingsymbol.ContractTradingSymbol{Symbol: symbol, IsWatched: true}, true, nil).AnyTimes()
}

func (underTest contractIngestionUnderTest) storingEveryCandle() {
	underTest.kCandleContractRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		Return(entities.KCandleContract{}, nil).AnyTimes()
}

func TestContractRoundStoresTheCandlesTheVenueAnsweredWith(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).Return(
		[]vo.ContractMarketKCandleVo{
			reportedContractCandle(ingestionAt(9, 4, 0)),
			reportedContractCandle(ingestionAt(9, 5, 0)),
			reportedContractCandle(ingestionAt(9, 6, 0)),
		}, nil)
	underTest.kCandleContractRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		Return(entities.KCandleContract{}, nil).Times(3)

	report, runError := underTest.service.RunScheduledRound(t.Context())

	require.NoError(t, runError)
	require.Len(t, report.SymbolReports, 1)
	assert.Equal(t, "BTCUSDT", report.SymbolReports[0].Symbol)
	assert.Equal(t, 3, report.SymbolReports[0].StoredCount)
	assert.Equal(t, 0, report.SymbolReports[0].SkippedCount)
}

func TestContractRoundSkipsTheMinuteWhoseMarkPriceNeverArrived(t *testing.T) {
	// A contract candle without its mark price breaks a rule like any other: skipped, named, and the rest stored.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).Return(
		[]vo.ContractMarketKCandleVo{
			reportedContractCandle(ingestionAt(9, 5, 0)),
			reportedContractCandleWithoutMarkPrice(ingestionAt(9, 6, 0)),
		}, nil)
	underTest.kCandleContractRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		Return(entities.KCandleContract{}, nil).Times(1)

	report, runError := underTest.service.RunScheduledRound(t.Context())

	require.NoError(t, runError)
	require.Len(t, report.SymbolReports, 1)
	assert.Equal(t, 1, report.SymbolReports[0].StoredCount)
	assert.Equal(t, 1, report.SymbolReports[0].SkippedCount)
	require.Len(t, report.SymbolReports[0].SkippedKCandles, 1)
	assert.Equal(t, ingestionAt(9, 6, 0), report.SymbolReports[0].SkippedKCandles[0].OpenTime)
	assert.Contains(t, report.SymbolReports[0].SkippedKCandles[0].Reason, "標記價格不得留白")
}

func TestContractRoundSkipsTheMinuteWhosePremiumIndexNeverArrived(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")
	withoutPremiumIndex := reportedContractCandle(ingestionAt(9, 6, 0))
	withoutPremiumIndex.PremiumIndexOpen = decimal.NullDecimal{}
	withoutPremiumIndex.PremiumIndexHigh = decimal.NullDecimal{}
	withoutPremiumIndex.PremiumIndexLow = decimal.NullDecimal{}
	withoutPremiumIndex.PremiumIndexClose = decimal.NullDecimal{}
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).Return(
		[]vo.ContractMarketKCandleVo{reportedContractCandle(ingestionAt(9, 5, 0)), withoutPremiumIndex}, nil)
	underTest.kCandleContractRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		Return(entities.KCandleContract{}, nil).Times(1)

	report, runError := underTest.service.RunScheduledRound(t.Context())

	require.NoError(t, runError)
	require.Len(t, report.SymbolReports, 1)
	assert.Equal(t, 1, report.SymbolReports[0].StoredCount)
	require.Len(t, report.SymbolReports[0].SkippedKCandles, 1)
	assert.Equal(t, ingestionAt(9, 6, 0), report.SymbolReports[0].SkippedKCandles[0].OpenTime)
	assert.Contains(t, report.SymbolReports[0].SkippedKCandles[0].Reason, "溢價指數必填")
}

func TestContractRoundStoresNothingWhenTheVenueWillNotAnswer(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
		Return(nil, errSourceUnreachable)

	report, runError := underTest.service.RunScheduledRound(t.Context())

	require.NoError(t, runError)
	require.Len(t, report.SymbolReports, 1)
	assert.Equal(t, 0, report.SymbolReports[0].StoredCount)
	assert.Contains(t, report.SymbolReports[0].FetchFailureReason, "market source unreachable")
}

func TestContractRoundDoesNotStoreTheMinuteStillRunning(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).Return(
		[]vo.ContractMarketKCandleVo{
			reportedContractCandle(ingestionAt(9, 6, 0)),
			reportedContractCandle(ingestionAt(9, 7, 0)),
		}, nil)

	storedOpenTimes := make([]time.Time, 0)
	underTest.kCandleContractRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, storedCandle entities.KCandleContract,
		) (entities.KCandleContract, error) {
			storedOpenTimes = append(storedOpenTimes, storedCandle.OpenTime)

			return storedCandle, nil
		}).AnyTimes()

	report, runError := underTest.service.RunScheduledRound(t.Context())

	require.NoError(t, runError)
	assert.Equal(t, 1, report.SymbolReports[0].StoredCount)
	assert.Equal(t, []time.Time{ingestionAt(9, 6, 0)}, storedOpenTimes)
}

func TestContractRoundKeepsFetchingThroughTheNightAndNeverPresumesAHoliday(t *testing.T) {
	// A perpetual contract has no day off, so an empty hour is just quiet and the next round asks again.
	underTest := newContractIngestionUnderTest(t, ingestionAt(3, 7, 30))
	underTest.watching("BTCUSDT")
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
		Return([]vo.ContractMarketKCandleVo{}, nil).Times(2)

	firstReport, firstError := underTest.service.RunScheduledRound(t.Context())
	secondReport, secondError := underTest.service.RunScheduledRound(t.Context())

	require.NoError(t, firstError)
	require.NoError(t, secondError)
	assert.Equal(t, 0, firstReport.SymbolReports[0].StoredCount)
	assert.Equal(t, 0, secondReport.SymbolReports[0].StoredCount)
	assert.Empty(t, secondReport.SymbolReports[0].FetchFailureReason)
}

func TestContractRoundLeavesOneContractsFailureToItself(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT", "ETHUSDT")
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, window market.KCandleFetchWindowVo,
		) ([]vo.ContractMarketKCandleVo, error) {
			if window.Symbol == "BTCUSDT" {
				return nil, errSourceUnreachable
			}
			healthyCandle := reportedContractCandle(ingestionAt(9, 6, 0))
			healthyCandle.Symbol = window.Symbol

			return []vo.ContractMarketKCandleVo{healthyCandle}, nil
		}).AnyTimes()
	underTest.storingEveryCandle()

	report, runError := underTest.service.RunScheduledRound(t.Context())

	require.NoError(t, runError)
	require.Len(t, report.SymbolReports, 2)
	reportBySymbol := make(map[string]kcandle.KCandleSymbolIngestionReportDto, 2)
	for _, symbolReport := range report.SymbolReports {
		reportBySymbol[symbolReport.Symbol] = symbolReport
	}
	assert.NotEmpty(t, reportBySymbol["BTCUSDT"].FetchFailureReason)
	assert.Equal(t, 1, reportBySymbol["ETHUSDT"].StoredCount)
}

func TestContractBackfillResumesAfterTheNewestStoredCandle(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")
	underTest.kCandleContractRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).Return(
		[]entities.KCandleContract{{Symbol: "BTCUSDT", OpenTime: ingestionAt(9, 0, 0)}}, nil)

	askedWindow := market.KCandleFetchWindowVo{}
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, window market.KCandleFetchWindowVo,
		) ([]vo.ContractMarketKCandleVo, error) {
			askedWindow = window

			return []vo.ContractMarketKCandleVo{}, nil
		})

	_, runError := underTest.service.RunBackfill(t.Context())

	require.NoError(t, runError)
	assert.Equal(t, ingestionAt(9, 1, 0), askedWindow.StartTime)
	assert.Equal(t, ingestionAt(9, 6, 0), askedWindow.EndTime)
}

func TestContractBackfillForOneContractRefusesAnUnregisteredName(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(
		tradingsymbol.ContractTradingSymbol{}, false, nil)

	_, catchUpError := underTest.service.RunBackfillFor(t.Context(), "BTCUSDT")

	assert.ErrorIs(t, catchUpError, tradingsymbol.ErrTradingSymbolNotRegistered)
}

func TestContractBackfillForOneContractRefusesABlankName(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))

	_, catchUpError := underTest.service.RunBackfillFor(t.Context(), "   ")

	assert.ErrorIs(t, catchUpError, tradingsymbol.ErrTradingSymbolNamed)
}

// contractHistorySyncRuns collects every run write so a case can wait for the run to close rather than guess how long it takes.
type contractHistorySyncRuns struct {
	ended chan entities.KCandleContractHistorySyncRun
	// started is the first write, made before any fetching.
	started chan entities.KCandleContractHistorySyncRun
}

func (runs *contractHistorySyncRuns) record(
	syncRun entities.KCandleContractHistorySyncRun,
) (entities.KCandleContractHistorySyncRun, error) {
	if syncRun.ID == 0 {
		syncRun.ID = 1
		select {
		case runs.started <- syncRun:
		default:
		}
	}
	if syncRun.FinishedAt != nil {
		select {
		case runs.ended <- syncRun:
		default:
		}
	}

	return syncRun, nil
}

func (runs *contractHistorySyncRuns) awaitEnding(t *testing.T) entities.KCandleContractHistorySyncRun {
	t.Helper()

	select {
	case endedRun := <-runs.ended:
		return endedRun
	case <-time.After(5 * time.Second):
		t.Fatal("合約歷史同步沒有收尾")

		return entities.KCandleContractHistorySyncRun{}
	}
}

func (underTest contractIngestionUnderTest) recordsEveryContractSyncRun() *contractHistorySyncRuns {
	runs := &contractHistorySyncRuns{
		ended: make(chan entities.KCandleContractHistorySyncRun, 1), started: make(chan entities.KCandleContractHistorySyncRun, 1),
	}
	underTest.syncRunRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, syncRun entities.KCandleContractHistorySyncRun,
		) (entities.KCandleContractHistorySyncRun, error) {
			return runs.record(syncRun)
		}).AnyTimes()

	return runs
}

func TestContractHistorySyncAnswersBeforeItHasFetchedAnything(t *testing.T) {
	// Each minute costs two venue requests, so the run is returned before fetching.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.kCandleContractRepository.EXPECT().
		CountInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(0, nil).AnyTimes()

	letGo := make(chan struct{})
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, _ market.KCandleFetchWindowVo,
		) ([]vo.ContractMarketKCandleVo, error) {
			<-letGo

			return []vo.ContractMarketKCandleVo{}, nil
		}).AnyTimes()
	underTest.kCandleContractRepository.EXPECT().
		SaveAllIfAbsent(gomock.Any(), gomock.Any()).Return(0, nil).AnyTimes()

	startedRun, startError := underTest.service.StartHistorySyncFor(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, startError)
	assert.NotZero(t, startedRun.ID)
	assert.Equal(t, string(kcandle.KCandleHistorySyncRunning), startedRun.Status)
	// Named for this replica, so only this replica vanishing marks the run interrupted.
	assert.Equal(t, "replica-under-test", (<-runs.started).ReplicaName)
	close(letGo)
	runs.awaitEnding(t)
}

func TestContractHistorySyncDoesNotAskAboutADayItAlreadyHoldsWhole(t *testing.T) {
	// Stored contract candles are always complete, so a count proves both halves of every minute are held.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.kCandleContractRepository.EXPECT().
		CountInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(100000, nil).AnyTimes()
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).Times(0)

	_, startError := underTest.service.StartHistorySyncFor(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, startError)
	endedRun := runs.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), endedRun.Status)
	assert.Equal(t, 0, endedRun.StoredCount)
}

func TestContractHistorySyncAsksAgainAboutADayItOnlyHoldsHalfOf(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.kCandleContractRepository.EXPECT().
		CountInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(1, nil).AnyTimes()
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).Return(
		[]vo.ContractMarketKCandleVo{reportedContractCandle(ingestionAt(9, 5, 0))}, nil).AnyTimes()
	underTest.kCandleContractRepository.EXPECT().
		SaveAllIfAbsent(gomock.Any(), gomock.Any()).Return(1, nil).AnyTimes()

	_, startError := underTest.service.StartHistorySyncFor(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, startError)
	endedRun := runs.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), endedRun.Status)
	assert.Positive(t, endedRun.StoredCount)
}

func TestContractHistorySyncSucceedsWhenTheContractDidNotYetExist(t *testing.T) {
	// An empty venue answer is something the run found out, not a failure.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.kCandleContractRepository.EXPECT().
		CountInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(0, nil).AnyTimes()
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
		Return([]vo.ContractMarketKCandleVo{}, nil).AnyTimes()
	underTest.kCandleContractRepository.EXPECT().
		SaveAllIfAbsent(gomock.Any(), gomock.Any()).Return(0, nil).AnyTimes()

	_, startError := underTest.service.StartHistorySyncFor(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, startError)
	endedRun := runs.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), endedRun.Status)
	assert.Equal(t, 0, endedRun.StoredCount)
	assert.Empty(t, endedRun.FailureReason)
}

func TestContractHistorySyncWritesWhatTheVenueRefusedWithoutFailingTheRun(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.kCandleContractRepository.EXPECT().
		CountInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(0, nil).AnyTimes()
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
		Return(nil, errSourceUnreachable).AnyTimes()

	_, startError := underTest.service.StartHistorySyncFor(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, startError)
	endedRun := runs.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), endedRun.Status)
	assert.Contains(t, endedRun.FetchFailureReason, "market source unreachable")
	assert.Empty(t, endedRun.FailureReason)
}

func TestContractHistorySyncFailsTheRunWhenStorageBreaks(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.kCandleContractRepository.EXPECT().
		CountInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(0, errSourceUnreachable).AnyTimes()

	_, startError := underTest.service.StartHistorySyncFor(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, startError)
	endedRun := runs.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncFailed), endedRun.Status)
	assert.NotEmpty(t, endedRun.FailureReason)
}

func TestContractHistorySyncRefusesALookbackThatIsNotAStretch(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))

	_, zeroError := underTest.service.StartHistorySyncFor(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 0},
		contractHistoryCeilingDays)
	_, overCeilingError := underTest.service.StartHistorySyncFor(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 99999},
		contractHistoryCeilingDays)

	assert.ErrorIs(t, zeroError, kcandle.ErrKCandleHistoryLookback)
	assert.ErrorIs(t, overCeilingError, kcandle.ErrKCandleHistoryLookback)
	assert.Contains(t, overCeilingError.Error(), "3650")
}

func TestContractHistorySyncRefusesASecondRunOnTheSameContract(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	underTest.syncRunRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(
		entities.KCandleContractHistorySyncRun{},
		kcandle.KCandleHistorySyncInProgress("BTCUSDT"))

	_, startError := underTest.service.StartHistorySyncFor(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	assert.ErrorIs(t, startError, kcandle.ErrKCandleHistorySyncInProgress)
}

func TestContractHistorySyncRunIsReadableByItsNumber(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.syncRunRepository.EXPECT().FindOne(gomock.Any(), uint(7)).Return(
		entities.KCandleContractHistorySyncRun{
			ID: 7, Symbol: "BTCUSDT", Status: string(kcandle.KCandleHistorySyncRunning),
			StartedAt: ingestionAt(9, 0, 0),
		}, true, nil)
	underTest.syncRunRepository.EXPECT().FindOne(gomock.Any(), uint(8)).Return(
		entities.KCandleContractHistorySyncRun{}, false, nil)

	foundRun, foundError := underTest.service.GetHistorySyncRun(t.Context(), 7)
	_, missingError := underTest.service.GetHistorySyncRun(t.Context(), 8)

	require.NoError(t, foundError)
	assert.Equal(t, uint(7), foundRun.ID)
	assert.Equal(t, string(kcandle.KCandleHistorySyncRunning), foundRun.Status)
	assert.ErrorIs(t, missingError, kcandle.ErrKCandleHistorySyncRunNotFound)
}

func TestContractHistorySyncSweepsTheRunsARestartCutOff(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.syncRunRepository.EXPECT().
		FailRunningOutside(gomock.Any(), []string{"replica-b"}, "interrupted by restart", ingestionAt(9, 7, 30)).
		Return(2, nil)

	sweptCount, sweepError := underTest.service.FailInterruptedHistorySyncs(t.Context(), []string{"replica-b"})

	require.NoError(t, sweepError)
	assert.Equal(t, 2, sweptCount)
}

func TestContractRoundRefusesRulesItCannotSettle(t *testing.T) {
	// Unworkable rules are refused before any watchlist read or source call.
	mockController := gomock.NewController(t)
	clockProxy := mocks.NewMockIClockProxy(mockController)
	clockProxy.EXPECT().Now().Return(ingestionAt(9, 7, 30)).AnyTimes()
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
	symbolRepository.EXPECT().FindWatched(gomock.Any()).Times(0)
	brokenService := service.NewContractKCandleIngestionService(
		mocks.NewMockIKCandleContractRepository(mockController),
		mocks.NewMockIKCandleContractHistorySyncRunRepository(mockController),
		symbolRepository,
		mocks.NewMockIContractMarketDataProxy(mockController),
		clockProxy,
		market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
		0, lookback, nil, 2, "replica-under-test")

	_, roundError := brokenService.RunScheduledRound(t.Context())
	_, backfillError := brokenService.RunBackfill(t.Context())
	_, catchUpError := brokenService.RunBackfillFor(t.Context(), "BTCUSDT")

	assert.Error(t, roundError)
	assert.Error(t, backfillError)
	assert.Error(t, catchUpError)
}

func TestContractRoundReportsAWatchlistItCannotRead(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.symbolRepository.EXPECT().FindWatched(gomock.Any()).
		Return(nil, errSourceUnreachable).Times(2)

	_, roundError := underTest.service.RunScheduledRound(t.Context())
	_, backfillError := underTest.service.RunBackfill(t.Context())

	assert.ErrorIs(t, roundError, errSourceUnreachable)
	assert.ErrorIs(t, backfillError, errSourceUnreachable)
}

func TestContractBackfillReportsStorageItCannotReadTheGapFrom(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")
	underTest.kCandleContractRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
		Return(nil, errSourceUnreachable)
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).Times(0)

	report, runError := underTest.service.RunBackfill(t.Context())

	require.NoError(t, runError)
	assert.Contains(t, report.SymbolReports[0].FetchFailureReason, "market source unreachable")
}

func TestContractBackfillAsksForNothingWhenTheGapIsAlreadyClosed(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")
	underTest.kCandleContractRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).Return(
		[]entities.KCandleContract{{Symbol: "BTCUSDT", OpenTime: ingestionAt(9, 6, 0)}}, nil)
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).Times(0)

	report, runError := underTest.service.RunBackfill(t.Context())

	require.NoError(t, runError)
	assert.Equal(t, 0, report.SymbolReports[0].StoredCount)
	assert.Empty(t, report.SymbolReports[0].FetchFailureReason)
}

func TestContractRoundNotesACandleStorageWouldNotTake(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).Return(
		[]vo.ContractMarketKCandleVo{reportedContractCandle(ingestionAt(9, 6, 0))}, nil)
	underTest.kCandleContractRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		Return(entities.KCandleContract{}, errSourceUnreachable)

	report, runError := underTest.service.RunScheduledRound(t.Context())

	require.NoError(t, runError)
	assert.Equal(t, 0, report.SymbolReports[0].StoredCount)
	assert.Equal(t, 1, report.SymbolReports[0].SkippedCount)
}

func TestContractRoundStopsNamingSkippedCandlesOnceThereAreTooMany(t *testing.T) {
	// The count keeps growing after the list is capped, so a rubbish-answering venue cannot bloat the report.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")

	brokenCandles := make([]vo.ContractMarketKCandleVo, 0, 250)
	for minute := range 250 {
		brokenCandles = append(brokenCandles, reportedContractCandleWithoutMarkPrice(
			ingestionAt(0, 0, 0).Add(time.Duration(minute)*time.Minute)))
	}
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
		Return(brokenCandles, nil)

	report, runError := underTest.service.RunScheduledRound(t.Context())

	require.NoError(t, runError)
	symbolReport := report.SymbolReports[0]
	assert.Equal(t, 250, symbolReport.SkippedCount)
	assert.Len(t, symbolReport.SkippedKCandles, 200)
	assert.True(t, symbolReport.SkippedKCandlesTruncated)
}

func TestContractHistorySyncFailsTheRunWhenStoringABatchBreaks(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.kCandleContractRepository.EXPECT().
		CountInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(0, nil).AnyTimes()
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).Return(
		[]vo.ContractMarketKCandleVo{reportedContractCandle(ingestionAt(9, 5, 0))}, nil).AnyTimes()
	underTest.kCandleContractRepository.EXPECT().
		SaveAllIfAbsent(gomock.Any(), gomock.Any()).Return(0, errSourceUnreachable).AnyTimes()

	_, startError := underTest.service.StartHistorySyncFor(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, startError)
	endedRun := runs.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncFailed), endedRun.Status)
}

func TestContractHistorySyncReportsAContractItCannotLookUp(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(
		tradingsymbol.ContractTradingSymbol{}, false, errSourceUnreachable)

	_, startError := underTest.service.StartHistorySyncFor(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	assert.ErrorIs(t, startError, errSourceUnreachable)
}

func TestContractHistorySyncKeepsTryingToCloseOffARunStorageKeepsRefusing(t *testing.T) {
	// A lost closing write leaves the row running for the process's lifetime, so it is retried where progress writes are not.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	underTest.kCandleContractRepository.EXPECT().
		CountInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(100000, nil).AnyTimes()

	closingAttempts := make(chan struct{}, 8)
	underTest.syncRunRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, syncRun entities.KCandleContractHistorySyncRun,
		) (entities.KCandleContractHistorySyncRun, error) {
			if syncRun.ID == 0 {
				syncRun.ID = 1

				return syncRun, nil
			}
			if syncRun.FinishedAt != nil {
				select {
				case closingAttempts <- struct{}{}:
				default:
				}
			}

			return entities.KCandleContractHistorySyncRun{}, errSourceUnreachable
		}).AnyTimes()

	_, startError := underTest.service.StartHistorySyncFor(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, startError)
	for range 3 {
		select {
		case <-closingAttempts:
		case <-time.After(5 * time.Second):
			t.Fatal("收尾的寫入沒有重試到約定的次數")
		}
	}
}

func TestContractHistorySyncClosesTheRunOffWhenTheWalkBreaksDown(t *testing.T) {
	// An unrecovered panic here would crash the process, so the run is closed as failed rather than left running until restart.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.kCandleContractRepository.EXPECT().
		CountInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ string, _ time.Time, _ time.Time) (int, error) {
			panic("storage went away mid-walk")
		}).AnyTimes()

	_, startError := underTest.service.StartHistorySyncFor(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, startError)
	endedRun := runs.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncFailed), endedRun.Status)
	assert.Contains(t, endedRun.FailureReason, "broke down")
}

func TestContractHistorySyncAsksForTheWholeStretchTheCallerNamedOneDayAtATime(t *testing.T) {
	// The day-sized pieces must exactly span the requested stretch with no gap, starting from the lookback rather than the stored data like a backfill.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.kCandleContractRepository.EXPECT().
		CountInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(0, nil).AnyTimes()
	underTest.kCandleContractRepository.EXPECT().
		SaveAllIfAbsent(gomock.Any(), gomock.Any()).Return(1, nil).AnyTimes()

	askedWindows := make([]market.KCandleFetchWindowVo, 0)
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, window market.KCandleFetchWindowVo,
		) ([]vo.ContractMarketKCandleVo, error) {
			askedWindows = append(askedWindows, window)

			return []vo.ContractMarketKCandleVo{reportedContractCandle(ingestionAt(9, 5, 0))}, nil
		}).AnyTimes()

	_, startError := underTest.service.StartHistorySyncFor(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, startError)
	runs.awaitEnding(t)
	require.NotEmpty(t, askedWindows)
	// Two days back from 2026-08-30 09:07, rounded down to a bucket edge.
	assert.Equal(t, time.Date(2026, 8, 28, 0, 0, 0, 0, time.UTC), askedWindows[0].StartTime)
	assert.Equal(t, ingestionAt(9, 6, 0), askedWindows[len(askedWindows)-1].EndTime)
	for index := 1; index < len(askedWindows); index++ {
		assert.Equal(t,
			askedWindows[index-1].EndTime.Add(time.Minute),
			askedWindows[index].StartTime,
			"一段接一段之間不可以漏掉任何一分鐘")
	}
	assert.Equal(t, "BTCUSDT", askedWindows[0].Symbol)
}

func TestContractHistorySyncStoresNothingForAStretchWithNoMarkPriceAtAll(t *testing.T) {
	// Mark price history starts later than candle history, so the oldest months are unstorable and reported as skipped, not as a failure.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.kCandleContractRepository.EXPECT().
		CountInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(0, nil).AnyTimes()
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).Return(
		[]vo.ContractMarketKCandleVo{
			reportedContractCandleWithoutMarkPrice(ingestionAt(9, 4, 0)),
			reportedContractCandleWithoutMarkPrice(ingestionAt(9, 5, 0)),
		}, nil).AnyTimes()
	// Nothing survives judgement, so every batch handed to storage is empty.
	underTest.kCandleContractRepository.EXPECT().
		SaveAllIfAbsent(gomock.Any(), gomock.Len(0)).Return(0, nil).AnyTimes()

	_, startError := underTest.service.StartHistorySyncFor(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, startError)
	endedRun := runs.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), endedRun.Status)
	assert.Equal(t, 0, endedRun.StoredCount)
	assert.Positive(t, endedRun.SkippedCount)
	assert.Empty(t, endedRun.FailureReason)
}

func TestContractHistorySyncLeavesOldCandlesAsTheyWereWhenTheVenueNoLongerHasTheirIndexPrice(t *testing.T) {
	// A day held only as pre-index-price candles is re-asked, but the venue lacks that index price, so nothing that could change them is stored and the run reports the skips.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.kCandleContractRepository.EXPECT().
		CountInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(0, nil).AnyTimes()
	withoutIndexPrice := reportedContractCandle(ingestionAt(9, 4, 0))
	withoutIndexPrice.IndexOpen = decimal.NullDecimal{}
	withoutIndexPrice.IndexHigh = decimal.NullDecimal{}
	withoutIndexPrice.IndexLow = decimal.NullDecimal{}
	withoutIndexPrice.IndexClose = decimal.NullDecimal{}
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
		Return([]vo.ContractMarketKCandleVo{withoutIndexPrice}, nil).AnyTimes()
	underTest.kCandleContractRepository.EXPECT().
		SaveAllIfAbsent(gomock.Any(), gomock.Len(0)).Return(0, nil).AnyTimes()

	_, startError := underTest.service.StartHistorySyncFor(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 1},
		contractHistoryCeilingDays)

	require.NoError(t, startError)
	endedRun := runs.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), endedRun.Status)
	assert.Equal(t, 0, endedRun.StoredCount)
	assert.Positive(t, endedRun.SkippedCount)
}

func TestContractRoundDoesNotReachBackToAnOldCandleBeforeItsRecentMinutes(t *testing.T) {
	// A pre-index-price candle older than the round's re-fetched minutes is outside every round query, so it keeps lacking the new lines.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")
	oldCandleOpenTime := ingestionAt(8, 0, 0)
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, window market.KCandleFetchWindowVo) ([]vo.ContractMarketKCandleVo, error) {
			assert.True(t, window.StartTime.After(oldCandleOpenTime),
				"每分鐘那一輪只重抓最近幾分鐘，不該問到更早的舊 K 線")

			return []vo.ContractMarketKCandleVo{reportedContractCandle(ingestionAt(9, 6, 0))}, nil
		})
	underTest.kCandleContractRepository.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, candle entities.KCandleContract) (entities.KCandleContract, error) {
			assert.NotEqual(t, oldCandleOpenTime, candle.OpenTime)

			return candle, nil
		})

	report, runError := underTest.service.RunScheduledRound(t.Context())

	require.NoError(t, runError)
	assert.Equal(t, 1, report.SymbolReports[0].StoredCount)
}

func TestContractHistorySyncStartsWhileAPlaceIsFree(t *testing.T) {
	testCases := []struct {
		name              string
		otherRunningSyncs int
	}{
		{name: "nothing else is running", otherRunningSyncs: 0},
		{name: "the last place is free", otherRunningSyncs: 1},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newContractIngestionUnderTestAlongside(
				t, ingestionAt(9, 7, 30), testCase.otherRunningSyncs)
			underTest.registered("ETHUSDT")
			runs := underTest.recordsEveryContractSyncRun()
			underTest.kCandleContractRepository.EXPECT().
				CountInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				Return(0, nil).AnyTimes()
			underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
				Return([]vo.ContractMarketKCandleVo{}, nil).AnyTimes()
			underTest.kCandleContractRepository.EXPECT().
				SaveAllIfAbsent(gomock.Any(), gomock.Any()).Return(0, nil).AnyTimes()

			startedRun, startError := underTest.service.StartHistorySyncFor(
				t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "ETHUSDT", LookbackDays: 2},
				contractHistoryCeilingDays)

			require.NoError(t, startError)
			assert.Equal(t, string(kcandle.KCandleHistorySyncRunning), startedRun.Status)
			runs.awaitEnding(t)
		})
	}
}

func TestContractHistorySyncIsRefusedWhileEveryPlaceIsTaken(t *testing.T) {
	underTest := newContractIngestionUnderTestAlongside(t, ingestionAt(9, 7, 30), 2)
	underTest.registered("ETHUSDT")
	underTest.syncRunRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).Times(0)

	_, startError := underTest.service.StartHistorySyncFor(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "ETHUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.ErrorIs(t, startError, kcandle.ErrKCandleHistorySyncCapacityReached)
	assert.Contains(t, startError.Error(), "同時最多 2 趟")
}

func TestContractHistorySyncStartsNothingWhenTheRunningSyncsCannotBeCounted(t *testing.T) {
	mockController := gomock.NewController(t)
	syncRunRepository := mocks.NewMockIKCandleContractHistorySyncRunRepository(mockController)
	syncRunRepository.EXPECT().CountRunning(gomock.Any()).Return(0, errors.New("storage unavailable"))
	syncRunRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
	symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "ETHUSDT").Return(
		tradingsymbol.ContractTradingSymbol{Symbol: "ETHUSDT", IsWatched: true}, true, nil)
	clockProxy := mocks.NewMockIClockProxy(mockController)
	clockProxy.EXPECT().Now().Return(ingestionAt(9, 7, 30)).AnyTimes()
	ingestionService := service.NewContractKCandleIngestionService(
		mocks.NewMockIKCandleContractRepository(mockController), syncRunRepository, symbolRepository,
		mocks.NewMockIContractMarketDataProxy(mockController), clockProxy,
		market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
		roundCandleCount, lookback, nil, 2, "replica-under-test")

	_, startError := ingestionService.StartHistorySyncFor(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "ETHUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.ErrorContains(t, startError, "storage unavailable")
	assert.NotErrorIs(t, startError, kcandle.ErrKCandleHistorySyncCapacityReached)
}

func TestContractHistorySyncLetsOnlyOneOfTwoSimultaneousStartsTakeTheLastPlace(t *testing.T) {
	// One sync already runs; each recorded start takes another place.
	var placesMutex sync.Mutex
	runningSyncs := 1
	underTest := newContractIngestionUnderTestCounting(t, ingestionAt(9, 7, 30),
		func(context.Context) (int, error) {
			placesMutex.Lock()
			counted := runningSyncs
			placesMutex.Unlock()
			// Widens the gap between counting and recording so an unguarded pair would both slip in.
			time.Sleep(20 * time.Millisecond)

			return counted, nil
		})
	underTest.registered("ETHUSDT")
	underTest.registered("SOLUSDT")
	underTest.kCandleContractRepository.EXPECT().
		CountInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(100000, nil).AnyTimes()
	admittedRunEnded := make(chan struct{}, 1)
	underTest.syncRunRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, syncRun entities.KCandleContractHistorySyncRun,
		) (entities.KCandleContractHistorySyncRun, error) {
			if syncRun.ID == 0 {
				placesMutex.Lock()
				runningSyncs++
				placesMutex.Unlock()
				syncRun.ID = 1
			}
			if kcandle.NewKCandleHistorySyncRunStatusVo(syncRun.Status) != kcandle.KCandleHistorySyncRunning {
				admittedRunEnded <- struct{}{}
			}

			return syncRun, nil
		}).AnyTimes()

	startErrors := make([]error, 2)
	var waitGroup sync.WaitGroup
	for index, symbol := range []string{"ETHUSDT", "SOLUSDT"} {
		waitGroup.Go(func() {
			_, startErrors[index] = underTest.service.StartHistorySyncFor(
				t.Context(), kcandle.KCandleHistorySyncDto{Symbol: symbol, LookbackDays: 2},
				contractHistoryCeilingDays)
		})
	}
	waitGroup.Wait()

	admitted, refused := 0, 0
	for _, startError := range startErrors {
		if startError == nil {
			admitted++
		}
		if errors.Is(startError, kcandle.ErrKCandleHistorySyncCapacityReached) {
			refused++
		}
	}
	assert.Equal(t, 1, admitted)
	assert.Equal(t, 1, refused)
	select {
	case <-admittedRunEnded:
	case <-time.After(5 * time.Second):
		t.Fatal("合約歷史同步沒有收尾")
	}
}
