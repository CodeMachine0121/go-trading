package contractkcandle

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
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
func reportedContractCandle(openTime time.Time) ContractMarketKCandleVo {
	return ContractMarketKCandleVo{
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

// reportedContractCandleWithoutMarkPrice is the same minute when the venue answered the traded read but not the mark
// price read.
func reportedContractCandleWithoutMarkPrice(openTime time.Time) ContractMarketKCandleVo {
	contractCandle := reportedContractCandle(openTime)
	contractCandle.MarkOpen = decimal.NullDecimal{}
	contractCandle.MarkHigh = decimal.NullDecimal{}
	contractCandle.MarkLow = decimal.NullDecimal{}
	contractCandle.MarkClose = decimal.NullDecimal{}

	return contractCandle
}

type contractIngestionUnderTest struct {
	useCase                   *ContractKCandleIngestionUseCase
	contractKCandleRepository *MockContractKCandleRepository
	syncRunRepository         *MockContractKCandleHistorySyncRunRepository
	symbolRepository          *tradingsymbol.MockContractTradingSymbolRepository
	marketDataProxy           *MockContractMarketDataProxy
	statisticRepository       *contractmarketdata.MockContractPositionStatisticRepository
	archiveProxy              *contractmarketdata.MockContractPositionStatisticArchiveProxy
	// waits are the back-offs asked for, which nothing sits out.
	waits *[]time.Duration
}

// newContractIngestionUnderTest is for candle cases: the archive and statistics store hold nothing, so the statistics
// half stores nothing.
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
		FetchDailyPositionStatistics(mock.Anything, mock.Anything, mock.Anything).
		Return(nil, false, nil).Maybe()
	underTest.statisticRepository.EXPECT().
		CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(0, nil).Maybe()

	return underTest
}

// newContractHistorySyncUnderTest is for the position statistics half: nothing is pre-expected, so each case states
// what the archive and store answer.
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

	contractKCandleRepository := NewMockContractKCandleRepository(t)
	syncRunRepository := NewMockContractKCandleHistorySyncRunRepository(t)
	syncRunRepository.EXPECT().CountRunning(mock.Anything).RunAndReturn(countRunning).Maybe()
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(t)
	marketDataProxy := NewMockContractMarketDataProxy(t)
	statisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(t)
	archiveProxy := contractmarketdata.NewMockContractPositionStatisticArchiveProxy(t)
	now := func() time.Time { return currentTime }
	waits := &[]time.Duration{}
	sleep := func(wait time.Duration) { *waits = append(*waits, wait) }

	return contractIngestionUnderTest{
		useCase: NewContractKCandleIngestionUseCase(
			contractKCandleRepository, syncRunRepository, symbolRepository,
			marketDataProxy, now, sleep,
			market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
			roundCandleCount, lookback,
			contractmarketdata.NewContractPositionStatisticUseCase(
				statisticRepository, symbolRepository,
				contractmarketdata.NewMockContractPositionStatisticProxy(t),
				archiveProxy, now, 1000), 2, "replica-under-test"),
		contractKCandleRepository: contractKCandleRepository,
		syncRunRepository:         syncRunRepository,
		symbolRepository:          symbolRepository,
		marketDataProxy:           marketDataProxy,
		statisticRepository:       statisticRepository,
		archiveProxy:              archiveProxy,
		waits:                     waits,
	}
}

func (c contractIngestionUnderTest) watching(symbols ...string) {
	watchedSymbols := make([]tradingsymbol.ContractTradingSymbol, 0, len(symbols))
	for _, symbol := range symbols {
		watchedSymbols = append(watchedSymbols,
			tradingsymbol.ContractTradingSymbol{Symbol: symbol, IsWatched: true})
	}

	c.symbolRepository.EXPECT().
		ListWatched(mock.Anything).Return(watchedSymbols, nil).Maybe()
}

func (c contractIngestionUnderTest) registered(symbol string) {
	c.symbolRepository.EXPECT().FindBySymbol(mock.Anything, symbol).Return(
		tradingsymbol.ContractTradingSymbol{Symbol: symbol, IsWatched: true}, true, nil).Maybe()
}

func (c contractIngestionUnderTest) storingEveryCandle() {
	c.contractKCandleRepository.EXPECT().Save(mock.Anything, mock.Anything).
		Return(ContractKCandle{}, nil).Maybe()
}

