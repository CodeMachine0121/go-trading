package contractkcandle

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const contractLookbackCeilingDays = 3650

// errStorageUnreachable stands in for any downstream failure, which handlers must report as a bad gateway.
var errStorageUnreachable = errors.New("storage unreachable")

const validContractBody = `{"symbol":"BTCUSDT","openTime":"2026-08-29T09:00:00Z",
"open":"100","high":"120","low":"90","close":"120",
"volume":"11","quoteVolume":"1200","takerBuyBaseVolume":"5","takerBuyQuoteVolume":"600",
"tradeCount":7,"markOpen":"101","markHigh":"121","markLow":"91","markClose":"111",
"indexOpen":"102","indexHigh":"122","indexLow":"92","indexClose":"112",
"premiumIndexOpen":"-0.0001","premiumIndexHigh":"0.0002","premiumIndexLow":"-0.0003","premiumIndexClose":"0.0001"}`

func contractCandleAt(openTime time.Time, closePrice string) ContractKCandle {
	return ContractKCandle{
		Symbol: "BTCUSDT", OpenTime: openTime,
		Open:       decimal.RequireFromString("100"),
		High:       decimal.RequireFromString("120"),
		Low:        decimal.RequireFromString("90"),
		Close:      decimal.RequireFromString(closePrice),
		MarkClose:  decimal.RequireFromString("111"),
		TradeCount: 7,
	}
}

type contractRouterUnderTest struct {
	engine            *gin.Engine
	candleRepository  *MockContractKCandleRepository
	symbolRepository  *tradingsymbol.MockContractTradingSymbolRepository
	syncRunRepository *MockContractKCandleHistorySyncRunRepository
	marketDataProxy   *MockContractMarketDataProxy
}

func newContractRouterUnderTest(t *testing.T) contractRouterUnderTest {
	gin.SetMode(gin.TestMode)
	candleRepository := NewMockContractKCandleRepository(t)
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(t)
	syncRunRepository := NewMockContractKCandleHistorySyncRunRepository(t)
	marketDataProxy := NewMockContractMarketDataProxy(t)
	statisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(t)
	now := func() time.Time { return at(12, 0) }

	// History sync also fills position statistics; these tests are about candles, so the archive is empty.
	archiveProxy := contractmarketdata.NewMockContractPositionStatisticArchiveProxy(t)
	archiveProxy.EXPECT().FetchDailyPositionStatistics(mock.Anything, mock.Anything, mock.Anything).
		Return(nil, false, nil).Maybe()
	statisticRepository.EXPECT().CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(0, nil).Maybe()
	positionStatisticUseCase := contractmarketdata.NewContractPositionStatisticUseCase(
		statisticRepository, symbolRepository,
		contractmarketdata.NewMockContractPositionStatisticProxy(t), archiveProxy, now, queryMaxResults)
	ingestionUseCase := NewContractKCandleIngestionUseCase(
		candleRepository, syncRunRepository, symbolRepository, marketDataProxy, now, testsupport.NeverSleeps(t),
		market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
		5, 24*time.Hour, positionStatisticUseCase, 2, "replica-under-test")

	candleHandler := NewContractKCandleHandler(
		NewContractKCandleUseCase(candleRepository, NewMockContractKCandleSummaryDayRepository(t), symbolRepository, now,
			market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}), queryMaxResults, nil))
	backfillHandler := NewContractKCandleBackfillHandler(ingestionUseCase)
	historySyncHandler := NewContractKCandleHistorySyncHandler(
		ingestionUseCase, contractLookbackCeilingDays)

	requiresSignIn := testsupport.DoorOpenFor(t, testsupport.SignedInViewerID)
	engine := gin.New()
	engine.POST("/contract-k-candles", requiresSignIn, candleHandler.Create)
	engine.GET("/contract-k-candles", candleHandler.ListInRange)
	engine.GET("/contract-k-candles/series", candleHandler.GetSeries)
	engine.POST("/contract-k-candles/backfill", requiresSignIn, backfillHandler.CatchUpSymbol)
	engine.POST("/contract-k-candles/history", requiresSignIn, historySyncHandler.StartSymbolHistorySync)
	engine.GET("/contract-k-candles/history/:id", requiresSignIn, historySyncHandler.GetSymbolHistorySync)
	engine.GET("/contract-k-candles/:symbol/:openTime", candleHandler.Get)
	engine.PUT("/contract-k-candles/:symbol/:openTime", requiresSignIn, candleHandler.Update)
	engine.DELETE("/contract-k-candles/:symbol/:openTime", requiresSignIn, candleHandler.Delete)

	return contractRouterUnderTest{
		engine:            engine,
		candleRepository:  candleRepository,
		symbolRepository:  symbolRepository,
		syncRunRepository: syncRunRepository,
		marketDataProxy:   marketDataProxy,
	}
}

