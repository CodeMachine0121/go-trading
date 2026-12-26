package watchlist

import (
	"errors"
	"log"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

func contractWatchlistAt(hour int, minute int) time.Time {
	return time.Date(2026, 8, 30, hour, minute, 0, 0, time.UTC)
}

type contractWatchlistUnderTest struct {
	symbolApplication    *tradingsymbol.ContractTradingSymbolApplication
	watchlistApplication *ContractWatchlistApplication
	candleRepository     *contractkcandle.MockKCandleContractRepository
	symbolRepository     *tradingsymbol.MockContractTradingSymbolRepository
	marketDataProxy      *contractkcandle.MockContractMarketDataProxy
	lookupProxy          *tradingsymbol.MockContractSymbolLookupProxy
	settlementRepository *contractmarketdata.MockContractFundingRateSettlementRepository
	fundingRateProxy     *contractmarketdata.MockContractFundingRateProxy
	statisticRepository  *contractmarketdata.MockContractPositionStatisticRepository
	statisticProxy       *contractmarketdata.MockContractPositionStatisticProxy
	tierRepository       *contractmarketdata.MockContractMaintenanceMarginTierRepository
	tierProxy            *contractmarketdata.MockContractMaintenanceMarginTierProxy
}

func newContractWatchlistUnderTest(t *testing.T) contractWatchlistUnderTest {
	t.Helper()

	mockController := gomock.NewController(t)
	candleRepository := contractkcandle.NewMockKCandleContractRepository(mockController)
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
	marketDataProxy := contractkcandle.NewMockContractMarketDataProxy(mockController)
	lookupProxy := tradingsymbol.NewMockContractSymbolLookupProxy(mockController)
	settlementRepository := contractmarketdata.NewMockContractFundingRateSettlementRepository(mockController)
	fundingRateProxy := contractmarketdata.NewMockContractFundingRateProxy(mockController)
	statisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(mockController)
	statisticProxy := contractmarketdata.NewMockContractPositionStatisticProxy(mockController)
	tierRepository := contractmarketdata.NewMockContractMaintenanceMarginTierRepository(mockController)
	tierProxy := contractmarketdata.NewMockContractMaintenanceMarginTierProxy(mockController)
	now := func() time.Time { return contractWatchlistAt(9, 7) }
	positionStatisticService := contractmarketdata.NewContractPositionStatisticService(
		statisticRepository, symbolRepository, statisticProxy,
		contractmarketdata.NewMockContractPositionStatisticArchiveProxy(mockController), now, 1000)
	ingestionService := contractkcandle.NewContractKCandleIngestionService(
		candleRepository, contractkcandle.NewMockKCandleContractHistorySyncRunRepository(mockController), symbolRepository,
		marketDataProxy, now, testsupport.NeverSleeps(t),
		market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
		5, 24*time.Hour, positionStatisticService, 2, "replica-under-test")
	symbolService := tradingsymbol.NewContractTradingSymbolService(symbolRepository, candleRepository, lookupProxy, now)

	return contractWatchlistUnderTest{
		symbolApplication: tradingsymbol.NewContractTradingSymbolApplication(symbolService),
		watchlistApplication: NewContractWatchlistApplication(
			symbolService,
			ingestionService,
			contractmarketdata.NewContractFundingRateService(
				settlementRepository, symbolRepository, fundingRateProxy, now, 1000),
			positionStatisticService,
			contractmarketdata.NewContractMaintenanceMarginTierService(
				tierRepository, symbolRepository, tierProxy, now)),
		candleRepository:     candleRepository,
		symbolRepository:     symbolRepository,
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
func (underTest contractWatchlistUnderTest) withoutAnAccount() contractWatchlistUnderTest {
	underTest.tierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).
		Return(nil, contractmarketdata.ErrContractAccountCredentialsMissing).AnyTimes()

	return underTest
}

func TestContractApplicationCatchesAContractUpTheMomentItIsAdded(t *testing.T) {
	// Without this, a new contract holds nothing until next start-up, since the scheduled round
	// only collects what closed since it last ran.
	underTest := newContractWatchlistUnderTest(t).withoutAnAccount()
	underTest.lookupProxy.EXPECT().LookUpSymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.ContractSymbolListingVo{IsListed: true}, nil)
	underTest.symbolRepository.EXPECT().Save(gomock.Any(), tradingsymbol.ContractTradingSymbol{
		Symbol: "BTCUSDT", IsWatched: true,
	}).Return(nil)
	underTest.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(
		tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil).Times(3)
	underTest.candleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
		Return([]contractkcandle.KCandleContract{}, nil)
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
		Return([]contractkcandle.ContractMarketKCandleVo{}, nil).Times(1)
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
		gomock.Any(), "BTCUSDT", contractWatchlistAt(9, 5).Add(-30*24*time.Hour).Add(10*time.Minute), contractWatchlistAt(9, 5)).
		Return([]contractmarketdata.ContractPositionStatisticVo{}, nil).Times(1)
	underTest.statisticRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Any()).Return(0, nil)

	addError := underTest.watchlistApplication.AddToWatchlist(t.Context(), "BTCUSDT")

	assert.NoError(t, addError)
}