func TestContractKCandleIngestionUseCase_ContractRoundStoresTheCandlesTheVenueAnsweredWith(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).Return(
		[]ContractMarketKCandleVo{
			reportedContractCandle(ingestionAt(9, 4, 0)),
			reportedContractCandle(ingestionAt(9, 5, 0)),
			reportedContractCandle(ingestionAt(9, 6, 0)),
		}, nil).Once()
	underTest.contractKCandleRepository.EXPECT().Save(mock.Anything, mock.Anything).
		Return(ContractKCandle{}, nil).Times(3)

	report, err := underTest.useCase.RunScheduledRound(t.Context())

	require.NoError(t, err)
	require.Len(t, report.SymbolReports, 1)
	assert.Equal(t, "BTCUSDT", report.SymbolReports[0].Symbol)
	assert.Equal(t, 3, report.SymbolReports[0].StoredCount)
	assert.Equal(t, 0, report.SymbolReports[0].SkippedCount)
}

func TestContractKCandleIngestionUseCase_ContractRoundSkipsTheMinuteWhoseMarkPriceNeverArrived(t *testing.T) {
	// A contract candle without its mark price breaks a rule like any other: skipped, named, and the rest stored.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).Return(
		[]ContractMarketKCandleVo{
			reportedContractCandle(ingestionAt(9, 5, 0)),
			reportedContractCandleWithoutMarkPrice(ingestionAt(9, 6, 0)),
		}, nil).Once()
	underTest.contractKCandleRepository.EXPECT().Save(mock.Anything, mock.Anything).
		Return(ContractKCandle{}, nil).Once()

	report, err := underTest.useCase.RunScheduledRound(t.Context())

	require.NoError(t, err)
	require.Len(t, report.SymbolReports, 1)
	assert.Equal(t, 1, report.SymbolReports[0].StoredCount)
	assert.Equal(t, 1, report.SymbolReports[0].SkippedCount)
	require.Len(t, report.SymbolReports[0].SkippedKCandles, 1)
	assert.Equal(t, ingestionAt(9, 6, 0), report.SymbolReports[0].SkippedKCandles[0].OpenTime)
	assert.Contains(t, report.SymbolReports[0].SkippedKCandles[0].Reason, "標記價格不得留白")
}

func TestContractKCandleIngestionUseCase_ContractRoundSkipsTheMinuteWhosePremiumIndexNeverArrived(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")
	withoutPremiumIndex := reportedContractCandle(ingestionAt(9, 6, 0))
	withoutPremiumIndex.PremiumIndexOpen = decimal.NullDecimal{}
	withoutPremiumIndex.PremiumIndexHigh = decimal.NullDecimal{}
	withoutPremiumIndex.PremiumIndexLow = decimal.NullDecimal{}
	withoutPremiumIndex.PremiumIndexClose = decimal.NullDecimal{}
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).Return(
		[]ContractMarketKCandleVo{reportedContractCandle(ingestionAt(9, 5, 0)), withoutPremiumIndex}, nil).Once()
	underTest.contractKCandleRepository.EXPECT().Save(mock.Anything, mock.Anything).
		Return(ContractKCandle{}, nil).Once()

	report, err := underTest.useCase.RunScheduledRound(t.Context())

	require.NoError(t, err)
	require.Len(t, report.SymbolReports, 1)
	assert.Equal(t, 1, report.SymbolReports[0].StoredCount)
	require.Len(t, report.SymbolReports[0].SkippedKCandles, 1)
	assert.Equal(t, ingestionAt(9, 6, 0), report.SymbolReports[0].SkippedKCandles[0].OpenTime)
	assert.Contains(t, report.SymbolReports[0].SkippedKCandles[0].Reason, "溢價指數必填")
}

func TestContractKCandleIngestionUseCase_ContractRoundStoresNothingWhenTheVenueWillNotAnswer(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
		Return(nil, errSourceUnreachable).Once()

	report, err := underTest.useCase.RunScheduledRound(t.Context())

	require.NoError(t, err)
	require.Len(t, report.SymbolReports, 1)
	assert.Equal(t, 0, report.SymbolReports[0].StoredCount)
	assert.Contains(t, report.SymbolReports[0].FetchFailureReason, "market source unreachable")
}