func (c contractRouterUnderTest) call(
	method string, target string, body string,
) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()
	c.engine.ServeHTTP(recorder, request)

	return recorder
}

func TestContractKCandleHandler_ContractCandleWriteResponses(t *testing.T) {
	t.Run("stores a complete candle and echoes it back", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		fixture.candleRepository.EXPECT().Save(mock.Anything, mock.Anything).
			Return(contractCandleAt(at(9, 0), "120"), nil).Once()
		fixture.symbolRepository.EXPECT().
			RegisterAll(mock.Anything, []tradingsymbol.ContractTradingSymbol{{Symbol: "BTCUSDT"}}).
			Return(nil).Once()

		recorder := fixture.call(http.MethodPost, "/contract-k-candles", validContractBody)

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"markClose":"111"`)
		assert.Contains(t, recorder.Body.String(), `"tradeCount":7`)
	})

	t.Run("refuses a candle whose mark price was left out", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		withoutMarkPrice := strings.Replace(validContractBody, `,"markClose":"111"`, "", 1)

		recorder := fixture.call(http.MethodPost, "/contract-k-candles", withoutMarkPrice)

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "標記價格不得留白")
	})

	t.Run("refuses a candle whose index price was left out", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		withoutIndexPrice := strings.Replace(validContractBody, `"indexOpen":"102",`, "", 1)

		recorder := fixture.call(http.MethodPost, "/contract-k-candles", withoutIndexPrice)

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "指數價格必填")
	})

	t.Run("refuses a candle whose trade count was left out", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		withoutTradeCount := strings.Replace(validContractBody, `"tradeCount":7,`, "", 1)

		recorder := fixture.call(http.MethodPost, "/contract-k-candles", withoutTradeCount)

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "成交筆數不得留白")
	})

	t.Run("refuses a body it cannot read", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)

		recorder := fixture.call(http.MethodPost, "/contract-k-candles", "not json")

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
	})

	t.Run("reports storage failing as a bad gateway", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		fixture.candleRepository.EXPECT().Save(mock.Anything, mock.Anything).
			Return(ContractKCandle{}, errStorageUnreachable).Once()

		recorder := fixture.call(http.MethodPost, "/contract-k-candles", validContractBody)

		assert.Equal(t, http.StatusBadGateway, recorder.Code)
	})
}

func TestContractKCandleHandler_ContractCandleReadResponses(t *testing.T) {
	t.Run("reads a range earliest first", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		fixture.candleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
			Return([]ContractKCandle{contractCandleAt(at(9, 0), "120")}, nil).Once()

		recorder := fixture.call(http.MethodGet,
			"/contract-k-candles?symbol=BTCUSDT&startTime=2026-08-29T09:00:00Z&endTime=2026-08-29T09:05:00Z", "")

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"markClose":"111"`)
		// That candle was stored before the index price and premium index existed.
		assert.Contains(t, recorder.Body.String(), `"indexClose":null`)
		assert.Contains(t, recorder.Body.String(), `"premiumIndexClose":null`)
	})

	t.Run("hands a complete candle out with its index price and premium index", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		completeCandle := contractCandleAt(at(9, 0), "120")
		completeCandle.IndexOpen = decimal.NewNullDecimal(decimal.RequireFromString("102"))
		completeCandle.IndexHigh = decimal.NewNullDecimal(decimal.RequireFromString("122"))
		completeCandle.IndexLow = decimal.NewNullDecimal(decimal.RequireFromString("92"))
		completeCandle.IndexClose = decimal.NewNullDecimal(decimal.RequireFromString("112"))
		completeCandle.PremiumIndexOpen = decimal.NewNullDecimal(decimal.RequireFromString("-0.0001"))
		completeCandle.PremiumIndexHigh = decimal.NewNullDecimal(decimal.RequireFromString("0.0002"))
		completeCandle.PremiumIndexLow = decimal.NewNullDecimal(decimal.RequireFromString("-0.0003"))
		completeCandle.PremiumIndexClose = decimal.NewNullDecimal(decimal.RequireFromString("0.0001"))
		fixture.candleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
			Return([]ContractKCandle{completeCandle}, nil).Once()

		recorder := fixture.call(http.MethodGet,
			"/contract-k-candles?symbol=BTCUSDT&startTime=2026-08-29T09:00:00Z&endTime=2026-08-29T09:05:00Z", "")

		assert.Equal(t, http.StatusOK, recorder.Code)
		for _, figure := range []string{
			`"indexOpen":"102"`, `"indexHigh":"122"`, `"indexLow":"92"`, `"indexClose":"112"`,
			`"premiumIndexOpen":"-0.0001"`, `"premiumIndexHigh":"0.0002"`,
			`"premiumIndexLow":"-0.0003"`, `"premiumIndexClose":"0.0001"`,
		} {
			assert.Contains(t, recorder.Body.String(), figure)
		}
	})

	t.Run("refuses a time it cannot read", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)

		startRecorder := fixture.call(http.MethodGet,
			"/contract-k-candles?symbol=BTCUSDT&startTime=yesterday&endTime=2026-08-29T09:05:00Z", "")
		endRecorder := fixture.call(http.MethodGet,
			"/contract-k-candles?symbol=BTCUSDT&startTime=2026-08-29T09:00:00Z&endTime=tomorrow", "")
		openTimeRecorder := fixture.call(http.MethodGet, "/contract-k-candles/BTCUSDT/now", "")

		assert.Equal(t, http.StatusBadRequest, startRecorder.Code)
		assert.Equal(t, http.StatusBadRequest, endRecorder.Code)
		assert.Equal(t, http.StatusBadRequest, openTimeRecorder.Code)
	})

	t.Run("reports a candle nobody stored as not found", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		fixture.candleRepository.EXPECT().FindBySymbolAndOpenTime(mock.Anything, "BTCUSDT", at(9, 0)).
			Return(ContractKCandle{}, ErrContractKCandleNotFound).Once()

		recorder := fixture.call(http.MethodGet,
			"/contract-k-candles/BTCUSDT/2026-08-29T09:00:00Z", "")

		assert.Equal(t, http.StatusNotFound, recorder.Code)
	})

	t.Run("reads one stored candle", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		fixture.candleRepository.EXPECT().FindBySymbolAndOpenTime(mock.Anything, "BTCUSDT", at(9, 0)).
			Return(contractCandleAt(at(9, 0), "120"), nil).Once()

		recorder := fixture.call(http.MethodGet,
			"/contract-k-candles/BTCUSDT/2026-08-29T09:00:00Z", "")

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"close":"120"`)
	})
}

func TestContractKCandleHandler_ContractCandleUpdateAndDeleteResponses(t *testing.T) {
	t.Run("changes the candle the path names", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		fixture.candleRepository.EXPECT().Update(mock.Anything, mock.Anything).
			Return(contractCandleAt(at(9, 0), "120"), nil).Once()

		recorder := fixture.call(http.MethodPut,
			"/contract-k-candles/BTCUSDT/2026-08-29T09:00:00Z", validContractBody)

		assert.Equal(t, http.StatusOK, recorder.Code)
	})

	t.Run("refuses an update whose premium index was left out, without touching the candle", func(t *testing.T) {
		// No update is expected of storage: the candle keeps the figures it had.
		fixture := newContractRouterUnderTest(t)
		withoutPremiumIndex := strings.Replace(validContractBody, `,"premiumIndexClose":"0.0001"`, "", 1)

		recorder := fixture.call(http.MethodPut,
			"/contract-k-candles/BTCUSDT/2026-08-29T09:00:00Z", withoutPremiumIndex)

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "溢價指數必填")
	})

	t.Run("refuses a body naming another candle", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		movedSymbol := strings.Replace(validContractBody, "BTCUSDT", "ETHUSDT", 1)
		movedOpenTime := strings.Replace(validContractBody, "T09:00:00Z", "T09:01:00Z", 1)

		symbolRecorder := fixture.call(http.MethodPut,
			"/contract-k-candles/BTCUSDT/2026-08-29T09:00:00Z", movedSymbol)
		openTimeRecorder := fixture.call(http.MethodPut,
			"/contract-k-candles/BTCUSDT/2026-08-29T09:00:00Z", movedOpenTime)

		assert.Equal(t, http.StatusBadRequest, symbolRecorder.Code)
		assert.Contains(t, symbolRecorder.Body.String(), "不得更換交易標的與起始時間")
		assert.Equal(t, http.StatusBadRequest, openTimeRecorder.Code)
	})

	t.Run("refuses an update body it cannot read", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)

		badBodyRecorder := fixture.call(http.MethodPut,
			"/contract-k-candles/BTCUSDT/2026-08-29T09:00:00Z", "not json")
		badTimeRecorder := fixture.call(http.MethodPut,
			"/contract-k-candles/BTCUSDT/now", validContractBody)

		assert.Equal(t, http.StatusBadRequest, badBodyRecorder.Code)
		assert.Equal(t, http.StatusBadRequest, badTimeRecorder.Code)
	})

	t.Run("deletes the named candle and reports a missing one", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		fixture.candleRepository.EXPECT().Delete(mock.Anything, "BTCUSDT", at(9, 0)).Return(nil).Once()
		fixture.candleRepository.EXPECT().Delete(mock.Anything, "ETHUSDT", at(9, 0)).
			Return(ErrContractKCandleNotFound).Once()

		deletedRecorder := fixture.call(http.MethodDelete,
			"/contract-k-candles/BTCUSDT/2026-08-29T09:00:00Z", "")
		missingRecorder := fixture.call(http.MethodDelete,
			"/contract-k-candles/ETHUSDT/2026-08-29T09:00:00Z", "")
		badTimeRecorder := fixture.call(http.MethodDelete, "/contract-k-candles/BTCUSDT/now", "")

		assert.Equal(t, http.StatusNoContent, deletedRecorder.Code)
		assert.Equal(t, http.StatusNotFound, missingRecorder.Code)
		assert.Equal(t, http.StatusBadRequest, badTimeRecorder.Code)
	})
}

func TestContractKCandleHandler_ContractBackfillResponses(t *testing.T) {
	t.Run("catches one contract up", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		fixture.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").Return(
			tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil).Once()
		fixture.candleRepository.EXPECT().ListLatest(mock.Anything, "BTCUSDT", 1).
			Return([]ContractKCandle{}, nil).Once()
		fixture.marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
			Return([]ContractMarketKCandleVo{}, nil).Once()

		recorder := fixture.call(http.MethodPost, "/contract-k-candles/backfill", `{"symbol":"BTCUSDT"}`)

		assert.Equal(t, http.StatusOK, recorder.Code)
	})

	t.Run("tells an unregistered contract apart from a source that would not answer", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		fixture.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").Return(
			tradingsymbol.ContractTradingSymbol{}, false, nil).Once()
		fixture.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "ETHUSDT").Return(
			tradingsymbol.ContractTradingSymbol{}, false, errStorageUnreachable).Once()

		unregisteredRecorder := fixture.call(http.MethodPost,
			"/contract-k-candles/backfill", `{"symbol":"BTCUSDT"}`)
		brokenRecorder := fixture.call(http.MethodPost,
			"/contract-k-candles/backfill", `{"symbol":"ETHUSDT"}`)
		blankRecorder := fixture.call(http.MethodPost,
			"/contract-k-candles/backfill", `{"symbol":"  "}`)
		unreadableRecorder := fixture.call(http.MethodPost, "/contract-k-candles/backfill", "not json")

		assert.Equal(t, http.StatusNotFound, unregisteredRecorder.Code)
		assert.Equal(t, http.StatusBadGateway, brokenRecorder.Code)
		assert.Equal(t, http.StatusBadRequest, blankRecorder.Code)
		assert.Equal(t, http.StatusBadRequest, unreadableRecorder.Code)
	})
}

func TestContractKCandleHandler_ContractHistorySyncResponses(t *testing.T) {
	t.Run("accepts the request and answers with the run", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		fixture.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").Return(
			tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil).Once()
		fixture.syncRunRepository.EXPECT().CountRunning(mock.Anything).Return(0, nil).Maybe()
		fixture.syncRunRepository.EXPECT().Save(mock.Anything, mock.Anything).
			RunAndReturn(func(
				_ context.Context, syncRun ContractKCandleHistorySyncRun,
			) (ContractKCandleHistorySyncRun, error) {
				syncRun.ID = 5

				return syncRun, nil
			}).Maybe()
		fixture.candleRepository.EXPECT().
			CountInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(100000, nil).Maybe()

		recorder := fixture.call(http.MethodPost,
			"/contract-k-candles/history", `{"symbol":"BTCUSDT","lookbackDays":1}`)

		assert.Equal(t, http.StatusAccepted, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"status":"running"`)
	})

	t.Run("tells every way it can be refused apart", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		fixture.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "ETHUSDT").Return(
			tradingsymbol.ContractTradingSymbol{}, false, nil).Once()
		fixture.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "SOLUSDT").Return(
			tradingsymbol.ContractTradingSymbol{Symbol: "SOLUSDT", IsWatched: true}, true, nil).Once()
		fixture.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "XRPUSDT").Return(
			tradingsymbol.ContractTradingSymbol{Symbol: "XRPUSDT", IsWatched: true}, true, nil).Once()
		fixture.syncRunRepository.EXPECT().CountRunning(mock.Anything).Return(1, nil).Once()
		fixture.syncRunRepository.EXPECT().CountRunning(mock.Anything).Return(2, nil).Once()
		fixture.syncRunRepository.EXPECT().Save(mock.Anything, mock.Anything).Return(
			ContractKCandleHistorySyncRun{},
			kcandle.KCandleHistorySyncInProgress("SOLUSDT")).Once()

		lookbackRecorder := fixture.call(http.MethodPost,
			"/contract-k-candles/history", `{"symbol":"BTCUSDT","lookbackDays":0}`)
		blankRecorder := fixture.call(http.MethodPost,
			"/contract-k-candles/history", `{"symbol":"  ","lookbackDays":1}`)
		unregisteredRecorder := fixture.call(http.MethodPost,
			"/contract-k-candles/history", `{"symbol":"ETHUSDT","lookbackDays":1}`)
		inProgressRecorder := fixture.call(http.MethodPost,
			"/contract-k-candles/history", `{"symbol":"SOLUSDT","lookbackDays":1}`)
		everyPlaceTakenRecorder := fixture.call(http.MethodPost,
			"/contract-k-candles/history", `{"symbol":"XRPUSDT","lookbackDays":1}`)
		unreadableRecorder := fixture.call(http.MethodPost, "/contract-k-candles/history", "not json")

		assert.Equal(t, http.StatusBadRequest, lookbackRecorder.Code)
		assert.Equal(t, http.StatusBadRequest, blankRecorder.Code)
		assert.Equal(t, http.StatusNotFound, unregisteredRecorder.Code)
		assert.Equal(t, http.StatusConflict, inProgressRecorder.Code)
		assert.Equal(t, http.StatusTooManyRequests, everyPlaceTakenRecorder.Code)
		assert.Contains(t, everyPlaceTakenRecorder.Body.String(), "同時最多 2 趟")
		assert.Equal(t, http.StatusBadRequest, unreadableRecorder.Code)
	})

	t.Run("reports storage failing while recording the run as a bad gateway", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		fixture.symbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").Return(
			tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil).Once()
		fixture.syncRunRepository.EXPECT().CountRunning(mock.Anything).Return(0, nil).Once()
		fixture.syncRunRepository.EXPECT().Save(mock.Anything, mock.Anything).Return(
			ContractKCandleHistorySyncRun{}, errStorageUnreachable).Once()

		recorder := fixture.call(http.MethodPost,
			"/contract-k-candles/history", `{"symbol":"BTCUSDT","lookbackDays":1}`)

		assert.Equal(t, http.StatusBadGateway, recorder.Code)
	})

	t.Run("reads a run back by its number", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		fixture.syncRunRepository.EXPECT().FindByID(mock.Anything, uint(5)).Return(
			ContractKCandleHistorySyncRun{
				ID: 5, Symbol: "BTCUSDT", Status: string(kcandle.KCandleHistorySyncSucceeded),
				StartedAt: at(9, 0),
			}, true, nil).Once()
		fixture.syncRunRepository.EXPECT().FindByID(mock.Anything, uint(6)).Return(
			ContractKCandleHistorySyncRun{}, false, nil).Once()
		fixture.syncRunRepository.EXPECT().FindByID(mock.Anything, uint(7)).Return(
			ContractKCandleHistorySyncRun{}, false, errStorageUnreachable).Once()

		foundRecorder := fixture.call(http.MethodGet, "/contract-k-candles/history/5", "")
		missingRecorder := fixture.call(http.MethodGet, "/contract-k-candles/history/6", "")
		brokenRecorder := fixture.call(http.MethodGet, "/contract-k-candles/history/7", "")
		unreadableRecorder := fixture.call(http.MethodGet, "/contract-k-candles/history/five", "")

		assert.Equal(t, http.StatusOK, foundRecorder.Code)
		assert.Contains(t, foundRecorder.Body.String(), `"status":"succeeded"`)
		assert.Equal(t, http.StatusNotFound, missingRecorder.Code)
		assert.Equal(t, http.StatusBadGateway, brokenRecorder.Code)
		assert.Equal(t, http.StatusBadRequest, unreadableRecorder.Code)
	})
}

