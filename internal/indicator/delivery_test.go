package indicator

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// indicatorBody covers the two minutes ending at indicatorRouterNow, i.e. two one-minute slots.
const indicatorBody = `{"symbol":"BTCUSDT","startTime":"2026-08-29T09:13:00Z","strategyScriptId":9}`

// indicatorRouterNow pins the request time so "up to when" doesn't depend on when the suite runs.
var indicatorRouterNow = at(9, 15)

// indicatorRouterStrategyScriptID belongs to the signed-in viewer.
const indicatorRouterStrategyScriptID = uint(9)

// indicatorRouterStrategyScriptStore always resolves that one script; its access gates are tested elsewhere.
func indicatorRouterStrategyScriptStore(
	t *testing.T, declaredResultType string,
) *strategyscript.StrategyScriptAccessUseCase {
	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(t)
	strategyScriptRepository.EXPECT().FindByID(mock.Anything, indicatorRouterStrategyScriptID).
		Return(strategyscript.StrategyScript{
			ID: indicatorRouterStrategyScriptID, OwnerID: testsupport.SignedInViewerID, Script: "the script",
			ResultType: declaredResultType,
		}, nil).Maybe()
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(t)
	publishedStrategyScriptRepository.EXPECT().FindByStrategyScript(mock.Anything, mock.Anything).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).Maybe()

	return strategyscript.NewStrategyScriptAccessUseCase(strategyScriptRepository, publishedStrategyScriptRepository)
}

type indicatorRouterUnderTest struct {
	engine                      *gin.Engine
	kCandleRepository           *kcandle.MockKCandleRepository
	kCandleSummaryDayRepository *kcandle.MockKCandleSummaryDayRepository
	indicatorScriptProxy        *MockIndicatorScriptProxy
}

// newIndicatorRouterUnderTest runs a script that declares no result type, as most cases need.
func newIndicatorRouterUnderTest(t *testing.T) indicatorRouterUnderTest {
	return newIndicatorRouterRunning(t, "")
}

// newIndicatorRouterRunning runs a script declaring this result type, since the kind is declared on the script, not the
// request.
func newIndicatorRouterRunning(t *testing.T, declaredResultType string) indicatorRouterUnderTest {
	gin.SetMode(gin.TestMode)
	kCandleRepository := kcandle.NewMockKCandleRepository(t)
	kCandleSummaryDayRepository := kcandle.NewMockKCandleSummaryDayRepository(t)
	tradingSymbolReader := NewMockTradingSymbolReader(t)
	// Every symbol here trades around the clock unless a case says otherwise.
	tradingSymbolReader.EXPECT().FindBySymbol(mock.Anything, mock.Anything).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).Maybe()
	indicatorScriptProxy := NewMockIndicatorScriptProxy(t)
	now := func() time.Time { return indicatorRouterNow }

	indicatorCalculationHandler := NewIndicatorCalculationHandler(
		NewIndicatorCalculationUseCase(
			indicatorRouterStrategyScriptStore(t, declaredResultType),
			NewSpotIndicatorCalculationUseCase(
				kCandleRepository, kCandleSummaryDayRepository, tradingSymbolReader, indicatorScriptProxy, now,
				market.NewMarketCatalogDomain(
					map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
				queryMaxResults, nil),
			// Nothing here calculates over contract bars; that route has its own tests.
			nil))

	engine := gin.New()
	engine.POST("/indicator-calculations",
		testsupport.DoorOpenFor(t, testsupport.SignedInViewerID), indicatorCalculationHandler.Calculate)

	return indicatorRouterUnderTest{
		engine: engine, kCandleRepository: kCandleRepository, kCandleSummaryDayRepository: kCandleSummaryDayRepository,
		indicatorScriptProxy: indicatorScriptProxy,
	}
}

func (i indicatorRouterUnderTest) post(body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/indicator-calculations", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()
	i.engine.ServeHTTP(recorder, request)
	return recorder
}

func (i indicatorRouterUnderTest) expectTwoUsableCandles() {
	i.kCandleRepository.EXPECT().
		ListLatestBefore(mock.Anything, "BTCUSDT", indicatorRouterNow, 3).
		Return([]kcandle.KCandle{
			kCandleAt(at(9, 10), "100"), kCandleAt(at(9, 5), "100"), kCandleAt(at(9, 0), "100"),
		}, nil).Once()
}