func TestContractKCandleIngestionUseCase_ContractRoundDoesNotStoreTheMinuteStillRunning(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).Return(
		[]ContractMarketKCandleVo{
			reportedContractCandle(ingestionAt(9, 6, 0)),
			reportedContractCandle(ingestionAt(9, 7, 0)),
		}, nil).Once()

	storedOpenTimes := make([]time.Time, 0)
	underTest.contractKCandleRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, storedCandle ContractKCandle,
		) (ContractKCandle, error) {
			storedOpenTimes = append(storedOpenTimes, storedCandle.OpenTime)

			return storedCandle, nil
		}).Maybe()

	report, err := underTest.useCase.RunScheduledRound(t.Context())

	require.NoError(t, err)
	assert.Equal(t, 1, report.SymbolReports[0].StoredCount)
	assert.Equal(t, []time.Time{ingestionAt(9, 6, 0)}, storedOpenTimes)
}

func TestContractKCandleIngestionUseCase_ContractRoundKeepsFetchingThroughTheNightAndNeverPresumesAHoliday(t *testing.T) {
	// A perpetual contract has no day off, so an empty hour is just quiet and the next round asks again.
	underTest := newContractIngestionUnderTest(t, ingestionAt(3, 7, 30))
	underTest.watching("BTCUSDT")
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
		Return([]ContractMarketKCandleVo{}, nil).Times(2)

	firstReport, firstError := underTest.useCase.RunScheduledRound(t.Context())
	secondReport, secondError := underTest.useCase.RunScheduledRound(t.Context())

	require.NoError(t, firstError)
	require.NoError(t, secondError)
	assert.Equal(t, 0, firstReport.SymbolReports[0].StoredCount)
	assert.Equal(t, 0, secondReport.SymbolReports[0].StoredCount)
	assert.Empty(t, secondReport.SymbolReports[0].FetchFailureReason)
}

func TestContractKCandleIngestionUseCase_ContractRoundLeavesOneContractsFailureToItself(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT", "ETHUSDT")
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, window market.KCandleFetchWindowVo,
		) ([]ContractMarketKCandleVo, error) {
			if window.Symbol == "BTCUSDT" {
				return nil, errSourceUnreachable
			}
			healthyCandle := reportedContractCandle(ingestionAt(9, 6, 0))
			healthyCandle.Symbol = window.Symbol

			return []ContractMarketKCandleVo{healthyCandle}, nil
		}).Maybe()
	underTest.storingEveryCandle()

	report, err := underTest.useCase.RunScheduledRound(t.Context())

	require.NoError(t, err)
	require.Len(t, report.SymbolReports, 2)
	reportBySymbol := make(map[string]kcandle.KCandleSymbolIngestionReportDto, 2)
	for _, symbolReport := range report.SymbolReports {
		reportBySymbol[symbolReport.Symbol] = symbolReport
	}
	assert.NotEmpty(t, reportBySymbol["BTCUSDT"].FetchFailureReason)
	assert.Equal(t, 1, reportBySymbol["ETHUSDT"].StoredCount)
}

func TestContractKCandleIngestionUseCase_ContractBackfillResumesAfterTheNewestStoredCandle(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")
	underTest.contractKCandleRepository.EXPECT().ListLatest(mock.Anything, "BTCUSDT", 1).Return(
		[]ContractKCandle{{Symbol: "BTCUSDT", OpenTime: ingestionAt(9, 0, 0)}}, nil).Once()

	askedWindow := market.KCandleFetchWindowVo{}
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, window market.KCandleFetchWindowVo,
		) ([]ContractMarketKCandleVo, error) {
			askedWindow = window

			return []ContractMarketKCandleVo{}, nil
		}).Once()

	_, err := underTest.useCase.RunBackfill(t.Context())

	require.NoError(t, err)
	assert.Equal(t, ingestionAt(9, 1, 0), askedWindow.StartTime)
	assert.Equal(t, ingestionAt(9, 6, 0), askedWindow.EndTime)
}

func TestContractKCandleIngestionUseCase_ContractBackfillForOneContractRefusesAnUnregisteredName(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").Return(
		tradingsymbol.ContractTradingSymbol{}, false, nil).Once()

	_, err := underTest.useCase.CatchUpSymbol(t.Context(), "BTCUSDT")

	assert.ErrorIs(t, err, tradingsymbol.ErrTradingSymbolNotRegistered)
}

func TestContractKCandleIngestionUseCase_ContractBackfillForOneContractRefusesABlankName(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))

	_, err := underTest.useCase.CatchUpSymbol(t.Context(), "   ")

	assert.ErrorIs(t, err, tradingsymbol.ErrTradingSymbolNamed)
}

// contractHistorySyncRuns collects every run write so a case can wait for the run to close rather than guess how long
// it takes.
type contractHistorySyncRuns struct {
	ended chan ContractKCandleHistorySyncRun
	// started is the first write, made before any fetching.
	started chan ContractKCandleHistorySyncRun
}

