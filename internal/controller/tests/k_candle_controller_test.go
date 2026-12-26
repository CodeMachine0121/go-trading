package controller_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/user"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
)

const queryMaxResults = 1000

func at(hour int, minute int) time.Time {
	return time.Date(2026, 8, 29, hour, minute, 0, 0, time.UTC)
}

func kCandleAt(openTime time.Time, closePrice string) entities.KCandle {
	return entities.KCandle{
		Symbol: "BTCUSDT", OpenTime: openTime,
		Open:  decimal.RequireFromString("100"),
		High:  decimal.RequireFromString("120"),
		Low:   decimal.RequireFromString("90"),
		Close: decimal.RequireFromString(closePrice),
	}
}

const validBody = `{"symbol":"BTCUSDT","openTime":"2026-08-29T09:00:00Z",
"open":"100","high":"120","low":"90","close":"120",
"volume":"11","quoteVolume":"1200","takerBuyBaseVolume":"5","takerBuyQuoteVolume":"600"}`

type routerUnderTest struct {
	engine            *gin.Engine
	kCandleRepository *mocks.MockIKCandleRepository
}

func newRouterUnderTest(t *testing.T) routerUnderTest {
	gin.SetMode(gin.TestMode)
	mockController := gomock.NewController(t)
	kCandleRepository := mocks.NewMockIKCandleRepository(mockController)
	clockProxy := mocks.NewMockIClockProxy(mockController)
	clockProxy.EXPECT().Now().Return(at(12, 0)).AnyTimes()
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(mockController)
	// 這份測試的每一檔都全天候交易，所以每一分鐘都算數。
	tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).AnyTimes()
	tradingSymbolRepository.EXPECT().RegisterAll(gomock.Any(), gomock.Any()).
		Return(nil).AnyTimes()

	kCandleController := controller.NewKCandleController(application.NewKCandleApplication(
		service.NewKCandleService(
			kCandleRepository, mocks.NewMockIKCandleSummaryDayRepository(mockController), tradingSymbolRepository, clockProxy, cryptoOnlyCatalog(), queryMaxResults, nil)))

	requiresSignIn := testsupport.DoorOpenFor(t, testsupport.SignedInViewerID)
	engine := gin.New()
	engine.POST("/k-candles", requiresSignIn, kCandleController.CreateKCandle)
	engine.GET("/k-candles", kCandleController.GetKCandlesInRange)
	engine.GET("/k-candles/series", kCandleController.GetKCandleSeries)
	engine.GET("/k-candles/:symbol/:openTime", kCandleController.GetKCandle)
	engine.PUT("/k-candles/:symbol/:openTime", requiresSignIn, kCandleController.UpdateKCandle)
	engine.DELETE("/k-candles/:symbol/:openTime", requiresSignIn, kCandleController.DeleteKCandle)

	return routerUnderTest{engine: engine, kCandleRepository: kCandleRepository}
}

func (fixture routerUnderTest) call(method string, target string, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()
	fixture.engine.ServeHTTP(recorder, request)
	return recorder
}