func TestIndicatorCalculationHandler_CalculateIndicatorResponses(t *testing.T) {
	t.Run("reports success with the indicator values", func(t *testing.T) {
		fixture := newIndicatorRouterUnderTest(t)
		fixture.expectTwoUsableCandles()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, "the script", mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil).Once()

		recorder := fixture.post(indicatorBody)

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"symbol":"BTCUSDT"`)
		assert.Contains(t, recorder.Body.String(), `"usedCandleCount":2`)
		assert.Contains(t, recorder.Body.String(), `"ma":110`)
		assert.Contains(t, recorder.Body.String(), `"interval":"1m"`)
		assert.Contains(t, recorder.Body.String(), `"openTimes":["2026-08-29T09:05:00Z","2026-08-29T09:10:00Z"]`,
			"呼叫端要把值擺回圖上，就得知道這次讀的是哪幾根")
	})

	t.Run("reads at the coarseness and up to the moment the body named", func(t *testing.T) {
		// An end time of 14:30 stops at 14:00 since that hour is unfinished; the finished day is summarized on the way.
		fixture := newIndicatorRouterUnderTest(t)
		storedCandles := []kcandle.KCandle{
			kCandleAt(time.Date(2025, 3, 1, 12, 0, 0, 0, time.UTC), "100"),
			kCandleAt(time.Date(2025, 3, 1, 13, 0, 0, 0, time.UTC), "100"),
			kCandleAt(time.Date(2025, 3, 1, 14, 0, 0, 0, time.UTC), "100"),
		}
		fixture.kCandleSummaryDayRepository.EXPECT().
			ListDaysInRange(mock.Anything, "BTCUSDT", market.AggregationIntervalOneHour,
				time.Date(2025, 3, 1, 12, 0, 0, 0, time.UTC), time.Date(2025, 3, 1, 14, 0, 0, 0, time.UTC)).
			Return(nil, nil).Once()
		fixture.kCandleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, limit int) ([]kcandle.KCandle, error) {
				inRange := []kcandle.KCandle{}
				for _, storedCandle := range storedCandles {
					if !storedCandle.OpenTime.Before(query.StartTime()) && !storedCandle.OpenTime.After(query.EndTime()) {
						inRange = append(inRange, storedCandle)
					}
				}
				return inRange[:min(limit, len(inRange))], nil
			}).Maybe()
		fixture.kCandleSummaryDayRepository.EXPECT().SaveSummarized(mock.Anything, mock.Anything).Return(true, nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil).Once()

		recorder := fixture.post(`{"symbol":"BTCUSDT","aggregationInterval":"1h",` +
			`"startTime":"2025-03-01T12:30:00Z","endTime":"2025-03-01T14:30:00Z",` +
			`"strategyScriptId":9}`)

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"interval":"1h"`)
		assert.Contains(t, recorder.Body.String(),
			`"openTimes":["2025-03-01T12:00:00Z","2025-03-01T13:00:00Z"]`)
	})

	t.Run("reports an interval nobody offers as a bad request", func(t *testing.T) {
		fixture := newIndicatorRouterUnderTest(t)

		recorder := fixture.post(
			`{"symbol":"BTCUSDT","aggregationInterval":"7m",` +
				`"startTime":"2026-08-29T09:13:00Z","strategyScriptId":9}`)

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "彙總刻度只能是")
	})

	t.Run("reports an empty set of values as success", func(t *testing.T) {
		fixture := newIndicatorRouterUnderTest(t)
		fixture.expectTwoUsableCandles()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{}, nil).Once()

		recorder := fixture.post(indicatorBody)

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"values":{}`)
	})

	t.Run("reports a broken request as a bad request", func(t *testing.T) {
		fixture := newIndicatorRouterUnderTest(t)

		recorder := fixture.post(
			`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:15:00Z","strategyScriptId":9}`)

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "起點必須早於終點")
	})

	t.Run("answers a short stretch with both counts rather than refusing", func(t *testing.T) {
		// Two buckets asked for, one stored: a success carrying the shortfall so the caller can explain the shorter
		// line.
		fixture := newIndicatorRouterUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", indicatorRouterNow, 3).
			Return([]kcandle.KCandle{kCandleAt(at(9, 0), "100")}, nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{}, nil).Once()

		recorder := fixture.post(indicatorBody)

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"requiredCandleCount":2`)
		assert.Contains(t, recorder.Body.String(), `"usedCandleCount":1`)
	})

	t.Run("reports a stretch too thin to answer, handing over both counts", func(t *testing.T) {
		// The two numbers are returned as fields so callers don't have to parse the message.
		fixture := newIndicatorRouterUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", indicatorRouterNow, 3).
			Return(nil, nil).Once()

		recorder := fixture.post(indicatorBody)

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"availableCandleCount":0`)
		assert.Contains(t, recorder.Body.String(), `"minimumCandleCount":1`)
	})

	t.Run("keeps asking for too much apart from a stretch too thin", func(t *testing.T) {
		// Their remedies are opposite (finer vs coarser), so callers must tell them apart; neither reaches storage.
		fixture := newIndicatorRouterUnderTest(t)

		recorder := fixture.post(
			`{"symbol":"BTCUSDT","startTime":"2020-01-01T00:00:00Z","strategyScriptId":9}`)

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"field":"startTime"`)
		assert.NotContains(t, recorder.Body.String(), "availableCandleCount")
	})

	t.Run("reports a script that cannot run as unprocessable", func(t *testing.T) {
		fixture := newIndicatorRouterUnderTest(t)
		fixture.expectTwoUsableCandles()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil, strategyscript.ErrIndicatorScriptFailed).Once()

		recorder := fixture.post(indicatorBody)

		assert.Equal(t, http.StatusUnprocessableEntity, recorder.Code)
	})

	t.Run("reports every compartment staying busy as unavailable for now", func(t *testing.T) {
		fixture := newIndicatorRouterUnderTest(t)
		fixture.expectTwoUsableCandles()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil, fmt.Errorf("%w: every slot stayed taken", ErrIndicatorScriptCompartmentsBusy)).Once()

		recorder := fixture.post(indicatorBody)

		assert.Equal(t, http.StatusServiceUnavailable, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"compartmentsBusy":true`)
	})

	t.Run("reports a storage failure as a bad gateway", func(t *testing.T) {
		fixture := newIndicatorRouterUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", indicatorRouterNow, 3).
			Return(nil, errors.New("storage unreachable")).Once()

		recorder := fixture.post(indicatorBody)

		assert.Equal(t, http.StatusBadGateway, recorder.Code)
	})

	t.Run("reports unreadable input as a bad request", func(t *testing.T) {
		fixture := newIndicatorRouterUnderTest(t)

		recorder := fixture.post(`{"candleCount":`)

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
	})
}

