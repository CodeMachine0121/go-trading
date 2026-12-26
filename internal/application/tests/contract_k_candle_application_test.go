package application_test

import (
	"errors"
	"log"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const contractQueryMaxResults = 1000

func contractAt(hour int, minute int) time.Time {
	return time.Date(2026, 8, 30, hour, minute, 0, 0, time.UTC)
}

func contractTradeCountOf(tradeCount int64) *int64 {
	return &tradeCount
}

func contractCandleWriteDto() dto.KCandleContractWriteDto {
	return dto.KCandleContractWriteDto{
		Symbol:              "BTCUSDT",
		OpenTime:            contractAt(9, 0),
		Open:                decimal.RequireFromString("100"),
		High:                decimal.RequireFromString("120"),
		Low:                 decimal.RequireFromString("90"),
		Close:               decimal.RequireFromString("110"),
		Volume:              decimal.RequireFromString("11"),
		QuoteVolume:         decimal.NewNullDecimal(decimal.RequireFromString("1200")),
		TakerBuyBaseVolume:  decimal.NewNullDecimal(decimal.RequireFromString("5")),
		TakerBuyQuoteVolume: decimal.NewNullDecimal(decimal.RequireFromString("600")),
		TradeCount:          contractTradeCountOf(7),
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

type contractApplicationsUnderTest struct {
	candleApplication    *application.KCandleContractApplication
	symbolApplication    *tradingsymbol.ContractTradingSymbolApplication
	watchlistApplication *application.ContractWatchlistApplication
	ingestionApplication *application.KCandleContractIngestionApplication
	candleRepository     *mocks.MockIKCandleContractRepository
	symbolRepository     *tradingsymbol.MockContractTradingSymbolRepository
	syncRunRepository    *mocks.MockIKCandleContractHistorySyncRunRepository
	marketDataProxy      *mocks.MockIContractMarketDataProxy
	lookupProxy          *tradingsymbol.MockContractSymbolLookupProxy
	settlementRepository *contractmarketdata.MockContractFundingRateSettlementRepository
	fundingRateProxy     *contractmarketdata.MockContractFundingRateProxy
	statisticRepository  *contractmarketdata.MockContractPositionStatisticRepository
	statisticProxy       *contractmarketdata.MockContractPositionStatisticProxy
	tierRepository       *contractmarketdata.MockContractMaintenanceMarginTierRepository
	tierProxy            *contractmarketdata.MockContractMaintenanceMarginTierProxy
}

func newContractApplicationsUnderTest(t *testing.T) contractApplicationsUnderTest {
	t.Helper()

	mockController := gomock.NewController(t)
	candleRepository := mocks.NewMockIKCandleContractRepository(mockController)
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
	syncRunRepository := mocks.NewMockIKCandleContractHistorySyncRunRepository(mockController)
	marketDataProxy := mocks.NewMockIContractMarketDataProxy(mockController)
	lookupProxy := tradingsymbol.NewMockContractSymbolLookupProxy(mockController)
	settlementRepository := contractmarketdata.NewMockContractFundingRateSettlementRepository(mockController)
	fundingRateProxy := contractmarketdata.NewMockContractFundingRateProxy(mockController)
	statisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(mockController)
	statisticProxy := contractmarketdata.NewMockContractPositionStatisticProxy(mockController)
	tierRepository := contractmarketdata.NewMockContractMaintenanceMarginTierRepository(mockController)
	tierProxy := contractmarketdata.NewMockContractMaintenanceMarginTierProxy(mockController)
	clockProxy := mocks.NewMockIClockProxy(mockController)
	clockProxy.EXPECT().Now().Return(contractAt(9, 7)).AnyTimes()
	clockProxy.EXPECT().Sleep(gomock.Any()).AnyTimes()

	// A history sync also fills position statistics; the archive is empty because these tests are
	// about candles.
	archiveProxy := contractmarketdata.NewMockContractPositionStatisticArchiveProxy(mockController)
	archiveProxy.EXPECT().FetchDailyPositionStatistics(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, false, nil).AnyTimes()
	statisticRepository.EXPECT().CountInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(0, nil).AnyTimes()
	positionStatisticService := contractmarketdata.NewContractPositionStatisticService(
		statisticRepository, symbolRepository, statisticProxy, archiveProxy, clockProxy.Now, contractQueryMaxResults)
	ingestionService := service.NewContractKCandleIngestionService(
		candleRepository, syncRunRepository, symbolRepository, marketDataProxy, clockProxy,
		market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
		5, 24*time.Hour, positionStatisticService, 2, "replica-under-test")
	symbolService := tradingsymbol.NewContractTradingSymbolService(symbolRepository, candleRepository, lookupProxy, clockProxy.Now)

	return contractApplicationsUnderTest{
		candleApplication: application.NewKCandleContractApplication(
			service.NewKCandleContractService(candleRepository, mocks.NewMockIKCandleContractSummaryDayRepository(mockController), symbolRepository, clockProxy,
				market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}), contractQueryMaxResults, nil)),
		symbolApplication: tradingsymbol.NewContractTradingSymbolApplication(symbolService),
		watchlistApplication: application.NewContractWatchlistApplication(
			symbolService,
			ingestionService,
			contractmarketdata.NewContractFundingRateService(
				settlementRepository, symbolRepository, fundingRateProxy, clockProxy.Now, contractQueryMaxResults),
			positionStatisticService,
			contractmarketdata.NewContractMaintenanceMarginTierService(
				tierRepository, symbolRepository, tierProxy, clockProxy.Now)),
		ingestionApplication: application.NewKCandleContractIngestionApplication(ingestionService),
		candleRepository:     candleRepository,
		symbolRepository:     symbolRepository,
		syncRunRepository:    syncRunRepository,
		marketDataProxy:      marketDataProxy,
		lookupProxy:          lookupProxy,
		settlementRepository: settlementRepository,
		fundingRateProxy:     fundingRateProxy,
		statisticRepository:  statisticRepository,
		statisticProxy:       statisticProxy,
		tierRepository:       tierRepository,
		tierProxy:            tierProxy,
	}
}

// withoutAnAccount configures no account key, so the maintenance margin ladder is never asked
// about.
func (underTest contractApplicationsUnderTest) withoutAnAccount() contractApplicationsUnderTest {
	underTest.tierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).
		Return(nil, contractmarketdata.ErrContractAccountCredentialsMissing).AnyTimes()

	return underTest
}