func TestCreateKCandleResponses(t *testing.T) {
	t.Run("reports success and echoes the stored candle", func(t *testing.T) {
		fixture := newRouterUnderTest(t)
		fixture.kCandleRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(kCandleAt(at(9, 0), "120"), nil)

		recorder := fixture.call(http.MethodPost, "/k-candles", validBody)

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"symbol":"BTCUSDT"`)
		assert.Contains(t, recorder.Body.String(), `"close":"120"`)
	})

	t.Run("reports a broken rule as a bad request naming the rule", func(t *testing.T) {
		fixture := newRouterUnderTest(t)
		offMarkBody := strings.Replace(validBody, "T09:00:00Z", "T09:03:30Z", 1)

		recorder := fixture.call(http.MethodPost, "/k-candles", offMarkBody)

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "起始時間必須落在1分鐘刻度上")
	})

	t.Run("reports unreadable input as a bad request", func(t *testing.T) {
		fixture := newRouterUnderTest(t)

		recorder := fixture.call(http.MethodPost, "/k-candles", `{"openTime":"not a time"}`)

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
	})

	t.Run("reports a storage failure as a bad gateway", func(t *testing.T) {
		fixture := newRouterUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			Save(gomock.Any(), gomock.Any()).
			Return(entities.KCandle{}, errors.New("storage unreachable"))

		recorder := fixture.call(http.MethodPost, "/k-candles", validBody)

		assert.Equal(t, http.StatusBadGateway, recorder.Code)
	})
}

func TestGetKCandlesInRangeResponses(t *testing.T) {
	t.Run("returns the candles found in the range", func(t *testing.T) {
		fixture := newRouterUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), queryMaxResults+1).
			Return([]entities.KCandle{kCandleAt(at(9, 0), "100")}, nil)

		recorder := fixture.call(http.MethodGet,
			"/k-candles?symbol=BTCUSDT&startTime=2026-08-29T09:00:00Z&endTime=2026-08-29T09:10:00Z", "")

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"openTime":"2026-08-29T09:00:00Z"`)
	})

	t.Run("returns an empty list when the range holds nothing", func(t *testing.T) {
		fixture := newRouterUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), queryMaxResults+1).
			Return([]entities.KCandle{}, nil)

		recorder := fixture.call(http.MethodGet,
			"/k-candles?symbol=BTCUSDT&startTime=2026-08-29T11:00:00Z&endTime=2026-08-29T12:00:00Z", "")

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Equal(t, "[]", recorder.Body.String())
	})

	t.Run("reports a missing trading symbol as a bad request", func(t *testing.T) {
		fixture := newRouterUnderTest(t)

		recorder := fixture.call(http.MethodGet,
			"/k-candles?startTime=2026-08-29T09:00:00Z&endTime=2026-08-29T09:10:00Z", "")

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "必須指定交易標的")
	})

	t.Run("reports an unreadable time as a bad request", func(t *testing.T) {
		fixture := newRouterUnderTest(t)

		recorder := fixture.call(http.MethodGet, "/k-candles?symbol=BTCUSDT&startTime=yesterday&endTime=today", "")

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "startTime")
	})

	t.Run("reports an unreadable end time as a bad request", func(t *testing.T) {
		fixture := newRouterUnderTest(t)

		recorder := fixture.call(http.MethodGet,
			"/k-candles?symbol=BTCUSDT&startTime=2026-08-29T09:00:00Z&endTime=today", "")

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "endTime")
	})
}

func TestGetKCandleSeriesResponses(t *testing.T) {
	t.Run("returns the merged series and names the interval it was cut at", func(t *testing.T) {
		fixture := newRouterUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return([]entities.KCandle{kCandleAt(at(9, 0), "100"), kCandleAt(at(9, 55), "150")}, nil)

		recorder := fixture.call(http.MethodGet,
			"/k-candles/series?symbol=BTCUSDT&startTime=2026-08-29T09:00:00Z"+
				"&endTime=2026-08-29T09:59:00Z&interval=1h", "")

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"interval":"1h"`)
		assert.Contains(t, recorder.Body.String(), `"openTime":"2026-08-29T09:00:00Z"`)
		assert.Contains(t, recorder.Body.String(), `"close":"150"`)
	})

	t.Run("returns an empty series when the range holds nothing", func(t *testing.T) {
		fixture := newRouterUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return([]entities.KCandle{}, nil)

		recorder := fixture.call(http.MethodGet,
			"/k-candles/series?symbol=BTCUSDT&startTime=2026-08-29T09:00:00Z"+
				"&endTime=2026-08-29T09:59:00Z&interval=1h", "")

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"kCandles":[]`)
	})

	t.Run("naming nothing over ten minutes is chosen as one minute", func(t *testing.T) {
		// The coarseness is chosen, and ten minutes is short enough that the finest fits.
		fixture := newRouterUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return([]entities.KCandle{kCandleAt(at(9, 0), "100")}, nil)

		recorder := fixture.call(http.MethodGet,
			"/k-candles/series?symbol=BTCUSDT&startTime=2026-08-29T09:00:00Z&endTime=2026-08-29T09:10:00Z", "")

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"interval":"1m"`)
	})

	t.Run("naming nothing over a week is answered coarsely instead of refused", func(t *testing.T) {
		// This is a chart's request for the stretch the user is looking at.
		fixture := newRouterUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return([]entities.KCandle{kCandleAt(at(9, 0), "100")}, nil)

		recorder := fixture.call(http.MethodGet,
			"/k-candles/series?symbol=BTCUSDT"+
				"&startTime=2026-08-22T09:00:00Z&endTime=2026-08-29T09:00:00Z", "")

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"interval":"15m"`)
	})

	t.Run("naming a minute over a week is still refused", func(t *testing.T) {
		fixture := newRouterUnderTest(t)

		recorder := fixture.call(http.MethodGet,
			"/k-candles/series?symbol=BTCUSDT"+
				"&startTime=2026-08-22T09:00:00Z&endTime=2026-08-29T09:00:00Z&interval=1m", "")

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "時間區間過大")
	})

	t.Run("reports an interval nobody offers as a bad request", func(t *testing.T) {
		fixture := newRouterUnderTest(t)

		recorder := fixture.call(http.MethodGet,
			"/k-candles/series?symbol=BTCUSDT&startTime=2026-08-29T09:00:00Z"+
				"&endTime=2026-08-29T09:10:00Z&interval=7m", "")

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "彙總刻度只能是")
	})

	t.Run("reports a range cut into too many buckets as a bad request", func(t *testing.T) {
		fixture := newRouterUnderTest(t)

		recorder := fixture.call(http.MethodGet,
			"/k-candles/series?symbol=BTCUSDT&startTime=2026-08-29T00:00:00Z"+
				"&endTime=2026-09-01T11:25:00Z&interval=5m", "")

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "時間區間過大，請縮小區間")
	})

	t.Run("reports a missing trading symbol as a bad request", func(t *testing.T) {
		fixture := newRouterUnderTest(t)

		recorder := fixture.call(http.MethodGet,
			"/k-candles/series?startTime=2026-08-29T09:00:00Z&endTime=2026-08-29T09:10:00Z&interval=1h", "")

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "必須指定交易標的")
	})

	t.Run("reports an unreadable start time as a bad request", func(t *testing.T) {
		fixture := newRouterUnderTest(t)

		recorder := fixture.call(http.MethodGet, "/k-candles/series?symbol=BTCUSDT&startTime=yesterday", "")

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "startTime")
	})

	t.Run("reports an unreadable end time as a bad request", func(t *testing.T) {
		fixture := newRouterUnderTest(t)

		recorder := fixture.call(http.MethodGet,
			"/k-candles/series?symbol=BTCUSDT&startTime=2026-08-29T09:00:00Z&endTime=today", "")

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "endTime")
	})

	t.Run("reports a storage failure as a bad gateway", func(t *testing.T) {
		fixture := newRouterUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			Return(nil, errors.New("storage unreachable"))

		recorder := fixture.call(http.MethodGet,
			"/k-candles/series?symbol=BTCUSDT&startTime=2026-08-29T09:00:00Z"+
				"&endTime=2026-08-29T09:10:00Z&interval=1h", "")

		assert.Equal(t, http.StatusBadGateway, recorder.Code)
	})
}