func TestContractKCandleHandler_ContractCandleFailureResponses(t *testing.T) {
	t.Run("reports a range read failing as a bad gateway", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		fixture.candleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
			Return(nil, errStorageUnreachable).Once()

		recorder := fixture.call(http.MethodGet,
			"/contract-k-candles?symbol=BTCUSDT&startTime=2026-08-29T09:00:00Z&endTime=2026-08-29T09:05:00Z", "")

		assert.Equal(t, http.StatusBadGateway, recorder.Code)
	})

	t.Run("reports a range it cannot read as a bad request", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)

		recorder := fixture.call(http.MethodGet,
			"/contract-k-candles?symbol=&startTime=2026-08-29T09:00:00Z&endTime=2026-08-29T09:05:00Z", "")

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
	})

	t.Run("reports an update failing as a bad gateway", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		fixture.candleRepository.EXPECT().Update(mock.Anything, mock.Anything).
			Return(ContractKCandle{}, errStorageUnreachable).Once()

		recorder := fixture.call(http.MethodPut,
			"/contract-k-candles/BTCUSDT/2026-08-29T09:00:00Z", validContractBody)

		assert.Equal(t, http.StatusBadGateway, recorder.Code)
	})
}

func TestContractKCandleHandler_ContractCandleSeriesResponses(t *testing.T) {
	const aStretch = "startTime=2026-08-29T09:00:00Z&endTime=2026-08-29T09:09:00Z"

	t.Run("merges a stretch and says which interval it used", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		first, second := contractCandleAt(at(9, 0), "110"), contractCandleAt(at(9, 1), "111")
		fixture.candleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
			Return([]ContractKCandle{first, second}, nil).Once()

		recorder := fixture.call(http.MethodGet, "/contract-k-candles/series?symbol=BTCUSDT&interval=5m&"+aStretch, "")

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"interval":"5m"`)
		assert.Contains(t, recorder.Body.String(), `"close":"111"`)
		assert.Contains(t, recorder.Body.String(), `"tradeCount":14`)
		assert.Contains(t, recorder.Body.String(), `"markClose":"111"`)
	})

	t.Run("picks an interval from how many the caller can show", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		fixture.candleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
			Return([]ContractKCandle{}, nil).Once()

		recorder := fixture.call(http.MethodGet,
			"/contract-k-candles/series?symbol=BTCUSDT&displayableCandleCount=100"+
				"&startTime=2026-08-29T00:00:00Z&endTime=2026-08-29T23:59:00Z", "")

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"interval":"15m"`)
		assert.Contains(t, recorder.Body.String(), `"kCandles":[]`)
	})

	t.Run("refuses what it cannot read or answer", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)

		unreadableCount := fixture.call(http.MethodGet,
			"/contract-k-candles/series?symbol=BTCUSDT&displayableCandleCount=many&"+aStretch, "")
		bothWays := fixture.call(http.MethodGet,
			"/contract-k-candles/series?symbol=BTCUSDT&interval=5m&displayableCandleCount=10&"+aStretch, "")
		noSymbol := fixture.call(http.MethodGet, "/contract-k-candles/series?"+aStretch, "")
		unreadableStart := fixture.call(http.MethodGet,
			"/contract-k-candles/series?symbol=BTCUSDT&startTime=x&endTime=2026-08-29T09:09:00Z", "")
		unreadableEnd := fixture.call(http.MethodGet,
			"/contract-k-candles/series?symbol=BTCUSDT&startTime=2026-08-29T09:00:00Z&endTime=x", "")

		assert.Equal(t, http.StatusBadRequest, unreadableCount.Code)
		assert.Contains(t, unreadableCount.Body.String(), "displayableCandleCount 必須是整數")
		assert.Equal(t, http.StatusBadRequest, bothWays.Code)
		assert.Contains(t, bothWays.Body.String(), "只能挑一種說法")
		assert.Equal(t, http.StatusBadRequest, noSymbol.Code)
		assert.Contains(t, noSymbol.Body.String(), "必須指定交易標的")
		assert.Equal(t, http.StatusBadRequest, unreadableStart.Code)
		assert.Equal(t, http.StatusBadRequest, unreadableEnd.Code)
	})

	t.Run("reports storage failing as a bad gateway", func(t *testing.T) {
		fixture := newContractRouterUnderTest(t)
		fixture.candleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
			Return(nil, errStorageUnreachable).Once()

		recorder := fixture.call(http.MethodGet, "/contract-k-candles/series?symbol=BTCUSDT&interval=5m&"+aStretch, "")

		assert.Equal(t, http.StatusBadGateway, recorder.Code)
	})
}

func TestContractKCandleHandler_ChangingContractMarketDataRefusesAVisitor(t *testing.T) {
	testCases := []struct {
		method string
		target string
		body   string
	}{
		{method: http.MethodPost, target: "/contract-k-candles", body: validContractBody},
		{method: http.MethodPut, target: "/contract-k-candles/BTCUSDT/2026-08-29T09:00:00Z", body: validContractBody},
		{method: http.MethodDelete, target: "/contract-k-candles/BTCUSDT/2026-08-29T09:00:00Z"},
		{method: http.MethodPost, target: "/contract-k-candles/backfill", body: `{"symbol":"BTCUSDT"}`},
		{method: http.MethodPost, target: "/contract-k-candles/history", body: `{"symbol":"BTCUSDT","lookbackDays":30}`},
		{method: http.MethodGet, target: "/contract-k-candles/history/1"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.method+" "+testCase.target, func(t *testing.T) {
			fixture := newContractRouterUnderTest(t)

			recorder := testsupport.RequestWithoutProof(fixture.engine, testCase.method, testCase.target, testCase.body)

			assert.Equal(t, http.StatusUnauthorized, recorder.Code)
		})
	}
}
