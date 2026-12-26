package controller_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// errWatchlistStorageUnreachable stands in for any downstream failure, which handlers must report as a bad gateway.
var errWatchlistStorageUnreachable = errors.New("storage unreachable")

type contractWatchlistRouterUnderTest struct {
	engine           *gin.Engine
	candleRepository *mocks.MockIKCandleContractRepository
	symbolRepository *tradingsymbol.MockContractTradingSymbolRepository
	marketDataProxy  *mocks.MockIContractMarketDataProxy
	lookupProxy      *tradingsymbol.MockContractSymbolLookupProxy
}

func newContractWatchlistRouterUnderTest(t *testing.T) contractWatchlistRouterUnderTest {
	gin.SetMode(gin.TestMode)
	mockController := gomock.NewController(t)
	candleRepository := mocks.NewMockIKCandleContractRepository(mockController)
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
	marketDataProxy := mocks.NewMockIContractMarketDataProxy(mockController)
	lookupProxy := tradingsymbol.NewMockContractSymbolLookupProxy(mockController)
	settlementRepository := contractmarketdata.NewMockContractFundingRateSettlementRepository(mockController)
	fundingRateProxy := contractmarketdata.NewMockContractFundingRateProxy(mockController)
	statisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(mockController)
	statisticProxy := contractmarketdata.NewMockContractPositionStatisticProxy(mockController)
	tierProxy := contractmarketdata.NewMockContractMaintenanceMarginTierProxy(mockController)
	now := func() time.Time { return at(12, 0) }
	positionStatisticService := contractmarketdata.NewContractPositionStatisticService(
		statisticRepository, symbolRepository, statisticProxy,
		contractmarketdata.NewMockContractPositionStatisticArchiveProxy(mockController), now, queryMaxResults)
	ingestionService := service.NewContractKCandleIngestionService(
		candleRepository, mocks.NewMockIKCandleContractHistorySyncRunRepository(mockController), symbolRepository,
		marketDataProxy, now, testsupport.NeverSleeps(t),
		market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
		5, 24*time.Hour, positionStatisticService, 2, "replica-under-test")
	symbolService := tradingsymbol.NewContractTradingSymbolService(symbolRepository, candleRepository, lookupProxy, now)
	symbolController := tradingsymbol.NewContractTradingSymbolHandler(
		tradingsymbol.NewContractTradingSymbolApplication(symbolService))
	watchlistController := controller.NewContractWatchlistController(
		application.NewContractWatchlistApplication(
			symbolService,
			ingestionService,
			contractmarketdata.NewContractFundingRateService(
				settlementRepository, symbolRepository, fundingRateProxy, now, queryMaxResults),
			positionStatisticService,
			contractmarketdata.NewContractMaintenanceMarginTierService(
				contractmarketdata.NewMockContractMaintenanceMarginTierRepository(mockController), symbolRepository,
				tierProxy, now)))
	tierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).
		Return(nil, contractmarketdata.ErrContractAccountCredentialsMissing).AnyTimes()
	// Joining the watchlist also catches up funding rates and position statistics; these tests leave both empty.
	settlementRepository.EXPECT().FindLatest(gomock.Any(), gomock.Any()).
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil).AnyTimes()
	fundingRateProxy.EXPECT().FetchFundingRateSettlements(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, nil).AnyTimes()
	settlementRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Any()).Return(0, nil).AnyTimes()
	statisticRepository.EXPECT().FindLatest(gomock.Any(), gomock.Any()).
		Return(contractmarketdata.ContractPositionStatistic{}, false, nil).AnyTimes()
	statisticProxy.EXPECT().FetchPositionStatistics(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, nil).AnyTimes()
	statisticRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Any()).Return(0, nil).AnyTimes()

	requiresSignIn := testsupport.DoorOpenFor(t, testsupport.SignedInViewerID)
	engine := gin.New()
	engine.GET("/contract-trading-symbols", symbolController.ListContractTradingSymbols)
	engine.POST("/contract-watchlist", requiresSignIn, watchlistController.AddToWatchlist)
	engine.DELETE("/contract-watchlist/:symbol", requiresSignIn, watchlistController.RemoveFromWatchlist)

	return contractWatchlistRouterUnderTest{
		engine:           engine,
		candleRepository: candleRepository,
		symbolRepository: symbolRepository,
		marketDataProxy:  marketDataProxy,
		lookupProxy:      lookupProxy,
	}
}

func (fixture contractWatchlistRouterUnderTest) call(
	method string, target string, body string,
) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()
	fixture.engine.ServeHTTP(recorder, request)

	return recorder
}