func TestNamedKCandleResponses(t *testing.T) {
	t.Run("returns the named candle", func(t *testing.T) {
		fixture := newRouterUnderTest(t)
		fixture.kCandleRepository.EXPECT().FindOne(gomock.Any(), "BTCUSDT", at(9, 0)).Return(kCandleAt(at(9, 0), "110"), nil)

		recorder := fixture.call(http.MethodGet, "/k-candles/BTCUSDT/2026-08-29T09:00:00Z", "")

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"close":"110"`)
	})

	t.Run("reports a candle that does not exist as not found", func(t *testing.T) {
		fixture := newRouterUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindOne(gomock.Any(), "BTCUSDT", at(9, 0)).
			Return(entities.KCandle{}, domains.ErrKCandleNotFound)

		recorder := fixture.call(http.MethodGet, "/k-candles/BTCUSDT/2026-08-29T09:00:00Z", "")

		assert.Equal(t, http.StatusNotFound, recorder.Code)
	})

	t.Run("reports an unreadable open time in the path as a bad request", func(t *testing.T) {
		fixture := newRouterUnderTest(t)

		recorder := fixture.call(http.MethodGet, "/k-candles/BTCUSDT/yesterday", "")

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "openTime")
	})

	t.Run("updates the named candle", func(t *testing.T) {
		fixture := newRouterUnderTest(t)
		fixture.kCandleRepository.EXPECT().Update(gomock.Any(), gomock.Any()).Return(kCandleAt(at(9, 0), "120"), nil)

		recorder := fixture.call(http.MethodPut, "/k-candles/BTCUSDT/2026-08-29T09:00:00Z", validBody)

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"close":"120"`)
	})

	t.Run("takes the candle it updates from the path, not the body", func(t *testing.T) {
		fixture := newRouterUnderTest(t)
		bodyWithoutIdentity := `{"open":"100","high":"120","low":"90","close":"120",
"volume":"11","quoteVolume":"1200","takerBuyBaseVolume":"5","takerBuyQuoteVolume":"600"}`
		fixture.kCandleRepository.EXPECT().
			Update(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, kCandle entities.KCandle) (entities.KCandle, error) {
				assert.Equal(t, "BTCUSDT", kCandle.Symbol)
				assert.Equal(t, at(9, 0), kCandle.OpenTime)
				return kCandleAt(at(9, 0), "120"), nil
			})

		recorder := fixture.call(http.MethodPut, "/k-candles/BTCUSDT/2026-08-29T09:00:00Z", bodyWithoutIdentity)

		assert.Equal(t, http.StatusOK, recorder.Code)
	})

	t.Run("reports updating a candle that does not exist as not found", func(t *testing.T) {
		fixture := newRouterUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			Update(gomock.Any(), gomock.Any()).
			Return(entities.KCandle{}, domains.ErrKCandleNotFound)

		recorder := fixture.call(http.MethodPut, "/k-candles/BTCUSDT/2026-08-29T09:00:00Z", validBody)

		assert.Equal(t, http.StatusNotFound, recorder.Code)
	})

	t.Run("refuses an update that would move the candle to another open time", func(t *testing.T) {
		fixture := newRouterUnderTest(t)
		movingBody := strings.Replace(validBody, "T09:00:00Z", "T09:05:00Z", 1)

		recorder := fixture.call(http.MethodPut, "/k-candles/BTCUSDT/2026-08-29T09:00:00Z", movingBody)

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "不得更換交易標的與起始時間")
	})

	t.Run("refuses an update that would move the candle to another trading symbol", func(t *testing.T) {
		fixture := newRouterUnderTest(t)
		movingBody := strings.Replace(validBody, `"symbol":"BTCUSDT"`, `"symbol":"ETHUSDT"`, 1)

		recorder := fixture.call(http.MethodPut, "/k-candles/BTCUSDT/2026-08-29T09:00:00Z", movingBody)

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "不得更換交易標的與起始時間")
	})

	t.Run("reports unreadable input on update as a bad request", func(t *testing.T) {
		fixture := newRouterUnderTest(t)

		recorder := fixture.call(http.MethodPut, "/k-candles/BTCUSDT/2026-08-29T09:00:00Z", `{"open":`)

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
	})

	t.Run("reports an unreadable open time on update as a bad request", func(t *testing.T) {
		fixture := newRouterUnderTest(t)

		recorder := fixture.call(http.MethodPut, "/k-candles/BTCUSDT/yesterday", validBody)

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
	})

	t.Run("removes the named candle and returns no content", func(t *testing.T) {
		fixture := newRouterUnderTest(t)
		fixture.kCandleRepository.EXPECT().Delete(gomock.Any(), "BTCUSDT", at(9, 0)).Return(nil)

		recorder := fixture.call(http.MethodDelete, "/k-candles/BTCUSDT/2026-08-29T09:00:00Z", "")

		assert.Equal(t, http.StatusNoContent, recorder.Code)
	})

	t.Run("reports deleting a candle that does not exist as not found", func(t *testing.T) {
		fixture := newRouterUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			Delete(gomock.Any(), "BTCUSDT", at(9, 0)).
			Return(domains.ErrKCandleNotFound)

		recorder := fixture.call(http.MethodDelete, "/k-candles/BTCUSDT/2026-08-29T09:00:00Z", "")

		assert.Equal(t, http.StatusNotFound, recorder.Code)
	})

	t.Run("reports an unreadable open time on delete as a bad request", func(t *testing.T) {
		fixture := newRouterUnderTest(t)

		recorder := fixture.call(http.MethodDelete, "/k-candles/BTCUSDT/yesterday", "")

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
	})
}