// Every failure is answered by what the user has to change; a name that does not match is the request's own mistake,
// not a fault of the system.
func TestIndicatorCalculationHandler_CalculateIndicatorTellsAMismatchedParameterNameApartFromEverythingElse(t *testing.T) {
	fixture := newIndicatorRouterUnderTest(t)
	fixture.expectTwoUsableCandles()
	fixture.indicatorScriptProxy.EXPECT().
		Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, UndeclaredParameter("期數")).Once()

	recorder := fixture.post(indicatorBody)

	assert.Equal(t, http.StatusBadRequest, recorder.Code,
		"這是呼叫端填錯了，不是這個系統壞了")
	assert.Contains(t, recorder.Body.String(), `"parameterName":"期數"`,
		"名字要以一個欄位交出去——靠讀訊息比對，等於讓呼叫端依賴給人看的文字")
}

// The way out of this failure is a shorter stretch or a coarser interval; the caller must recognise it by a field, not
// by a sentence.
func TestIndicatorCalculationHandler_CalculateIndicatorNamesTheInputWhenTheSpanNeedsMoreCandlesThanOneCallMayRead(t *testing.T) {
	fixture := newIndicatorRouterUnderTest(t)

	// At one minute, more minutes than the limit are more buckets than the limit.
	recorder := fixture.post(
		`{"symbol":"BTCUSDT","startTime":"` +
			indicatorRouterNow.Add(-time.Duration(queryMaxResults+1)*time.Minute).
				Format(time.RFC3339) +
			`","strategyScriptId":9}`)

	assert.Equal(t, http.StatusBadRequest, recorder.Code,
		"這是呼叫端要的太多了，不是這個系統壞了")
	assert.Contains(t, recorder.Body.String(), `"field":"startTime"`,
		"是哪一格出的問題要以一個欄位交出去，呼叫端才擺得到那一格旁邊")
	assert.Contains(t, recorder.Body.String(), "超過單次可用的最大根數",
		"人讀的那一句仍然說得出用到幾根與上限是多少")
}