func TestContractApplicationCarriesACandleThroughToStorage(t *testing.T) {
	underTest := newContractApplicationsUnderTest(t)
	underTest.candleRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ any, storedCandle entities.KCandleContract) (entities.KCandleContract, error) {
			return storedCandle, nil
		})
	underTest.symbolRepository.EXPECT().
		RegisterAll(gomock.Any(), []tradingsymbol.ContractTradingSymbol{{Symbol: "BTCUSDT"}}).
		Return(nil)

	savedCandle, saveError := underTest.candleApplication.SaveKCandleContract(
		t.Context(), contractCandleWriteDto())

	require.NoError(t, saveError)
	assert.True(t, decimal.RequireFromString("111").Equal(savedCandle.MarkClose))
	assert.Equal(t, int64(7), savedCandle.TradeCount)
}

func TestContractApplicationReadsUpdatesAndDeletesOneCandle(t *testing.T) {
	underTest := newContractApplicationsUnderTest(t)
	storedCandle := entities.KCandleContract{Symbol: "BTCUSDT", OpenTime: contractAt(9, 0)}
	underTest.candleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]entities.KCandleContract{storedCandle}, nil)
	underTest.candleRepository.EXPECT().FindOne(gomock.Any(), "BTCUSDT", contractAt(9, 0)).
		Return(storedCandle, nil)
	underTest.candleRepository.EXPECT().Update(gomock.Any(), gomock.Any()).Return(storedCandle, nil)
	underTest.candleRepository.EXPECT().Delete(gomock.Any(), "BTCUSDT", contractAt(9, 0)).Return(nil)

	rangeCandles, rangeError := underTest.candleApplication.GetKCandleContractsInRange(
		t.Context(), kcandle.KCandleQueryDto{
			Symbol: "BTCUSDT", StartTime: contractAt(9, 0), EndTime: contractAt(9, 5),
		})
	readCandle, readError := underTest.candleApplication.GetKCandleContract(
		t.Context(), "BTCUSDT", contractAt(9, 0))
	_, updateError := underTest.candleApplication.UpdateKCandleContract(
		t.Context(), contractCandleWriteDto())
	deleteError := underTest.candleApplication.DeleteKCandleContract(
		t.Context(), "BTCUSDT", contractAt(9, 0))

	require.NoError(t, rangeError)
	require.NoError(t, readError)
	require.NoError(t, updateError)
	require.NoError(t, deleteError)
	assert.Len(t, rangeCandles, 1)
	assert.Equal(t, "BTCUSDT", readCandle.Symbol)
}