// Refused for the same reason as a strategy script name: reaching the database it would surface as a storage failure.
func TestKCandleRouterRefusesATradingSymbolThatCannotBeStored(t *testing.T) {
	// No expectation is set on the repository: nothing may reach storage.
	fixture := newRouterUnderTest(t)

	recorder := fixture.call(http.MethodPost, "/k-candles",
		`{"symbol":"BTC\u0000USDT","openTime":"2026-08-30T09:00:00Z","open":"100","high":"120",`+
			`"low":"90","close":"110","volume":"11","quoteVolume":"1200",`+
			`"takerBuyBaseVolume":"5","takerBuyQuoteVolume":"600"}`)

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "NUL")
}

// Reads and deletes name a symbol too, and PostgreSQL rejects a NUL as a broken encoding that surfaces as a server failure.
func TestKCandleRouterRefusesAnUnstorableSymbolOnEveryWayIn(t *testing.T) {
	const nulSymbol = "%00"

	testCases := []struct {
		name   string
		method string
		target string
	}{
		{
			name:   "reading a range",
			method: http.MethodGet,
			target: "/k-candles?symbol=" + nulSymbol +
				"&startTime=2026-08-30T09:00:00Z&endTime=2026-08-30T10:00:00Z",
		},
		{
			name:   "reading an aggregated series",
			method: http.MethodGet,
			target: "/k-candles/series?symbol=" + nulSymbol +
				"&startTime=2026-08-30T09:00:00Z&endTime=2026-08-30T10:00:00Z&interval=1h",
		},
		{
			name:   "reading one candle",
			method: http.MethodGet,
			target: "/k-candles/" + nulSymbol + "/2026-08-30T09:00:00Z",
		},
		{
			name:   "deleting one candle",
			method: http.MethodDelete,
			target: "/k-candles/" + nulSymbol + "/2026-08-30T09:00:00Z",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			// No expectation is set on the repository: nothing may reach storage.
			fixture := newRouterUnderTest(t)

			recorder := fixture.call(testCase.method, testCase.target, "")

			assert.Equal(t, http.StatusBadRequest, recorder.Code)
			assert.Contains(t, recorder.Body.String(), "NUL")
		})
	}
}

