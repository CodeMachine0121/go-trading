package kcandle

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type backfillRouterUnderTest struct {
	engine                  *gin.Engine
	tradingSymbolRepository *tradingsymbol.MockTradingSymbolRepository
	kCandleRepository       *MockKCandleRepository
	marketDataProxy         *MockMarketDataProxy
}

// newBackfillRouterUnderTest wires the real use cases, mocking only storage and the market source.
func newBackfillRouterUnderTest(t *testing.T) backfillRouterUnderTest {
	gin.SetMode(gin.TestMode)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	kCandleRepository := NewMockKCandleRepository(t)
	marketDataProxy := NewMockMarketDataProxy(t)
	now := func() time.Time { return time.Date(2026, 9, 7, 1, 0, 0, 0, time.UTC) }

	backfillHandler := NewKCandleBackfillHandler(
		NewKCandleIngestionUseCase(
			kCandleRepository, NewMockKCandleHistorySyncRunRepository(t), tradingSymbolRepository, marketDataProxy, now, testsupport.NeverSleeps(t),
			market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
				market.MarketCrypto: {},
			}), 5, time.Hour, 2, "replica-under-test"))

	engine := gin.New()
	engine.POST("/k-candles/backfill", testsupport.DoorOpenFor(t, testsupport.SignedInViewerID), backfillHandler.CatchUpSymbol)

	return backfillRouterUnderTest{
		engine:                  engine,
		tradingSymbolRepository: tradingSymbolRepository,
		kCandleRepository:       kCandleRepository,
		marketDataProxy:         marketDataProxy,
	}
}

func (b backfillRouterUnderTest) post(body string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(
		http.MethodPost, "/k-candles/backfill", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", testsupport.SignedInProof)
	b.engine.ServeHTTP(recorder, request)

	return recorder
}

func TestKCandleBackfillHandler_CatchingUpASymbolReportsWhatItCollected(t *testing.T) {
	underTest := newBackfillRouterUnderTest(t)
	underTest.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").Return(
		tradingsymbol.TradingSymbol{
			Symbol: "BTCUSDT", Market: string(market.MarketCrypto), IsWatched: true,
		}, true, nil).Once()
	underTest.kCandleRepository.EXPECT().ListLatest(mock.Anything, "BTCUSDT", 1).
		Return([]KCandle{}, nil).Once()
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
		Return([]MarketKCandleVo{}, nil).Once()

	response := underTest.post(`{"symbol":"BTCUSDT"}`)

	// The wire field names are the contract, so the whole body is pinned.
	assert.Equal(t, http.StatusOK, response.Code)
	assert.JSONEq(t, `{"symbolReports":[{"symbol":"BTCUSDT","market":"crypto","wasAsked":true,"storedCount":0,"skippedCount":0,"skippedKCandles":[],"skippedKCandlesTruncated":false,"fetchFailureReason":""}]}`, response.Body.String())
}

func TestKCandleBackfillHandler_CatchingUpAnswersWithASkippedListEvenWhenTheSourceWillNotAnswer(t *testing.T) {
	// The skipped list must be [] rather than null on this path, where callers actually count it.
	underTest := newBackfillRouterUnderTest(t)
	underTest.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").Return(
		tradingsymbol.TradingSymbol{
			Symbol: "BTCUSDT", Market: string(market.MarketCrypto), IsWatched: true,
		}, true, nil).Once()
	underTest.kCandleRepository.EXPECT().ListLatest(mock.Anything, "BTCUSDT", 1).
		Return([]KCandle{}, nil).Once()
	underTest.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
		Return(nil, errors.New("source unavailable")).Once()

	response := underTest.post(`{"symbol":"BTCUSDT"}`)

	assert.Equal(t, http.StatusOK, response.Code)
	assert.JSONEq(t, `{"symbolReports":[{"symbol":"BTCUSDT","market":"crypto","wasAsked":false,"storedCount":0,"skippedCount":0,"skippedKCandles":[],"skippedKCandlesTruncated":false,"fetchFailureReason":"source unavailable"}]}`, response.Body.String())
}

func TestKCandleBackfillHandler_CatchingUpASymbolNobodyRegisteredIsAnsweredAsNotFound(t *testing.T) {
	// An unknown symbol is the caller's to fix, so it must not look like an unavailable source.
	underTest := newBackfillRouterUnderTest(t)
	underTest.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "9999").
		Return(tradingsymbol.TradingSymbol{}, false, nil).Once()

	response := underTest.post(`{"symbol":"9999"}`)

	assert.Equal(t, http.StatusNotFound, response.Code)
}

func TestKCandleBackfillHandler_CatchingUpWithNoSymbolNamedIsRefusedAsTheCallersMistake(t *testing.T) {
	underTest := newBackfillRouterUnderTest(t)

	response := underTest.post(`{"symbol":"  "}`)

	assert.Equal(t, http.StatusBadRequest, response.Code)
}

func TestKCandleBackfillHandler_CatchingUpIsAnsweredAsThisSystemsFaultWhenStorageWillNotAnswer(t *testing.T) {
	// The request is valid and worth retrying, so it must not be answered as a client error.
	underTest := newBackfillRouterUnderTest(t)
	underTest.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").
		Return(tradingsymbol.TradingSymbol{}, false, errors.New("storage unreachable")).Once()

	response := underTest.post(`{"symbol":"BTCUSDT"}`)

	assert.Equal(t, http.StatusBadGateway, response.Code)
}

func TestKCandleBackfillHandler_CatchingUpRefusesAVisitorWithoutAskingTheSource(t *testing.T) {
	underTest := newBackfillRouterUnderTest(t)

	response := testsupport.RequestWithoutProof(underTest.engine, http.MethodPost, "/k-candles/backfill", `{"symbol":"BTCUSDT"}`)

	assert.Equal(t, http.StatusUnauthorized, response.Code)
}