func TestContractApplicationCatchesAContractUpTheMomentItIsAdded(t *testing.T) {
	// Without this, a new contract holds nothing until next start-up, since the scheduled round
	// only collects what closed since it last ran.
	underTest := newContractApplicationsUnderTest(t).withoutAnAccount()
	underTest.lookupProxy.EXPECT().LookUpSymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.ContractSymbolListingVo{IsListed: true}, nil)
	underTest.symbolRepository.EXPECT().Save(gomock.Any(), tradingsymbol.ContractTradingSymbol{
		Symbol: "BTCUSDT", IsWatched: true,
	}).Return(nil)
	underTest.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(
		tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil).Times(3)
	underTest.candleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
		Return([]entities.KCandleContract{}, nil)
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
		Return([]vo.ContractMarketKCandleVo{}, nil).Times(1)
	// Its whole funding rate history, from its first settlement.
	underTest.settlementRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT").
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil)
	underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(gomock.Any(), "BTCUSDT", time.Time{}).
		Return([]contractmarketdata.ContractFundingRateSettlementVo{}, nil).Times(1)
	underTest.settlementRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Any()).Return(0, nil)
	// And its last thirty days of position statistics.
	underTest.statisticRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT").
		Return(contractmarketdata.ContractPositionStatistic{}, false, nil)
	underTest.statisticProxy.EXPECT().FetchPositionStatistics(
		gomock.Any(), "BTCUSDT", contractAt(9, 5).Add(-30*24*time.Hour).Add(10*time.Minute), contractAt(9, 5)).
		Return([]contractmarketdata.ContractPositionStatisticVo{}, nil).Times(1)
	underTest.statisticRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Any()).Return(0, nil)

	addError := underTest.watchlistApplication.AddToWatchlist(t.Context(), "BTCUSDT")

	assert.NoError(t, addError)
}

func TestContractApplicationKeepsTheContractOnTheWatchlistWhenTheCatchUpFails(t *testing.T) {
	// The contract is still on the watchlist; the ordinary rounds will reach it anyway.
	underTest := newContractApplicationsUnderTest(t).withoutAnAccount()
	underTest.lookupProxy.EXPECT().LookUpSymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.ContractSymbolListingVo{IsListed: true}, nil)
	underTest.symbolRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
	underTest.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(
		tradingsymbol.ContractTradingSymbol{}, false, nil).Times(3)

	addError := underTest.watchlistApplication.AddToWatchlist(t.Context(), "BTCUSDT")

	assert.NoError(t, addError)
}

func TestContractApplicationDoesNotCatchUpAContractItRefusedToAdd(t *testing.T) {
	underTest := newContractApplicationsUnderTest(t).withoutAnAccount()
	underTest.lookupProxy.EXPECT().LookUpSymbol(gomock.Any(), "NOSUCHPAIR").
		Return(tradingsymbol.ContractSymbolListingVo{}, nil)
	underTest.symbolRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).Times(0)

	addError := underTest.watchlistApplication.AddToWatchlist(t.Context(), "NOSUCHPAIR")

	assert.ErrorIs(t, addError, tradingsymbol.ErrTradingSymbolNotInMarket)
}

func TestContractApplicationListsAndStopsFollowingContracts(t *testing.T) {
	underTest := newContractApplicationsUnderTest(t)
	underTest.symbolRepository.EXPECT().FindAll(gomock.Any()).Return(
		[]tradingsymbol.ContractTradingSymbol{{Symbol: "BTCUSDT", IsWatched: true}}, nil)
	underTest.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(
		tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil)
	underTest.symbolRepository.EXPECT().Save(gomock.Any(), tradingsymbol.ContractTradingSymbol{
		Symbol: "BTCUSDT", IsWatched: false,
	}).Return(nil)

	contractSymbols, listError := underTest.symbolApplication.ListContractTradingSymbols(t.Context())
	removeError := underTest.watchlistApplication.RemoveFromWatchlist(t.Context(), "BTCUSDT")

	require.NoError(t, listError)
	require.NoError(t, removeError)
	require.Len(t, contractSymbols, 1)
	assert.True(t, contractSymbols[0].IsWatched)
}