func (c *contractHistorySyncRuns) record(
	syncRun ContractKCandleHistorySyncRun,
) (ContractKCandleHistorySyncRun, error) {
	if syncRun.ID == 0 {
		syncRun.ID = 1
		select {
		case c.started <- syncRun:
		default:
		}
	}
	if syncRun.FinishedAt != nil {
		select {
		case c.ended <- syncRun:
		default:
		}
	}

	return syncRun, nil
}

func (c *contractHistorySyncRuns) awaitEnding(t *testing.T) ContractKCandleHistorySyncRun {
	t.Helper()

	select {
	case endedRun := <-c.ended:
		return endedRun
	case <-time.After(5 * time.Second):
		t.Fatal("合約歷史同步沒有收尾")

		return ContractKCandleHistorySyncRun{}
	}
}

func (c contractIngestionUnderTest) recordsEveryContractSyncRun() *contractHistorySyncRuns {
	runs := &contractHistorySyncRuns{
		ended: make(chan ContractKCandleHistorySyncRun, 1), started: make(chan ContractKCandleHistorySyncRun, 1),
	}
	c.syncRunRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, syncRun ContractKCandleHistorySyncRun,
		) (ContractKCandleHistorySyncRun, error) {
			return runs.record(syncRun)
		}).Maybe()

	return runs
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncAnswersBeforeItHasFetchedAnything(t *testing.T) {
	// Each minute costs two venue requests, so the run is returned before fetching.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.contractKCandleRepository.EXPECT().
		CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(0, nil).Maybe()

	letGo := make(chan struct{})
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, _ market.KCandleFetchWindowVo,
		) ([]ContractMarketKCandleVo, error) {
			<-letGo

			return []ContractMarketKCandleVo{}, nil
		}).Maybe()
	underTest.contractKCandleRepository.EXPECT().
		SaveAllIfAbsent(mock.Anything, mock.Anything).Return(0, nil).Maybe()

	startedRun, err := underTest.useCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, err)
	assert.NotZero(t, startedRun.ID)
	assert.Equal(t, string(kcandle.KCandleHistorySyncRunning), startedRun.Status)
	// Named for this replica, so only this replica vanishing marks the run interrupted.
	assert.Equal(t, "replica-under-test", (<-runs.started).ReplicaName)
	close(letGo)
	runs.awaitEnding(t)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncDoesNotAskAboutADayItAlreadyHoldsWhole(t *testing.T) {
	// Stored contract candles are always complete, so a count proves both halves of every minute are held.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.contractKCandleRepository.EXPECT().
		CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(100000, nil).Maybe()

	_, err := underTest.useCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, err)
	endedRun := runs.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), endedRun.Status)
	assert.Equal(t, 0, endedRun.StoredCount)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncAsksAgainAboutADayItOnlyHoldsHalfOf(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.contractKCandleRepository.EXPECT().
		CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(1, nil).Maybe()
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).Return(
		[]ContractMarketKCandleVo{reportedContractCandle(ingestionAt(9, 5, 0))}, nil).Maybe()
	underTest.contractKCandleRepository.EXPECT().
		SaveAllIfAbsent(mock.Anything, mock.Anything).Return(1, nil).Maybe()

	_, err := underTest.useCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, err)
	endedRun := runs.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), endedRun.Status)
	assert.Positive(t, endedRun.StoredCount)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncSucceedsWhenTheContractDidNotYetExist(t *testing.T) {
	// An empty venue answer is something the run found out, not a failure.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.contractKCandleRepository.EXPECT().
		CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(0, nil).Maybe()
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
		Return([]ContractMarketKCandleVo{}, nil).Maybe()
	underTest.contractKCandleRepository.EXPECT().
		SaveAllIfAbsent(mock.Anything, mock.Anything).Return(0, nil).Maybe()

	_, err := underTest.useCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, err)
	endedRun := runs.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), endedRun.Status)
	assert.Equal(t, 0, endedRun.StoredCount)
	assert.Empty(t, endedRun.FailureReason)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncWritesWhatTheVenueRefusedWithoutFailingTheRun(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.contractKCandleRepository.EXPECT().
		CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(0, nil).Maybe()
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
		Return(nil, errSourceUnreachable).Maybe()

	_, err := underTest.useCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, err)
	endedRun := runs.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), endedRun.Status)
	assert.Contains(t, endedRun.FetchFailureReason, "market source unreachable")
	assert.Empty(t, endedRun.FailureReason)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncFailsTheRunWhenStorageBreaks(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.contractKCandleRepository.EXPECT().
		CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(0, errSourceUnreachable).Maybe()

	_, err := underTest.useCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, err)
	endedRun := runs.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncFailed), endedRun.Status)
	assert.NotEmpty(t, endedRun.FailureReason)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncRefusesALookbackThatIsNotAStretch(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))

	_, zeroError := underTest.useCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 0},
		contractHistoryCeilingDays)
	_, overCeilingError := underTest.useCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 99999},
		contractHistoryCeilingDays)

	assert.ErrorIs(t, zeroError, kcandle.ErrKCandleHistoryLookback)
	assert.ErrorIs(t, overCeilingError, kcandle.ErrKCandleHistoryLookback)
	assert.Contains(t, overCeilingError.Error(), "3650")
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncRefusesASecondRunOnTheSameContract(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	underTest.syncRunRepository.EXPECT().Save(mock.Anything, mock.Anything).Return(
		ContractKCandleHistorySyncRun{},
		kcandle.KCandleHistorySyncInProgress("BTCUSDT")).Once()

	_, err := underTest.useCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	assert.ErrorIs(t, err, kcandle.ErrKCandleHistorySyncInProgress)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncRunIsReadableByItsNumber(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.syncRunRepository.EXPECT().FindByID(mock.Anything, uint(7)).Return(
		ContractKCandleHistorySyncRun{
			ID: 7, Symbol: "BTCUSDT", Status: string(kcandle.KCandleHistorySyncRunning),
			StartedAt: ingestionAt(9, 0, 0),
		}, true, nil).Once()
	underTest.syncRunRepository.EXPECT().FindByID(mock.Anything, uint(8)).Return(
		ContractKCandleHistorySyncRun{}, false, nil).Once()

	foundRun, foundError := underTest.useCase.GetSymbolHistorySync(t.Context(), 7)
	_, missingError := underTest.useCase.GetSymbolHistorySync(t.Context(), 8)

	require.NoError(t, foundError)
	assert.Equal(t, uint(7), foundRun.ID)
	assert.Equal(t, string(kcandle.KCandleHistorySyncRunning), foundRun.Status)
	assert.ErrorIs(t, missingError, kcandle.ErrKCandleHistorySyncRunNotFound)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncSweepsTheRunsARestartCutOff(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.syncRunRepository.EXPECT().
		FailRunningOutside(mock.Anything, []string{"replica-b"}, "interrupted by restart", ingestionAt(9, 7, 30)).
		Return(2, nil).Once()

	sweptCount, err := underTest.useCase.FailInterruptedWork(t.Context(), []string{"replica-b"})

	require.NoError(t, err)
	assert.Equal(t, 2, sweptCount)
}

func TestContractKCandleIngestionUseCase_ContractRoundRefusesRulesItCannotSettle(t *testing.T) {
	// Unworkable rules are refused before any watchlist read or source call.
	now := func() time.Time { return ingestionAt(9, 7, 30) }
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(t)
	brokenUseCase := NewContractKCandleIngestionUseCase(
		NewMockContractKCandleRepository(t),
		NewMockContractKCandleHistorySyncRunRepository(t),
		symbolRepository,
		NewMockContractMarketDataProxy(t),
		now, testsupport.NeverSleeps(t),
		market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
		0, lookback, nil, 2, "replica-under-test")

	_, roundError := brokenUseCase.RunScheduledRound(t.Context())
	_, backfillError := brokenUseCase.RunBackfill(t.Context())
	_, err := brokenUseCase.CatchUpSymbol(t.Context(), "BTCUSDT")

	assert.Error(t, roundError)
	assert.Error(t, backfillError)
	assert.Error(t, err)
}

func TestContractKCandleIngestionUseCase_ContractRoundReportsAWatchlistItCannotRead(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.symbolRepository.EXPECT().ListWatched(mock.Anything).
		Return(nil, errSourceUnreachable).Times(2)

	_, roundError := underTest.useCase.RunScheduledRound(t.Context())
	_, backfillError := underTest.useCase.RunBackfill(t.Context())

	assert.ErrorIs(t, roundError, errSourceUnreachable)
	assert.ErrorIs(t, backfillError, errSourceUnreachable)
}

func TestContractKCandleIngestionUseCase_ContractBackfillReportsStorageItCannotReadTheGapFrom(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")
	underTest.contractKCandleRepository.EXPECT().ListLatest(mock.Anything, "BTCUSDT", 1).
		Return(nil, errSourceUnreachable).Once()

	report, err := underTest.useCase.RunBackfill(t.Context())

	require.NoError(t, err)
	assert.Contains(t, report.SymbolReports[0].FetchFailureReason, "market source unreachable")
}

func TestContractKCandleIngestionUseCase_ContractBackfillAsksForNothingWhenTheGapIsAlreadyClosed(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")
	underTest.contractKCandleRepository.EXPECT().ListLatest(mock.Anything, "BTCUSDT", 1).Return(
		[]ContractKCandle{{Symbol: "BTCUSDT", OpenTime: ingestionAt(9, 6, 0)}}, nil).Once()

	report, err := underTest.useCase.RunBackfill(t.Context())

	require.NoError(t, err)
	assert.Equal(t, 0, report.SymbolReports[0].StoredCount)
	assert.Empty(t, report.SymbolReports[0].FetchFailureReason)
}

func TestContractKCandleIngestionUseCase_ContractRoundNotesACandleStorageWouldNotTake(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).Return(
		[]ContractMarketKCandleVo{reportedContractCandle(ingestionAt(9, 6, 0))}, nil).Once()
	underTest.contractKCandleRepository.EXPECT().Save(mock.Anything, mock.Anything).
		Return(ContractKCandle{}, errSourceUnreachable).Once()

	report, err := underTest.useCase.RunScheduledRound(t.Context())

	require.NoError(t, err)
	assert.Equal(t, 0, report.SymbolReports[0].StoredCount)
	assert.Equal(t, 1, report.SymbolReports[0].SkippedCount)
}

func TestContractKCandleIngestionUseCase_ContractRoundStopsNamingSkippedCandlesOnceThereAreTooMany(t *testing.T) {
	// The count keeps growing after the list is capped, so a rubbish-answering venue cannot bloat the report.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")

	brokenCandles := make([]ContractMarketKCandleVo, 0, 250)
	for minute := range 250 {
		brokenCandles = append(brokenCandles, reportedContractCandleWithoutMarkPrice(
			ingestionAt(0, 0, 0).Add(time.Duration(minute)*time.Minute)))
	}
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
		Return(brokenCandles, nil).Once()

	report, err := underTest.useCase.RunScheduledRound(t.Context())

	require.NoError(t, err)
	symbolReport := report.SymbolReports[0]
	assert.Equal(t, 250, symbolReport.SkippedCount)
	assert.Len(t, symbolReport.SkippedKCandles, 200)
	assert.True(t, symbolReport.SkippedKCandlesTruncated)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncFailsTheRunWhenStoringABatchBreaks(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.contractKCandleRepository.EXPECT().
		CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(0, nil).Maybe()
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).Return(
		[]ContractMarketKCandleVo{reportedContractCandle(ingestionAt(9, 5, 0))}, nil).Maybe()
	underTest.contractKCandleRepository.EXPECT().
		SaveAllIfAbsent(mock.Anything, mock.Anything).Return(0, errSourceUnreachable).Maybe()

	_, err := underTest.useCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, err)
	endedRun := runs.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncFailed), endedRun.Status)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncReportsAContractItCannotLookUp(t *testing.T) {
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").Return(
		tradingsymbol.ContractTradingSymbol{}, false, errSourceUnreachable).Once()

	_, err := underTest.useCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	assert.ErrorIs(t, err, errSourceUnreachable)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncKeepsTryingToCloseOffARunStorageKeepsRefusing(t *testing.T) {
	// A lost closing write leaves the row running for the process's lifetime, so it is retried where progress writes
	// are not.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	underTest.contractKCandleRepository.EXPECT().
		CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(100000, nil).Maybe()

	closingAttempts := make(chan struct{}, 8)
	underTest.syncRunRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, syncRun ContractKCandleHistorySyncRun,
		) (ContractKCandleHistorySyncRun, error) {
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

			return ContractKCandleHistorySyncRun{}, errSourceUnreachable
		}).Maybe()

	_, err := underTest.useCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, err)
	for range 3 {
		select {
		case <-closingAttempts:
		case <-time.After(5 * time.Second):
			t.Fatal("收尾的寫入沒有重試到約定的次數")
		}
	}
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncClosesTheRunOffWhenTheWalkBreaksDown(t *testing.T) {
	// An unrecovered panic here would crash the process, so the run is closed as failed rather than left running until
	// restart.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.contractKCandleRepository.EXPECT().
		CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, _ time.Time, _ time.Time) (int, error) {
			panic("storage went away mid-walk")
		}).Maybe()

	_, err := underTest.useCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, err)
	endedRun := runs.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncFailed), endedRun.Status)
	assert.Contains(t, endedRun.FailureReason, "broke down")
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncAsksForTheWholeStretchTheCallerNamedOneDayAtATime(t *testing.T) {
	// The day-sized pieces must exactly span the requested stretch with no gap, starting from the lookback rather than
	// the stored data like a backfill.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.contractKCandleRepository.EXPECT().
		CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(0, nil).Maybe()
	underTest.contractKCandleRepository.EXPECT().
		SaveAllIfAbsent(mock.Anything, mock.Anything).Return(1, nil).Maybe()

	askedWindows := make([]market.KCandleFetchWindowVo, 0)
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, window market.KCandleFetchWindowVo,
		) ([]ContractMarketKCandleVo, error) {
			askedWindows = append(askedWindows, window)

			return []ContractMarketKCandleVo{reportedContractCandle(ingestionAt(9, 5, 0))}, nil
		}).Maybe()

	_, err := underTest.useCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, err)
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

