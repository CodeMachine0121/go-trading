package watchlist

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type watchlistRouterUnderTest struct {
	engine                  *gin.Engine
	tradingSymbolRepository *tradingsymbol.MockTradingSymbolRepository
	kCandleRepository       *kcandle.MockKCandleRepository
	symbolLookupProxy       *tradingsymbol.MockSymbolLookupProxy
	marketDataProxy         *kcandle.MockMarketDataProxy
}

func newWatchlistRouterUnderTest(t *testing.T) watchlistRouterUnderTest {
	gin.SetMode(gin.TestMode)
	mockController := gomock.NewController(t)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	kCandleRepository := kcandle.NewMockKCandleRepository(mockController)
	symbolLookupProxy := tradingsymbol.NewMockSymbolLookupProxy(t)
	marketDataProxy := kcandle.NewMockMarketDataProxy(mockController)

	watchlistHandler := NewWatchlistHandler(
		NewWatchlistUseCase(
			tradingsymbol.NewTradingSymbolUseCase(
				tradingSymbolRepository, kCandleRepository,
				symbolLookupProxy, watchlistChangedAt,
				roundTheClockMarketCatalog()), kcandle.NewKCandleIngestionUseCase(
				kCandleRepository, kcandle.NewMockKCandleHistorySyncRunRepository(mockController), tradingSymbolRepository,
				marketDataProxy, watchlistChangedAt, testsupport.NeverSleeps(t),
				roundTheClockMarketCatalog(), 5, time.Hour, 2, "replica-under-test")))

	requiresSignIn := testsupport.DoorOpenFor(t, testsupport.SignedInViewerID)
	engine := gin.New()
	engine.POST("/watchlist", requiresSignIn, watchlistHandler.AddToWatchlist)
	engine.DELETE("/watchlist/:symbol", requiresSignIn, watchlistHandler.RemoveFromWatchlist)

	return watchlistRouterUnderTest{
		engine:                  engine,
		tradingSymbolRepository: tradingSymbolRepository,
		kCandleRepository:       kCandleRepository,
		symbolLookupProxy:       symbolLookupProxy,
		marketDataProxy:         marketDataProxy,
	}
}

// watchlistChangedAt is a fixed moment, so registration times are stated rather than read from the wall clock.
func watchlistChangedAt() time.Time {
	return time.Date(2026, 9, 7, 1, 0, 0, 0, time.UTC)
}

func roundTheClockMarketCatalog() market.MarketCatalogDomain {
	return market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
		market.MarketCrypto: {},
	})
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

			recorder := testsupport.RequestWithoutProof(fixture.engine, testCase.method, testCase.target, testCase.body)

			assert.Equal(t, http.StatusUnauthorized, recorder.Code)
		})
	}
}

func TestAnActivatedUserRemovesASymbolFromTheWatchlist(t *testing.T) {
	fixture := newWatchlistRouterUnderTest(t)
	fixture.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "ETHUSDT").
		Return(tradingsymbol.TradingSymbol{Symbol: "ETHUSDT", Market: string(market.MarketCrypto), IsWatched: true}, true, nil).Once()
	fixture.tradingSymbolRepository.EXPECT().
		Save(mock.Anything, tradingsymbol.TradingSymbol{Symbol: "ETHUSDT", Market: string(market.MarketCrypto), IsWatched: false}).
		Return(nil).Once()
	request := httptest.NewRequest(http.MethodDelete, "/watchlist/ETHUSDT", nil)
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()

	fixture.engine.ServeHTTP(recorder, request)

	assert.Equal(t, http.StatusNoContent, recorder.Code)
}