func TestContractApplicationKeepsTheContractOnTheWatchlistWhenTheCatchUpFails(t *testing.T) {
	// The contract is still on the watchlist; the ordinary rounds will reach it anyway.
	underTest := newContractWatchlistUnderTest(t).withoutAnAccount()
	underTest.lookupProxy.EXPECT().LookUpSymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.ContractSymbolListingVo{IsListed: true}, nil)
	underTest.symbolRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
	underTest.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(
		tradingsymbol.ContractTradingSymbol{}, false, nil).Times(3)

	addError := underTest.watchlistApplication.AddToWatchlist(t.Context(), "BTCUSDT")

	assert.NoError(t, addError)
}

func TestContractApplicationDoesNotCatchUpAContractItRefusedToAdd(t *testing.T) {
	underTest := newContractWatchlistUnderTest(t).withoutAnAccount()
	underTest.lookupProxy.EXPECT().LookUpSymbol(gomock.Any(), "NOSUCHPAIR").
		Return(tradingsymbol.ContractSymbolListingVo{}, nil)
	underTest.symbolRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).Times(0)

	addError := underTest.watchlistApplication.AddToWatchlist(t.Context(), "NOSUCHPAIR")

	assert.ErrorIs(t, addError, tradingsymbol.ErrTradingSymbolNotInMarket)
}

func TestContractApplicationListsAndStopsFollowingContracts(t *testing.T) {
	underTest := newContractWatchlistUnderTest(t)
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
	underTest := newContractWatchlistUnderTest(t).withoutAnAccount()
	underTest.lookupProxy.EXPECT().LookUpSymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.ContractSymbolListingVo{IsListed: true}, nil)
	underTest.symbolRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
	underTest.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(
		tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil).Times(3)
	underTest.candleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
		Return([]contractkcandle.KCandleContract{}, nil)
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
		Return([]contractkcandle.ContractMarketKCandleVo{}, nil)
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
func (underTest contractWatchlistUnderTest) addingBitcoinCatchesTheOtherSeriesUp() {
	underTest.lookupProxy.EXPECT().LookUpSymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.ContractSymbolListingVo{IsListed: true}, nil)
	underTest.symbolRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
	underTest.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(
		tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil).Times(3)
	underTest.candleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).Return([]contractkcandle.KCandleContract{}, nil)
	underTest.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).Return([]contractkcandle.ContractMarketKCandleVo{}, nil)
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
	underTest := newContractWatchlistUnderTest(t)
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
	underTest := newContractWatchlistUnderTest(t).withoutAnAccount()
	underTest.addingBitcoinCatchesTheOtherSeriesUp()

	written := recordedWhile(t, func() {
		require.NoError(t, underTest.watchlistApplication.AddToWatchlist(t.Context(), "BTCUSDT"))
	})

	assert.NotContains(t, written, "maintenance margin")
}

func TestContractApplicationSaysWhenTheLadderCouldNotBeFetchedOrWasKept(t *testing.T) {
	testCases := []struct {
		name     string
		arrange  func(underTest contractWatchlistUnderTest)
		recorded string
	}{
		{name: "金鑰被拒", arrange: func(underTest contractWatchlistUnderTest) {
			underTest.tierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).
				Return(nil, contractmarketdata.ErrContractAccountCredentialsRefused)
		}, recorded: "BTCUSDT was added but its maintenance margin ladder could not be fetched"},
		{name: "分級說不通", arrange: func(underTest contractWatchlistUnderTest) {
			underTest.tierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).
				Return([]contractmarketdata.ContractMaintenanceMarginLadderVo{{Symbol: "BTCUSDT"}}, nil)
			underTest.symbolRepository.EXPECT().FindAll(gomock.Any()).
				Return([]tradingsymbol.ContractTradingSymbol{{Symbol: "BTCUSDT"}}, nil)
		}, recorded: "the maintenance margin ladder of BTCUSDT was kept as it was: contract maintenance margin tier validation failed: 至少要有一級"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newContractWatchlistUnderTest(t)
			underTest.addingBitcoinCatchesTheOtherSeriesUp()
			testCase.arrange(underTest)

			written := recordedWhile(t, func() {
				require.NoError(t, underTest.watchlistApplication.AddToWatchlist(t.Context(), "BTCUSDT"))
			})

			assert.Contains(t, written, testCase.recorded)
		})
	}
}