func TestContractKCandleIngestionUseCase_ContractHistorySyncStoresNothingForAStretchWithNoMarkPriceAtAll(t *testing.T) {
	// Mark price history starts later than candle history, so the oldest months are unstorable and reported as skipped,
	// not as a failure.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.contractKCandleRepository.EXPECT().
		CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(0, nil).Maybe()
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).Return(
		[]ContractMarketKCandleVo{
			reportedContractCandleWithoutMarkPrice(ingestionAt(9, 4, 0)),
			reportedContractCandleWithoutMarkPrice(ingestionAt(9, 5, 0)),
		}, nil).Maybe()
	// Nothing survives judgement, so every batch handed to storage is empty.
	underTest.contractKCandleRepository.EXPECT().
		SaveAllIfAbsent(mock.Anything, mock.MatchedBy(func(contractKCandles []ContractKCandle) bool {
			return len(contractKCandles) == 0
		})).Return(0, nil).Maybe()

	_, err := underTest.useCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.NoError(t, err)
	endedRun := runs.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), endedRun.Status)
	assert.Equal(t, 0, endedRun.StoredCount)
	assert.Positive(t, endedRun.SkippedCount)
	assert.Empty(t, endedRun.FailureReason)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncLeavesOldCandlesAsTheyWereWhenTheVenueNoLongerHasTheirIndexPrice(t *testing.T) {
	// A day held only as pre-index-price candles is re-asked, but the venue lacks that index price, so nothing that
	// could change them is stored and the run reports the skips.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.registered("BTCUSDT")
	runs := underTest.recordsEveryContractSyncRun()
	underTest.contractKCandleRepository.EXPECT().
		CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(0, nil).Maybe()
	withoutIndexPrice := reportedContractCandle(ingestionAt(9, 4, 0))
	withoutIndexPrice.IndexOpen = decimal.NullDecimal{}
	withoutIndexPrice.IndexHigh = decimal.NullDecimal{}
	withoutIndexPrice.IndexLow = decimal.NullDecimal{}
	withoutIndexPrice.IndexClose = decimal.NullDecimal{}
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
		Return([]ContractMarketKCandleVo{withoutIndexPrice}, nil).Maybe()
	underTest.contractKCandleRepository.EXPECT().
		SaveAllIfAbsent(mock.Anything, mock.MatchedBy(func(contractKCandles []ContractKCandle) bool {
			return len(contractKCandles) == 0
		})).Return(0, nil).Maybe()

	_, err := underTest.useCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 1},
		contractHistoryCeilingDays)

	require.NoError(t, err)
	endedRun := runs.awaitEnding(t)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), endedRun.Status)
	assert.Equal(t, 0, endedRun.StoredCount)
	assert.Positive(t, endedRun.SkippedCount)
}

