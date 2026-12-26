package controller_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

type tradingSymbolRouterUnderTest struct {
	engine                  *gin.Engine
	tradingSymbolRepository *mocks.MockITradingSymbolRepository
}

func newTradingSymbolRouterUnderTest(t *testing.T) tradingSymbolRouterUnderTest {
	gin.SetMode(gin.TestMode)
	mockController := gomock.NewController(t)
	tradingSymbolRepository := mocks.NewMockITradingSymbolRepository(mockController)

	tradingSymbolController := controller.NewTradingSymbolController(
		application.NewTradingSymbolApplication(
			service.NewTradingSymbolService(
				tradingSymbolRepository, mocks.NewMockIKCandleRepository(mockController),
				mocks.NewMockISymbolLookupProxy(mockController), tradingSymbolClockProxy(mockController),
				tradingSymbolMarketCatalog())))

	engine := gin.New()
	engine.GET("/trading-symbols", tradingSymbolController.ListTradingSymbols)

	return tradingSymbolRouterUnderTest{engine: engine, tradingSymbolRepository: tradingSymbolRepository}
}

func (fixture tradingSymbolRouterUnderTest) get() *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, "/trading-symbols", nil)
	recorder := httptest.NewRecorder()
	fixture.engine.ServeHTTP(recorder, request)

	return recorder
}

func TestListTradingSymbolsResponses(t *testing.T) {
	t.Run("returns the registered markets sorted by name", func(t *testing.T) {
		fixture := newTradingSymbolRouterUnderTest(t)
		fixture.tradingSymbolRepository.EXPECT().
			FindAll(gomock.Any()).Return([]entities.TradingSymbol{{Symbol: "BTCUSDT"}, {Symbol: "ETHUSDT"}, {Symbol: "XRPUSDT"}}, nil)

		recorder := fixture.get()

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Equal(t,
			`[{"symbol":"BTCUSDT","displayName":"","market":"crypto","isWatched":false,"isWithinTradingSession":true,"hasTradingSession":false,"hasLiveUpdates":true},{"symbol":"ETHUSDT","displayName":"","market":"crypto","isWatched":false,"isWithinTradingSession":true,"hasTradingSession":false,"hasLiveUpdates":true},{"symbol":"XRPUSDT","displayName":"","market":"crypto","isWatched":false,"isWithinTradingSession":true,"hasTradingSession":false,"hasLiveUpdates":true}]`,
			recorder.Body.String())
	})

	t.Run("returns an empty list when the system knows of no market at all", func(t *testing.T) {
		fixture := newTradingSymbolRouterUnderTest(t)
		fixture.tradingSymbolRepository.EXPECT().FindAll(gomock.Any()).Return([]entities.TradingSymbol{}, nil)

		recorder := fixture.get()

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Equal(t, "[]", recorder.Body.String())
	})

	t.Run("reports a storage failure as a bad gateway", func(t *testing.T) {
		fixture := newTradingSymbolRouterUnderTest(t)
		fixture.tradingSymbolRepository.EXPECT().FindAll(gomock.Any()).Return(nil, errors.New("storage unreachable"))

		recorder := fixture.get()

		assert.Equal(t, http.StatusBadGateway, recorder.Code)
	})
}

// Only a context cancelled at the request can prove the handler passes the request's own context through.
func TestTheRequestsOwnContextReachesStorage(t *testing.T) {
	fixture := newTradingSymbolRouterUnderTest(t)
	fixture.tradingSymbolRepository.EXPECT().FindAll(gomock.Any()).
		DoAndReturn(func(executionContext context.Context) ([]entities.TradingSymbol, error) {
			assert.ErrorIs(t, executionContext.Err(), context.Canceled)
			return []entities.TradingSymbol{}, nil
		})

	callerWentAway, abandonTheRequest := context.WithCancel(t.Context())
	abandonTheRequest()
	request := httptest.NewRequest(http.MethodGet, "/trading-symbols", nil).WithContext(callerWentAway)

	fixture.engine.ServeHTTP(httptest.NewRecorder(), request)
}

// tradingSymbolClockProxy stamps registrations with a fixed moment.
func tradingSymbolClockProxy(controller *gomock.Controller) *mocks.MockIClockProxy {
	clockProxy := mocks.NewMockIClockProxy(controller)
	clockProxy.EXPECT().Now().Return(time.Date(2026, 9, 7, 1, 0, 0, 0, time.UTC)).AnyTimes()

	return clockProxy
}

func tradingSymbolMarketCatalog() market.MarketCatalogDomain {
	return market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
		market.MarketCrypto: {},
	})
}