func TestContractIngestionApplicationDrivesEveryWayOfFetching(t *testing.T) {
	underTest := newContractApplicationsUnderTest(t)
	underTest.symbolRepository.EXPECT().FindWatched(gomock.Any()).Return(
		[]tradingsymbol.ContractTradingSymbol{{Symbol: "BTCUSDT", IsWatched: true}}, nil).AnyTimes()
	underTest.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(
		tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil).AnyTimes()
	underTest.candleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
		Return([]entities.KCandleContract{}, nil).AnyTimes()
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
		Return([]vo.ContractMarketKCandleVo{}, nil).AnyTimes()

	roundReport, roundError := underTest.ingestionApplication.RunScheduledRound(t.Context())
	backfillReport, backfillError := underTest.ingestionApplication.RunBackfill(t.Context())
	catchUpReport, catchUpError := underTest.ingestionApplication.CatchUpSymbol(t.Context(), "BTCUSDT")

	require.NoError(t, roundError)
	require.NoError(t, backfillError)
	require.NoError(t, catchUpError)
	assert.Len(t, roundReport.SymbolReports, 1)
	assert.Len(t, backfillReport.SymbolReports, 1)
	assert.Len(t, catchUpReport.SymbolReports, 1)
}

func TestContractIngestionApplicationStartsAndReadsAHistorySync(t *testing.T) {
	underTest := newContractApplicationsUnderTest(t)
	underTest.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(
		tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil)
	underTest.syncRunRepository.EXPECT().CountRunning(gomock.Any()).Return(0, nil)
	underTest.syncRunRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ any, syncRun entities.KCandleContractHistorySyncRun,
		) (entities.KCandleContractHistorySyncRun, error) {
			syncRun.ID = 11

			return syncRun, nil
		}).AnyTimes()
	underTest.candleRepository.EXPECT().
		CountInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(100000, nil).AnyTimes()
	underTest.syncRunRepository.EXPECT().FindOne(gomock.Any(), uint(11)).Return(
		entities.KCandleContractHistorySyncRun{
			ID: 11, Symbol: "BTCUSDT", Status: string(kcandle.KCandleHistorySyncSucceeded),
			StartedAt: contractAt(9, 0),
		}, true, nil)

	startedRun, startError := underTest.ingestionApplication.StartSymbolHistorySync(
		t.Context(), kcandle.KCandleHistorySyncDto{Symbol: "BTCUSDT", LookbackDays: 1}, 3650)
	readRun, readError := underTest.ingestionApplication.GetSymbolHistorySync(t.Context(), 11)

	require.NoError(t, startError)
	require.NoError(t, readError)
	assert.Equal(t, uint(11), startedRun.ID)
	assert.Equal(t, string(kcandle.KCandleHistorySyncRunning), startedRun.Status)
	assert.Equal(t, string(kcandle.KCandleHistorySyncSucceeded), readRun.Status)
}

// catchUpRecords is where the application writes down what could not be caught up.
type catchUpRecords struct {
	lines chan string
}

func (records catchUpRecords) Write(line []byte) (int, error) {
	select {
	case records.lines <- string(line):
	default:
	}

	return len(line), nil
}

func TestContractApplicationSaysWhichSeriesCouldNotBeCaughtUpWhenAContractIsAdded(t *testing.T) {
	// A venue refusal comes back inside the report, not as an error, so it is distinguishable from
	// a catch-up that found nothing.
	records := catchUpRecords{lines: make(chan string, 64)}
	previousOutput := log.Writer()
	log.SetOutput(records)
	t.Cleanup(func() { log.SetOutput(previousOutput) })
	underTest := newContractApplicationsUnderTest(t).withoutAnAccount()
	underTest.lookupProxy.EXPECT().LookUpSymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.ContractSymbolListingVo{IsListed: true}, nil)
	underTest.symbolRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
	underTest.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(
		tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil).Times(3)
	underTest.candleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
		Return([]entities.KCandleContract{}, nil)
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
		Return([]vo.ContractMarketKCandleVo{}, nil)
	underTest.settlementRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT").
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil)
	underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, errors.New("funding venue unreachable"))
	underTest.statisticRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT").
		Return(contractmarketdata.ContractPositionStatistic{}, false, nil)
	underTest.statisticProxy.EXPECT().FetchPositionStatistics(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, errors.New("statistics venue unreachable"))

	addError := underTest.watchlistApplication.AddToWatchlist(t.Context(), "BTCUSDT")

	require.NoError(t, addError)
	written := ""
	for len(records.lines) > 0 {
		written += <-records.lines
	}
	assert.Contains(t, written, "BTCUSDT was added but its funding rates could not be caught up: funding venue unreachable")
	assert.Contains(t, written, "BTCUSDT was added but its position statistics could not be caught up: statistics venue unreachable")
}