func TestContractKCandleIngestionUseCase_ContractRoundDoesNotReachBackToAnOldCandleBeforeItsRecentMinutes(t *testing.T) {
	// A pre-index-price candle older than the round's re-fetched minutes is outside every round query, so it keeps
	// lacking the new lines.
	underTest := newContractIngestionUnderTest(t, ingestionAt(9, 7, 30))
	underTest.watching("BTCUSDT")
	oldCandleOpenTime := ingestionAt(8, 0, 0)
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, window market.KCandleFetchWindowVo) ([]ContractMarketKCandleVo, error) {
			assert.True(t, window.StartTime.After(oldCandleOpenTime),
				"每分鐘那一輪只重抓最近幾分鐘，不該問到更早的舊 K 線")

			return []ContractMarketKCandleVo{reportedContractCandle(ingestionAt(9, 6, 0))}, nil
		}).Once()
	underTest.contractKCandleRepository.EXPECT().Save(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, candle ContractKCandle) (ContractKCandle, error) {
			assert.NotEqual(t, oldCandleOpenTime, candle.OpenTime)

			return candle, nil
		}).Once()

	report, err := underTest.useCase.RunScheduledRound(t.Context())

	require.NoError(t, err)
	assert.Equal(t, 1, report.SymbolReports[0].StoredCount)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncStartsWhileAPlaceIsFree(t *testing.T) {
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
			underTest.contractKCandleRepository.EXPECT().
				CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(0, nil).Maybe()
			underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
				Return([]ContractMarketKCandleVo{}, nil).Maybe()
			underTest.contractKCandleRepository.EXPECT().
				SaveAllIfAbsent(mock.Anything, mock.Anything).Return(0, nil).Maybe()

			startedRun, err := underTest.useCase.StartSymbolHistorySync(
				t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "ETHUSDT", LookbackDays: 2},
				contractHistoryCeilingDays)

			require.NoError(t, err)
			assert.Equal(t, string(kcandle.KCandleHistorySyncRunning), startedRun.Status)
			runs.awaitEnding(t)
		})
	}
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncIsRefusedWhileEveryPlaceIsTaken(t *testing.T) {
	underTest := newContractIngestionUnderTestAlongside(t, ingestionAt(9, 7, 30), 2)
	underTest.registered("ETHUSDT")

	_, err := underTest.useCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "ETHUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.ErrorIs(t, err, kcandle.ErrKCandleHistorySyncCapacityReached)
	assert.Contains(t, err.Error(), "同時最多 2 趟")
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncStartsNothingWhenTheRunningSyncsCannotBeCounted(t *testing.T) {
	syncRunRepository := NewMockContractKCandleHistorySyncRunRepository(t)
	syncRunRepository.EXPECT().CountRunning(mock.Anything).Return(0, errors.New("storage unavailable")).Once()
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(t)
	symbolRepository.EXPECT().FindBySymbol(mock.Anything, "ETHUSDT").Return(
		tradingsymbol.ContractTradingSymbol{Symbol: "ETHUSDT", IsWatched: true}, true, nil).Once()
	now := func() time.Time { return ingestionAt(9, 7, 30) }
	ingestionUseCase := NewContractKCandleIngestionUseCase(
		NewMockContractKCandleRepository(t), syncRunRepository, symbolRepository,
		NewMockContractMarketDataProxy(t), now, testsupport.NeverSleeps(t),
		market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
		roundCandleCount, lookback, nil, 2, "replica-under-test")

	_, err := ingestionUseCase.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "ETHUSDT", LookbackDays: 2},
		contractHistoryCeilingDays)

	require.ErrorContains(t, err, "storage unavailable")
	assert.NotErrorIs(t, err, kcandle.ErrKCandleHistorySyncCapacityReached)
}

func TestContractKCandleIngestionUseCase_ContractHistorySyncLetsOnlyOneOfTwoSimultaneousStartsTakeTheLastPlace(t *testing.T) {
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
	underTest.contractKCandleRepository.EXPECT().
		CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(100000, nil).Maybe()
	admittedRunEnded := make(chan struct{}, 1)
	underTest.syncRunRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, syncRun ContractKCandleHistorySyncRun,
		) (ContractKCandleHistorySyncRun, error) {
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
		}).Maybe()

	startErrors := make([]error, 2)
	var waitGroup sync.WaitGroup
	for index, symbol := range []string{"ETHUSDT", "SOLUSDT"} {
		waitGroup.Go(func() {
			_, startErrors[index] = underTest.useCase.StartSymbolHistorySync(
				t.Context(), kcandle.KCandleHistorySyncDto{Symbol: symbol, LookbackDays: 2},
				contractHistoryCeilingDays)
		})
	}
	waitGroup.Wait()

	admitted, refused := 0, 0
	for _, err := range startErrors {
		if err == nil {
			admitted++
		}
		if errors.Is(err, kcandle.ErrKCandleHistorySyncCapacityReached) {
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
