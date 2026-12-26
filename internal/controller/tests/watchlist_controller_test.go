package controller_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type watchlistRouterUnderTest struct {
	engine                  *gin.Engine
	tradingSymbolRepository *tradingsymbol.MockTradingSymbolRepository
	kCandleRepository       *mocks.MockIKCandleRepository
	symbolLookupProxy       *tradingsymbol.MockSymbolLookupProxy
	marketDataProxy         *mocks.MockIMarketDataProxy
}

func newWatchlistRouterUnderTest(t *testing.T) watchlistRouterUnderTest {
	gin.SetMode(gin.TestMode)
	mockController := gomock.NewController(t)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(mockController)
	kCandleRepository := mocks.NewMockIKCandleRepository(mockController)
	symbolLookupProxy := tradingsymbol.NewMockSymbolLookupProxy(mockController)
	marketDataProxy := mocks.NewMockIMarketDataProxy(mockController)

	watchlistController := controller.NewWatchlistController(
		application.NewWatchlistApplication(
			tradingsymbol.NewTradingSymbolService(
				tradingSymbolRepository, kCandleRepository,
				symbolLookupProxy, watchlistNow,
				watchlistMarketCatalog()), service.NewKCandleIngestionService(
				kCandleRepository, mocks.NewMockIKCandleHistorySyncRunRepository(mockController), tradingSymbolRepository,
				marketDataProxy, watchlistClockProxy(mockController),
				watchlistMarketCatalog(), 5, time.Hour, 2, "replica-under-test")))

	requiresSignIn := testsupport.DoorOpenFor(t, testsupport.SignedInViewerID)
	engine := gin.New()
	engine.POST("/watchlist", requiresSignIn, watchlistController.AddToWatchlist)
	engine.DELETE("/watchlist/:symbol", requiresSignIn, watchlistController.RemoveFromWatchlist)

	return watchlistRouterUnderTest{
		engine:                  engine,
		tradingSymbolRepository: tradingSymbolRepository,
		kCandleRepository:       kCandleRepository,
		symbolLookupProxy:       symbolLookupProxy,
		marketDataProxy:         marketDataProxy,
	}
}

// watchlistNow is a fixed moment, so registration times are stated rather than read from the wall clock.
func watchlistNow() time.Time {
	return time.Date(2026, 9, 7, 1, 0, 0, 0, time.UTC)
}

func watchlistMarketCatalog() market.MarketCatalogDomain {
	return market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
		market.MarketCrypto: {},
	})
}

// watchlistClockProxy stamps registrations with a fixed moment.
func watchlistClockProxy(controller *gomock.Controller) *mocks.MockIClockProxy {
	clockProxy := mocks.NewMockIClockProxy(controller)
	clockProxy.EXPECT().Now().Return(watchlistNow()).AnyTimes()

	return clockProxy
}

func TestChangingTheWatchlistRefusesAVisitor(t *testing.T) {
	testCases := []struct {
		name   string
		method string
		target string
		body   string
	}{
		{name: "adding", method: http.MethodPost, target: "/watchlist", body: `{"symbol":"ETHUSDT","market":"crypto"}`},
		{name: "removing", method: http.MethodDelete, target: "/watchlist/ETHUSDT"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			// No lookup or save expectation is set, so the watchlist cannot change unnoticed.
			fixture := newWatchlistRouterUnderTest(t)

			recorder := requestWithoutProof(fixture.engine, testCase.method, testCase.target, testCase.body)

			assert.Equal(t, http.StatusUnauthorized, recorder.Code)
		})
	}
}

func TestAnActivatedUserRemovesASymbolFromTheWatchlist(t *testing.T) {
	fixture := newWatchlistRouterUnderTest(t)
	fixture.tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "ETHUSDT").
		Return(tradingsymbol.TradingSymbol{Symbol: "ETHUSDT", Market: string(market.MarketCrypto), IsWatched: true}, true, nil)
	fixture.tradingSymbolRepository.EXPECT().
		Save(gomock.Any(), tradingsymbol.TradingSymbol{Symbol: "ETHUSDT", Market: string(market.MarketCrypto), IsWatched: false}).
		Return(nil)
	request := httptest.NewRequest(http.MethodDelete, "/watchlist/ETHUSDT", nil)
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()

	fixture.engine.ServeHTTP(recorder, request)

	assert.Equal(t, http.StatusNoContent, recorder.Code)
}

func TestAnActivatedUserAddsASymbolToTheWatchlist(t *testing.T) {
	fixture := newWatchlistRouterUnderTest(t)
	fixture.symbolLookupProxy.EXPECT().LookUpSymbol(gomock.Any(), market.MarketCrypto, "ETHUSDT").
		Return(tradingsymbol.SymbolListingVo{IsListed: true}, nil)
	fixture.tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "ETHUSDT").
		Return(tradingsymbol.TradingSymbol{Symbol: "ETHUSDT", Market: string(market.MarketCrypto), IsWatched: true}, true, nil).
		AnyTimes()
	fixture.tradingSymbolRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, savedSymbol tradingsymbol.TradingSymbol) error {
			assert.True(t, savedSymbol.IsWatched)
			return nil
		})
	// Joining the watchlist catches the symbol up; the source has nothing new.
	fixture.kCandleRepository.EXPECT().FindLatest(gomock.Any(), "ETHUSDT", 1).Return([]entities.KCandle{}, nil)
	fixture.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).Return([]vo.MarketKCandleVo{}, nil)
	request := httptest.NewRequest(http.MethodPost, "/watchlist", strings.NewReader(`{"symbol":"ETHUSDT","market":"crypto"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()

	fixture.engine.ServeHTTP(recorder, request)

	assert.Equal(t, http.StatusNoContent, recorder.Code)
}