func TestRemovingAContractOnlyStopsFollowingIt(t *testing.T) {
	// Once off the watchlist neither round asks about it, yet its stored data stays readable; the
	// proxies carry no expectations, so any venue call fails.
	mockController := gomock.NewController(t)
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
	settlementRepository := contractmarketdata.NewMockContractFundingRateSettlementRepository(mockController)
	statisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(mockController)
	now := func() time.Time { return time.Date(2026, 9, 23, 10, 0, 0, 0, time.UTC) }
	fundingRateService := contractmarketdata.NewContractFundingRateService(settlementRepository, symbolRepository,
		contractmarketdata.NewMockContractFundingRateProxy(mockController), now, 1000)
	positionStatisticService := contractmarketdata.NewContractPositionStatisticService(statisticRepository, symbolRepository,
		contractmarketdata.NewMockContractPositionStatisticProxy(mockController),
		contractmarketdata.NewMockContractPositionStatisticArchiveProxy(mockController), now, 1000)
	watchlistApplication := NewContractWatchlistApplication(
		tradingsymbol.NewContractTradingSymbolService(symbolRepository,
			contractkcandle.NewMockKCandleContractRepository(mockController),
			tradingsymbol.NewMockContractSymbolLookupProxy(mockController), now),
		nil, fundingRateService, positionStatisticService, nil)
	symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil)
	symbolRepository.EXPECT().Save(gomock.Any(), tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: false}).
		Return(nil)
	// What the watchlist holds once BTCUSDT has left it.
	symbolRepository.EXPECT().FindWatched(gomock.Any()).Return([]tradingsymbol.ContractTradingSymbol{}, nil).Times(2)
	settledAt := time.Date(2026, 9, 23, 8, 0, 0, 0, time.UTC)
	settlementRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(
		[]contractmarketdata.ContractFundingRateSettlement{
			{Symbol: "BTCUSDT", SettlementTime: settledAt, FundingRate: decimal.RequireFromString("0.0001")},
		}, nil)
	statisticRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(
		[]contractmarketdata.ContractPositionStatistic{{Symbol: "BTCUSDT", StatisticTime: settledAt}}, nil)

	removeError := watchlistApplication.RemoveFromWatchlist(t.Context(), "BTCUSDT")
	fundingRateReport, fundingRateError := contractmarketdata.NewContractFundingRateApplication(fundingRateService).
		RunRound(t.Context())
	positionStatisticReport, positionStatisticError := contractmarketdata.NewContractPositionStatisticApplication(positionStatisticService).RunRound(t.Context())
	aDay := kcandle.KCandleQueryDto{Symbol: "BTCUSDT", StartTime: settledAt.Add(-time.Hour), EndTime: settledAt.Add(time.Hour)}
	heldSettlements, settlementsError := contractmarketdata.NewContractFundingRateApplication(fundingRateService).
		GetSettlementsInRange(t.Context(), aDay)
	heldStatistics, statisticsError := contractmarketdata.NewContractPositionStatisticApplication(positionStatisticService).
		GetStatisticsInRange(t.Context(), aDay)

	require.NoError(t, removeError)
	require.NoError(t, fundingRateError)
	require.NoError(t, positionStatisticError)
	assert.Empty(t, fundingRateReport.SymbolReports)
	assert.Empty(t, positionStatisticReport.SymbolReports)
	require.NoError(t, settlementsError)
	require.Len(t, heldSettlements, 1)
	assert.Equal(t, settledAt, heldSettlements[0].SettlementTime)
	require.NoError(t, statisticsError)
	require.Len(t, heldStatistics, 1)
	assert.Equal(t, settledAt, heldStatistics[0].StatisticTime)
}