func TestIndicatorCalculationHandler_CalculateIndicatorReportsTheDeclaredResultType(t *testing.T) {
	t.Run("writes a series out as a series", func(t *testing.T) {
		fixture := newIndicatorRouterRunning(t, "floatList")
		fixture.expectTwoUsableCandles()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{
				"line": {IsList: true, Numbers: []float64{100, 105}},
			}, nil).Once()

		recorder := fixture.post(indicatorBody)

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"resultType":"floatList"`)
		assert.Contains(t, recorder.Body.String(), `"line":[100,105]`)
	})

	t.Run("writes a lone answer out as an answer", func(t *testing.T) {
		fixture := newIndicatorRouterRunning(t, "bool")
		fixture.expectTwoUsableCandles()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{"crossed": {Booleans: []bool{false}}}, nil).Once()

		recorder := fixture.post(indicatorBody)

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"resultType":"bool"`)
		assert.Contains(t, recorder.Body.String(), `"crossed":false`)
	})

	t.Run("declaring nothing still reports one number per indicator", func(t *testing.T) {
		fixture := newIndicatorRouterUnderTest(t)
		fixture.expectTwoUsableCandles()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil).Once()

		recorder := fixture.post(indicatorBody)

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"resultType":"float"`)
		assert.Contains(t, recorder.Body.String(), `"ma":110`)
	})

	t.Run("writes a signal out as the result itself", func(t *testing.T) {
		fixture := newIndicatorRouterRunning(t, "signal")
		fixture.expectTwoUsableCandles()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{position.SignalIndicatorKey: {Signal: position.SignalBuy}}, nil).Once()

		recorder := fixture.post(indicatorBody)

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"resultType":"signal"`)
		assert.Contains(t, recorder.Body.String(), `"signal":"buy"`)
	})

	t.Run("reports a kind that is not on offer as a bad request", func(t *testing.T) {
		// The kind comes from the stored script, so an unknown kind is a corrupt row and is still refused.
		fixture := newIndicatorRouterRunning(t, "string")

		recorder := fixture.post(indicatorBody)

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "指標值種類只能是")
		assert.Contains(t, recorder.Body.String(), "signal")
	})
}

// Calculating an indicator also names a symbol, so an unstorable one must be refused here rather than reported as a
// server failure.
func TestIndicatorCalculationHandler_RefusesAnUnstorableSymbol(t *testing.T) {
	// No expectation is set on the repository: nothing may reach storage.
	fixture := newIndicatorRouterUnderTest(t)

	recorder := fixture.post(
		`{"symbol":"BTC\u0000USDT","startTime":"2026-08-29T09:12:00Z","strategyScriptId":9}`)

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "NUL")
}

