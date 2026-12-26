package application_test

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

func TestRemovingAContractOnlyStopsFollowingIt(t *testing.T) {
	// Once off the watchlist neither round asks about it, yet its stored data stays readable; the
	// proxies carry no expectations, so any venue call fails.
	mockController := gomock.NewController(t)
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
	settlementRepository := contractmarketdata.NewMockContractFundingRateSettlementRepository(mockController)
	statisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(mockController)
	clockProxy := mocks.NewMockIClockProxy(mockController)
	clockProxy.EXPECT().Now().Return(time.Date(2026, 9, 23, 10, 0, 0, 0, time.UTC)).AnyTimes()
	fundingRateService := contractmarketdata.NewContractFundingRateService(settlementRepository, symbolRepository,
		contractmarketdata.NewMockContractFundingRateProxy(mockController), clockProxy.Now, 1000)
	positionStatisticService := contractmarketdata.NewContractPositionStatisticService(statisticRepository, symbolRepository,
		contractmarketdata.NewMockContractPositionStatisticProxy(mockController),
		contractmarketdata.NewMockContractPositionStatisticArchiveProxy(mockController), clockProxy.Now, 1000)
	watchlistApplication := application.NewContractWatchlistApplication(
		tradingsymbol.NewContractTradingSymbolService(symbolRepository,
			contractkcandle.NewMockKCandleContractRepository(mockController),
			tradingsymbol.NewMockContractSymbolLookupProxy(mockController), clockProxy.Now),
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
