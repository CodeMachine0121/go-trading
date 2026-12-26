package application_test

import (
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
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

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
	ingestionApplication *application.KCandleContractIngestionApplication
	candleRepository     *mocks.MockIKCandleContractRepository
	symbolRepository     *tradingsymbol.MockContractTradingSymbolRepository
	syncRunRepository    *mocks.MockIKCandleContractHistorySyncRunRepository
	marketDataProxy      *mocks.MockIContractMarketDataProxy
}

func newContractApplicationsUnderTest(t *testing.T) contractApplicationsUnderTest {
	t.Helper()

	mockController := gomock.NewController(t)
	candleRepository := mocks.NewMockIKCandleContractRepository(mockController)
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
	syncRunRepository := mocks.NewMockIKCandleContractHistorySyncRunRepository(mockController)
	marketDataProxy := mocks.NewMockIContractMarketDataProxy(mockController)
	statisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(mockController)
	now := func() time.Time { return contractAt(9, 7) }

	// A history sync also fills position statistics; the archive is empty because these tests are
	// about candles.
	archiveProxy := contractmarketdata.NewMockContractPositionStatisticArchiveProxy(mockController)
	archiveProxy.EXPECT().FetchDailyPositionStatistics(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, false, nil).AnyTimes()
	statisticRepository.EXPECT().CountInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(0, nil).AnyTimes()
	positionStatisticService := contractmarketdata.NewContractPositionStatisticService(
		statisticRepository, symbolRepository,
		contractmarketdata.NewMockContractPositionStatisticProxy(mockController), archiveProxy, now, queryMaxResults)
	ingestionService := service.NewContractKCandleIngestionService(
		candleRepository, syncRunRepository, symbolRepository, marketDataProxy, now, testsupport.NeverSleeps(t),
		market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
		5, 24*time.Hour, positionStatisticService, 2, "replica-under-test")

	return contractApplicationsUnderTest{
		candleApplication: application.NewKCandleContractApplication(
			service.NewKCandleContractService(candleRepository, mocks.NewMockIKCandleContractSummaryDayRepository(mockController), symbolRepository, now,
				market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}), queryMaxResults, nil)),
		ingestionApplication: application.NewKCandleContractIngestionApplication(ingestionService),
		candleRepository:     candleRepository,
		symbolRepository:     symbolRepository,
		syncRunRepository:    syncRunRepository,
		marketDataProxy:      marketDataProxy,
	}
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