func TestContractWatchlistResponses(t *testing.T) {
	t.Run("lists what the system knows about", func(t *testing.T) {
		fixture := newContractWatchlistRouterUnderTest(t)
		fixture.symbolRepository.EXPECT().FindAll(gomock.Any()).Return(
			[]tradingsymbol.ContractTradingSymbol{{Symbol: "BTCUSDT", IsWatched: true}}, nil)

		recorder := fixture.call(http.MethodGet, "/contract-trading-symbols", "")

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"symbol":"BTCUSDT"`)
		assert.Contains(t, recorder.Body.String(), `"isWatched":true`)
	})

	t.Run("reports storage failing as a bad gateway", func(t *testing.T) {
		fixture := newContractWatchlistRouterUnderTest(t)
		fixture.symbolRepository.EXPECT().FindAll(gomock.Any()).Return(nil, errWatchlistStorageUnreachable)

		recorder := fixture.call(http.MethodGet, "/contract-trading-symbols", "")

		assert.Equal(t, http.StatusBadGateway, recorder.Code)
	})

	t.Run("adds a listed contract and catches it up", func(t *testing.T) {
		fixture := newContractWatchlistRouterUnderTest(t)
		fixture.lookupProxy.EXPECT().LookUpSymbol(gomock.Any(), "BTCUSDT").
			Return(tradingsymbol.ContractSymbolListingVo{IsListed: true}, nil)
		fixture.symbolRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
		fixture.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(
			tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil).Times(3)
		fixture.candleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
			Return([]entities.KCandleContract{}, nil)
		fixture.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
			Return([]vo.ContractMarketKCandleVo{}, nil)

		recorder := fixture.call(http.MethodPost, "/contract-watchlist", `{"symbol":"BTCUSDT"}`)

		assert.Equal(t, http.StatusNoContent, recorder.Code)
	})

	t.Run("tells the three ways adding can fail apart", func(t *testing.T) {
		fixture := newContractWatchlistRouterUnderTest(t)
		fixture.lookupProxy.EXPECT().LookUpSymbol(gomock.Any(), "NOSUCHPAIR").
			Return(tradingsymbol.ContractSymbolListingVo{}, nil)
		fixture.lookupProxy.EXPECT().LookUpSymbol(gomock.Any(), "ETHUSDT").
			Return(tradingsymbol.ContractSymbolListingVo{}, errWatchlistStorageUnreachable)

		unlistedRecorder := fixture.call(http.MethodPost, "/contract-watchlist", `{"symbol":"NOSUCHPAIR"}`)
		unreachableRecorder := fixture.call(http.MethodPost, "/contract-watchlist", `{"symbol":"ETHUSDT"}`)
		blankRecorder := fixture.call(http.MethodPost, "/contract-watchlist", `{"symbol":"  "}`)
		unreadableRecorder := fixture.call(http.MethodPost, "/contract-watchlist", "not json")

		assert.Equal(t, http.StatusBadRequest, unlistedRecorder.Code)
		assert.Equal(t, http.StatusServiceUnavailable, unreachableRecorder.Code)
		assert.Equal(t, http.StatusBadRequest, blankRecorder.Code)
		assert.Equal(t, http.StatusBadRequest, unreadableRecorder.Code)
	})

	t.Run("stops following and answers the same when it already had", func(t *testing.T) {
		fixture := newContractWatchlistRouterUnderTest(t)
		fixture.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(
			tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil)
		fixture.symbolRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
		fixture.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "ETHUSDT").Return(
			tradingsymbol.ContractTradingSymbol{}, false, nil)

		watchedRecorder := fixture.call(http.MethodDelete, "/contract-watchlist/BTCUSDT", "")
		unwatchedRecorder := fixture.call(http.MethodDelete, "/contract-watchlist/ETHUSDT", "")

		assert.Equal(t, http.StatusNoContent, watchedRecorder.Code)
		assert.Equal(t, http.StatusNoContent, unwatchedRecorder.Code)
	})

	t.Run("reports removal failing as a bad gateway", func(t *testing.T) {
		fixture := newContractWatchlistRouterUnderTest(t)
		fixture.symbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(
			tradingsymbol.ContractTradingSymbol{}, false, errWatchlistStorageUnreachable)

		recorder := fixture.call(http.MethodDelete, "/contract-watchlist/BTCUSDT", "")

		assert.Equal(t, http.StatusBadGateway, recorder.Code)
	})
}

func TestChangingTheContractWatchlistRefusesAVisitor(t *testing.T) {
	testCases := []struct {
		method string
		target string
		body   string
	}{
		{method: http.MethodPost, target: "/contract-watchlist", body: `{"symbol":"BTCUSDT"}`},
		{method: http.MethodDelete, target: "/contract-watchlist/BTCUSDT"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.method+" "+testCase.target, func(t *testing.T) {
			fixture := newContractWatchlistRouterUnderTest(t)

			recorder := testsupport.RequestWithoutProof(fixture.engine, testCase.method, testCase.target, testCase.body)

			assert.Equal(t, http.StatusUnauthorized, recorder.Code)
		})
	}
}