// cryptoOnlyCatalog trades around the clock, keeping market-hours effects out of these tests.
func cryptoOnlyCatalog() market.MarketCatalogDomain {
	return market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}})
}

// 呼叫端說「我最多擺得下幾根」時，由系統挑刻度並在回覆裡說出挑了哪一種。
func TestGetKCandleSeriesLetsTheMarketChooseHowLongOneCandleCovers(t *testing.T) {
	t.Run("說得出擺得下幾根就由系統挑，回覆說出挑到的那一種", func(t *testing.T) {
		fixture := newRouterUnderTest(t)
		// 全天候市場的兩小時：一分鐘 120 根擺得下 400 根，加上多留的一格。
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), 121).
			Return([]entities.KCandle{}, nil)

		recorder := fixture.call(http.MethodGet,
			"/k-candles/series?symbol=BTCUSDT&startTime=2026-09-07T01:00:00Z"+
				"&endTime=2026-09-07T03:00:00Z&displayableCandleCount=400", "")

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"interval":"1m"`)
	})

	t.Run("兩種問法都給就回 400", func(t *testing.T) {
		fixture := newRouterUnderTest(t)

		recorder := fixture.call(http.MethodGet,
			"/k-candles/series?symbol=BTCUSDT&startTime=2026-09-07T01:00:00Z"+
				"&endTime=2026-09-07T03:00:00Z&interval=5m&displayableCandleCount=400", "")

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "只能挑一種")
	})

	t.Run("擺得下的根數不是整數就回 400，並指名是哪一格", func(t *testing.T) {
		fixture := newRouterUnderTest(t)

		recorder := fixture.call(http.MethodGet,
			"/k-candles/series?symbol=BTCUSDT&startTime=2026-09-07T01:00:00Z"+
				"&endTime=2026-09-07T03:00:00Z&displayableCandleCount=四百", "")

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"field":"displayableCandleCount"`)
	})

	t.Run("擺得下零根就回 400——那與沒說是兩件事", func(t *testing.T) {
		fixture := newRouterUnderTest(t)

		recorder := fixture.call(http.MethodGet,
			"/k-candles/series?symbol=BTCUSDT&startTime=2026-09-07T01:00:00Z"+
				"&endTime=2026-09-07T03:00:00Z&displayableCandleCount=0", "")

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "可顯示根數必須大於零")
	})

	t.Run("什麼都不說仍然是一分鐘", func(t *testing.T) {
		fixture := newRouterUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindInRange(gomock.Any(), gomock.Any(), 121).
			Return([]entities.KCandle{}, nil)

		recorder := fixture.call(http.MethodGet,
			"/k-candles/series?symbol=BTCUSDT&startTime=2026-09-07T01:00:00Z"+
				"&endTime=2026-09-07T03:00:00Z", "")

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"interval":"1m"`)
	})
}

func TestChangingAKCandleRefusesAVisitor(t *testing.T) {
	testCases := []struct {
		name   string
		method string
		target string
		body   string
	}{
		{name: "create", method: http.MethodPost, target: "/k-candles", body: validBody},
		{name: "update", method: http.MethodPut, target: "/k-candles/BTCUSDT/2026-08-29T09:00:00Z", body: validBody},
		{name: "delete", method: http.MethodDelete, target: "/k-candles/BTCUSDT/2026-08-29T09:00:00Z"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			// No storage expectation is set, so any write that slipped through fails the test.
			fixture := newRouterUnderTest(t)

			recorder := requestWithoutProof(fixture.engine, testCase.method, testCase.target, testCase.body)

			assert.Equal(t, http.StatusUnauthorized, recorder.Code)
			assert.Contains(t, recorder.Body.String(), user.ErrAuthenticationRequired.Error())
		})
	}
}