// addingBitcoinCatchesTheOtherSeriesUp stubs every catch-up joining the watchlist triggers except
// the maintenance margin ladder, each returning nothing.
func (underTest contractApplicationsUnderTest) addingBitcoinCatchesTheOtherSeriesUp() {
	underTest.lookupProxy.EXPECT().LookUpSymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.ContractSymbolListingVo{IsListed: true}, nil)
	underTest.symbolRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
	underTest.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(
		tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil).Times(3)
	underTest.candleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).Return([]entities.KCandleContract{}, nil)
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).Return([]vo.ContractMarketKCandleVo{}, nil)
	underTest.settlementRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT").
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil)
	underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil)
	underTest.settlementRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Any()).Return(0, nil)
	underTest.statisticRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT").
		Return(contractmarketdata.ContractPositionStatistic{}, false, nil)
	underTest.statisticProxy.EXPECT().FetchPositionStatistics(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, nil)
	underTest.statisticRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Any()).Return(0, nil)
}

func recordedWhile(t *testing.T, act func()) string {
	t.Helper()

	records := catchUpRecords{lines: make(chan string, 64)}
	previousOutput := log.Writer()
	log.SetOutput(records)
	defer log.SetOutput(previousOutput)

	act()

	written := ""
	for len(records.lines) > 0 {
		written += <-records.lines
	}

	return written
}

func TestContractApplicationFetchesTheMaintenanceMarginLadderWhenAContractIsAddedWithAnAccount(t *testing.T) {
	underTest := newContractApplicationsUnderTest(t)
	underTest.addingBitcoinCatchesTheOtherSeriesUp()
	underTest.tierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).Return(
		[]contractmarketdata.ContractMaintenanceMarginLadderVo{{Symbol: "BTCUSDT", Tiers: []contractmarketdata.ContractMaintenanceMarginTierVo{{
			Tier: 1, NotionalFloor: decimal.Zero, NotionalCap: decimal.RequireFromString("50000"),
			MaintenanceMarginRate: decimal.RequireFromString("0.004"), MaximumLeverage: 125,
		}}}}, nil)
	underTest.symbolRepository.EXPECT().FindAll(gomock.Any()).
		Return([]tradingsymbol.ContractTradingSymbol{{Symbol: "BTCUSDT", IsWatched: true}}, nil)
	underTest.tierRepository.EXPECT().ReplaceLadders(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ any, laddersBySymbol map[string][]contractmarketdata.ContractMaintenanceMarginTier) error {
			require.Len(t, laddersBySymbol["BTCUSDT"], 1)
			assert.Equal(t, 125, laddersBySymbol["BTCUSDT"][0].MaximumLeverage)

			return nil
		})

	addError := underTest.watchlistApplication.AddToWatchlist(t.Context(), "BTCUSDT")

	require.NoError(t, addError)
}

func TestContractApplicationSaysNothingAboutTheLadderWhenThereIsNoAccount(t *testing.T) {
	underTest := newContractApplicationsUnderTest(t).withoutAnAccount()
	underTest.addingBitcoinCatchesTheOtherSeriesUp()

	written := recordedWhile(t, func() {
		require.NoError(t, underTest.watchlistApplication.AddToWatchlist(t.Context(), "BTCUSDT"))
	})

	assert.NotContains(t, written, "maintenance margin")
}

func TestContractApplicationSaysWhenTheLadderCouldNotBeFetchedOrWasKept(t *testing.T) {
	testCases := []struct {
		name     string
		arrange  func(underTest contractApplicationsUnderTest)
		recorded string
	}{
		{name: "金鑰被拒", arrange: func(underTest contractApplicationsUnderTest) {
			underTest.tierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).
				Return(nil, contractmarketdata.ErrContractAccountCredentialsRefused)
		}, recorded: "BTCUSDT was added but its maintenance margin ladder could not be fetched"},
		{name: "分級說不通", arrange: func(underTest contractApplicationsUnderTest) {
			underTest.tierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).
				Return([]contractmarketdata.ContractMaintenanceMarginLadderVo{{Symbol: "BTCUSDT"}}, nil)
			underTest.symbolRepository.EXPECT().FindAll(gomock.Any()).
				Return([]tradingsymbol.ContractTradingSymbol{{Symbol: "BTCUSDT"}}, nil)
		}, recorded: "the maintenance margin ladder of BTCUSDT was kept as it was: contract maintenance margin tier validation failed: 至少要有一級"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newContractApplicationsUnderTest(t)
			underTest.addingBitcoinCatchesTheOtherSeriesUp()
			testCase.arrange(underTest)

			written := recordedWhile(t, func() {
				require.NoError(t, underTest.watchlistApplication.AddToWatchlist(t.Context(), "BTCUSDT"))
			})

			assert.Contains(t, written, testCase.recorded)
		})
	}
}