func TestAnActivatedUserAddsASymbolToTheWatchlist(t *testing.T) {
	fixture := newWatchlistRouterUnderTest(t)
	fixture.symbolLookupProxy.EXPECT().LookUpSymbol(mock.Anything, market.MarketCrypto, "ETHUSDT").
		Return(tradingsymbol.SymbolListingVo{IsListed: true}, nil).Once()
	fixture.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "ETHUSDT").
		Return(tradingsymbol.TradingSymbol{Symbol: "ETHUSDT", Market: string(market.MarketCrypto), IsWatched: true}, true, nil).
		Maybe()
	fixture.tradingSymbolRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, savedSymbol tradingsymbol.TradingSymbol) error {
			assert.True(t, savedSymbol.IsWatched)
			return nil
		}).Once()
	// Joining the watchlist catches the symbol up; the source has nothing new.
	fixture.kCandleRepository.EXPECT().FindLatest(gomock.Any(), "ETHUSDT", 1).Return([]kcandle.KCandle{}, nil)
	fixture.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).Return([]kcandle.MarketKCandleVo{}, nil)
	request := httptest.NewRequest(http.MethodPost, "/watchlist", strings.NewReader(`{"symbol":"ETHUSDT","market":"crypto"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()

	fixture.engine.ServeHTTP(recorder, request)

	assert.Equal(t, http.StatusNoContent, recorder.Code)
}

func TestAWatchlistChangeThatFailsSaysWhoseFaultItIs(t *testing.T) {
	testCases := []struct {
		name            string
		method          string
		target          string
		body            string
		expect          func(watchlistRouterUnderTest)
		expectedStatus  int
		expectedMessage string
	}{
		{
			name: "a body that is no JSON", method: http.MethodPost, target: "/watchlist", body: `{`,
			expectedStatus: http.StatusBadRequest, expectedMessage: "unexpected EOF",
		},
		{
			name: "a field of the wrong kind", method: http.MethodPost, target: "/watchlist", body: `{"symbol":1}`,
			expectedStatus:  http.StatusBadRequest,
			expectedMessage: "json: cannot unmarshal number into Go struct field WatchlistEntryRequest.symbol of type string",
		},
		{
			name: "a code the market does not list", method: http.MethodPost, target: "/watchlist",
			body: `{"symbol":"NOSUCH","market":"crypto"}`,
			expect: func(fixture watchlistRouterUnderTest) {
				fixture.symbolLookupProxy.EXPECT().LookUpSymbol(mock.Anything, market.MarketCrypto, "NOSUCH").
					Return(tradingsymbol.SymbolListingVo{}, nil).Once()
			},
			expectedStatus:  http.StatusBadRequest,
			expectedMessage: "trading symbol not found in market: NOSUCH 在 crypto 找不到這個代號",
		},
		{
			name: "a market that cannot be reached", method: http.MethodPost, target: "/watchlist",
			body: `{"symbol":"ETHUSDT","market":"crypto"}`,
			expect: func(fixture watchlistRouterUnderTest) {
				fixture.symbolLookupProxy.EXPECT().LookUpSymbol(mock.Anything, market.MarketCrypto, "ETHUSDT").
					Return(tradingsymbol.SymbolListingVo{}, errors.New("market unreachable")).Once()
			},
			expectedStatus:  http.StatusBadGateway,
			expectedMessage: "market data source unavailable: market unreachable",
		},
		{
			name: "removing while the watchlist cannot be read", method: http.MethodDelete, target: "/watchlist/ETHUSDT",
			expect: func(fixture watchlistRouterUnderTest) {
				fixture.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "ETHUSDT").
					Return(tradingsymbol.TradingSymbol{}, false, errors.New("database unreachable")).Once()
			},
			expectedStatus: http.StatusBadGateway, expectedMessage: "database unreachable",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newWatchlistRouterUnderTest(t)
			if testCase.expect != nil {
				testCase.expect(fixture)
			}
			request := httptest.NewRequest(testCase.method, testCase.target, strings.NewReader(testCase.body))
			request.Header.Set("Authorization", testsupport.SignedInProof)
			recorder := httptest.NewRecorder()

			fixture.engine.ServeHTTP(recorder, request)

			assert.Equal(t, testCase.expectedStatus, recorder.Code)
			assert.Equal(t, `{"message":"`+testCase.expectedMessage+`"}`, recorder.Body.String())
		})
	}
}