// Nothing traded, too much asked for and too few candles have different ways out (no interval makes a Saturday trade),
// so the caller must be able to tell them apart.
func TestIndicatorCalculationHandler_CalculateIndicatorNamesAStretchThatHoldsNoMarketAsItsOwnKind(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tradingSymbolReader := NewMockTradingSymbolReader(t)
	tradingSymbolReader.EXPECT().FindBySymbol(mock.Anything, "2330").
		Return(tradingsymbol.TradingSymbol{Symbol: "2330", Market: string(market.MarketTaiwanStock)}, true, nil).Once()
	now := func() time.Time { return time.Date(2026, 9, 14, 0, 0, 0, 0, time.UTC) }

	indicatorCalculationHandler := NewIndicatorCalculationHandler(
		NewIndicatorCalculationUseCase(
			indicatorRouterStrategyScriptStore(t, ""),
			NewSpotIndicatorCalculationUseCase(
				kcandle.NewMockKCandleRepository(t), kcandle.NewMockKCandleSummaryDayRepository(t), tradingSymbolReader,
				NewMockIndicatorScriptProxy(t), now,
				market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
					market.MarketTaiwanStock: {
						TradingSession: market.TradingSessionVo{
							Location:   time.FixedZone("Asia/Taipei", 8*60*60),
							DailyStart: 9 * time.Hour,
							DailyEnd:   13*time.Hour + 30*time.Minute,
							Weekdays: []time.Weekday{
								time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday,
							},
						},
					},
				}),
				queryMaxResults, nil),
			// Nothing here calculates over contract bars; that route has its own tests.
			nil))

	engine := gin.New()
	engine.POST("/indicator-calculations",
		testsupport.DoorOpenFor(t, testsupport.SignedInViewerID), indicatorCalculationHandler.Calculate)

	// 2026-09-12 is a Saturday, without any trading.
	request := httptest.NewRequest(http.MethodPost, "/indicator-calculations", strings.NewReader(
		`{"symbol":"2330","startTime":"2026-09-12T00:00:00+08:00",`+
			`"endTime":"2026-09-13T00:00:00+08:00","strategyScriptId":9}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `"observationWindowHoldsNoTrading":true`,
		"呼叫端要分辨得出這一種，才給得出「改看有交易的時間」這條出路")
	assert.Contains(t, recorder.Body.String(), "沒有交易")
	assert.NotContains(t, recorder.Body.String(), "availableCandleCount",
		"這不是湊得太薄——兩者的出路正好相反")
}

func TestIndicatorCalculationHandler_CalculateIndicatorTurnsAwayARequestCarryingNoProof(t *testing.T) {
	// Nothing is stubbed on the market store: an unproven request must not reach the script or its candles.
	fixture := newIndicatorRouterUnderTest(t)

	request := httptest.NewRequest(http.MethodPost, "/indicator-calculations",
		strings.NewReader(indicatorBody))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	fixture.engine.ServeHTTP(recorder, request)

	assert.Equal(t, http.StatusUnauthorized, recorder.Code)
}

// Values travel with the request and settle the knobs of the caller's own script for this run alone.
func TestIndicatorCalculationHandler_CalculateIndicatorRunsTheCallersOwnScriptWithTheValuesItCarries(t *testing.T) {
	fixture := newIndicatorRouterUnderTest(t)
	fixture.expectTwoUsableCandles()
	fixture.indicatorScriptProxy.EXPECT().
		Execute(mock.Anything, "my own words", mock.Anything, mock.MatchedBy(func(items []kcandle.KCandleVo) bool { return len(items) == 2 }), mock.Anything).
		RunAndReturn(func(
			_ context.Context, _ string, resultType strategyscript.IndicatorResultTypeDomain, _ []kcandle.KCandleVo,
			parameters strategyscript.StrategyScriptParametersDomain,
		) (map[string]IndicatorValueVo, error) {
			assert.Equal(t, strategyscript.IndicatorResultTypeVo("float"), resultType.Value())
			assert.Equal(t, []strategyscript.StrategyScriptParameterDto{
				{Name: "倍數", Kind: "number", DefaultValue: 5}, {Name: "偏移", Kind: "number", DefaultValue: 2},
			}, parameters.ToDtos())

			return map[string]IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil
		}).Once()

	recorder := fixture.post(`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:13:00Z","script":"my own words",
		"resultType":"float","parameters":[{"name":"倍數","kind":"number","defaultValue":3},
		{"name":"偏移","kind":"number","defaultValue":2}],"parameterValues":[{"name":"倍數","value":5}]}`)

	assert.Equal(t, http.StatusOK, recorder.Code)
}

func TestIndicatorCalculationHandler_CalculateIndicatorRefusesKnobsTheCallerDeclaredOrSetWrongly(t *testing.T) {
	testCases := []struct {
		name            string
		knobs           string
		expectedMessage string
	}{
		{name: "a declaration", knobs: `"parameters":[{"name":" ","kind":"number"}]`,
			expectedMessage: "indicator calculation validation failed: strategy script parameter validation failed: 參數名稱不得為空白"},
		{name: "a value", knobs: `"parameterValues":[{"name":"倍數","value":5}]`,
			expectedMessage: `indicator calculation validation failed: strategy script parameter validation failed: \"倍數\" 不是這支策略腳本的參數`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := newIndicatorRouterUnderTest(t).post(
				`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:13:00Z","script":"my own words","resultType":"float",` + testCase.knobs + `}`)

			assert.Equal(t, http.StatusBadRequest, recorder.Code)
			assert.JSONEq(t, `{"message":"`+testCase.expectedMessage+`"}`, recorder.Body.String())
		})
	}
}

// Naming a script and carrying an algorithm at once, or neither, is refused before anything is read.
func TestIndicatorCalculationHandler_CalculateIndicatorRefusesARunThatIsNotExactlyOneThing(t *testing.T) {
	testCases := []struct {
		name            string
		subject         string
		expectedMessage string
	}{
		{name: "both", subject: `,"strategyScriptId":9,"script":"my own words"`,
			expectedMessage: "run subject ambiguous: 指名一支策略腳本與自帶一段算式只能挑一種——兩個都給，說不出實際跑的是哪一個"},
		{name: "neither", expectedMessage: "run subject ambiguous: 要嘛指名一支策略腳本，要嘛帶一段算式，沒有第三種跑法"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := newIndicatorRouterUnderTest(t).post(
				`{"symbol":"BTCUSDT","startTime":"2026-08-29T09:13:00Z"` + testCase.subject + `}`)

			assert.Equal(t, http.StatusBadRequest, recorder.Code)
			assert.JSONEq(t, `{"message":"`+testCase.expectedMessage+`"}`, recorder.Body.String())
		})
	}
}
