package backtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/tradingsymboltest"
)

// backtestRouterNow pins the request time so "up to when" doesn't depend on when the suite runs.
var backtestRouterNow = time.Date(2026, 8, 30, 0, 0, 0, 0, time.UTC)

const backtestRouterQueryMaxResults = 1000

var backtestRouterStart = time.Date(2026, 8, 29, 0, 0, 0, 0, time.UTC)

const backtestBody = `{
	"symbol":"BTCUSDT",
	"aggregationInterval":"1h",
	"startTime":"2026-08-29T00:00:00Z",
	"endTime":"2026-08-29T04:00:00Z",
	"strategyScriptId":9,
	"initialCapital":"10000",
	"positionSizingMode":"allIn"
}`

const (
	// backtestRouterStrategyScriptID belongs to the signed-in viewer; the foreign one to somebody else.
	backtestRouterStrategyScriptID        = uint(9)
	backtestRouterForeignStrategyScriptID = uint(90)
)

type backtestRouterUnderTest struct {
	engine *gin.Engine
	runs   routerBacktestRuns
}

func newBacktestRouterUnderTest(t *testing.T) backtestRouterUnderTest {
	gin.SetMode(gin.TestMode)
	mockController := gomock.NewController(t)
	now := func() time.Time { return backtestRouterNow }

	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(mockController)
	strategyScriptRepository.EXPECT().FindOne(gomock.Any(), backtestRouterStrategyScriptID).
		Return(strategyscript.StrategyScript{
			ID: backtestRouterStrategyScriptID, OwnerID: testsupport.SignedInViewerID, Name: "均線", Script: "the script",
		}, nil).AnyTimes()
	strategyScriptRepository.EXPECT().FindOne(gomock.Any(), backtestRouterForeignStrategyScriptID).
		Return(strategyscript.StrategyScript{
			ID: backtestRouterForeignStrategyScriptID, OwnerID: testsupport.SignedInViewerID + 1, Script: "theirs",
		}, nil).AnyTimes()
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(mockController)
	publishedStrategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).AnyTimes()

	backtestService := NewBacktestService(
		kcandle.NewMockKCandleRepository(mockController), indicator.NewMockIndicatorScriptProxy(mockController),
		now, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), backtestRouterQueryMaxResults, 0)
	runs := newRouterBacktestRuns(t, mockController, now, testsupport.NeverSleeps(t), backtestService, nil)
	parameterSweepService := NewBacktestParameterSweepService(backtestService, nil, 100)
	backtestController := NewBacktestController(NewBacktestApplication(
		strategyscript.NewStrategyScriptService(strategyScriptRepository, publishedStrategyScriptRepository),
		backtestService, nil, runs.backtestRunService, parameterSweepService,
		NewBacktestWalkForwardValidationService(parameterSweepService, now, 100),
		NewBacktestPortfolioService(backtestService, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog())))

	engine := gin.New()
	engine.POST("/backtests", testsupport.DoorOpenFor(t, testsupport.SignedInViewerID), backtestController.SubmitBacktest)

	return backtestRouterUnderTest{engine: engine, runs: runs}
}

func (fixture backtestRouterUnderTest) post(body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/backtests", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()
	fixture.engine.ServeHTTP(recorder, request)

	return recorder
}

// backtestBodyWith swaps one line of the well-formed body for another, keeping the rest valid.
func backtestBodyWith(replaced string, replacement string) string {
	return strings.Replace(backtestBody, replaced, replacement, 1)
}

func TestSubmitBacktestEndpoint(t *testing.T) {
	t.Run("a valid request is answered at once with a queued run and no report", func(t *testing.T) {
		fixture := newBacktestRouterUnderTest(t)
		saved := fixture.runs.expectQueued()

		response := fixture.post(backtestBody)

		require.Equal(t, http.StatusAccepted, response.Code)
		body := map[string]any{}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
		assert.Equal(t, float64(queuedBacktestRunID), body["id"])
		assert.Equal(t, "spotScript", body["kind"])
		assert.Equal(t, "queued", body["status"])
		assert.Equal(t, float64(0), body["progressPercent"])
		assert.Equal(t, "BTCUSDT", body["symbol"])
		assert.Equal(t, "1h", body["interval"])
		assert.Equal(t, "2026-08-29T00:00:00Z", body["startTime"])
		assert.Equal(t, "2026-08-29T04:00:00Z", body["endTime"])
		assert.Equal(t, float64(backtestRouterStrategyScriptID), body["strategyScriptId"])
		assert.Equal(t, "均線", body["subjectName"])
		assert.Equal(t, "2026-08-30T00:00:00Z", body["submittedAt"])
		assert.Equal(t, "", body["failureReason"])
		for _, emptyUntilLater := range []string{
			"leverage", "tradingMode", "tradingStrategyId", "startedAt", "finishedAt",
			"totalReturnRate", "maximumDrawdown", "tradeCount",
		} {
			value, isPresent := body[emptyUntilLater]
			assert.True(t, isPresent, emptyUntilLater)
			assert.Nil(t, value, emptyUntilLater)
		}
		assert.NotContains(t, body, "result")
		assert.NotContains(t, body, "summary")
		assert.Equal(t, testsupport.SignedInViewerID, saved.OwnerID)
	})

	t.Run("saying spot out loud is queued exactly as saying nothing", func(t *testing.T) {
		fixture := newBacktestRouterUnderTest(t)
		fixture.runs.expectQueued()

		response := fixture.post(backtestBodyWith(`"positionSizingMode":"allIn"`,
			`"positionSizingMode":"allIn", "tradingMode":"spot"`))

		assert.Equal(t, http.StatusAccepted, response.Code)
	})
}

func TestSubmitBacktestEndpointRefusesBeforeQueueing(t *testing.T) {
	testCases := []struct {
		name            string
		body            string
		expectedStatus  int
		expectedField   string
		expectedMessage string
	}{
		{
			name:           "a body that is not readable",
			body:           `{"symbol":`,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "a stretch that ends before it starts names the time range",
			body:           backtestBodyWith(`"endTime":"2026-08-29T04:00:00Z"`, `"endTime":"2026-08-28T00:00:00Z"`),
			expectedStatus: http.StatusBadRequest, expectedField: "timeRange",
		},
		{
			name:           "starting capital of zero names that field",
			body:           backtestBodyWith(`"initialCapital":"10000"`, `"initialCapital":"0"`),
			expectedStatus: http.StatusBadRequest, expectedField: "initialCapital", expectedMessage: "初始資金",
		},
		{
			name: "a sizing figure out of range names that figure",
			body: backtestBodyWith(`"positionSizingMode":"allIn"`,
				`"positionSizingMode":"percentage", "positionSizingValue":"0"`),
			expectedStatus: http.StatusBadRequest, expectedField: "positionSizingValue",
		},
		{
			name: "a knob nobody declared is refused by its name",
			body: backtestBodyWith(`"positionSizingMode":"allIn"`,
				`"positionSizingMode":"allIn", "parameterValues":[{"name":"不存在的旋鈕","value":3}]`),
			expectedStatus: http.StatusBadRequest, expectedMessage: "不存在的旋鈕",
		},
		{
			name: "any set of rules other than spot names the input at fault",
			body: backtestBodyWith(`"positionSizingMode":"allIn"`,
				`"positionSizingMode":"allIn", "tradingMode":"longShort"`),
			expectedStatus: http.StatusBadRequest, expectedField: "tradingMode", expectedMessage: "只重演現貨",
		},
		{
			name: "asking to borrow names its own box",
			body: backtestBodyWith(`"positionSizingMode":"allIn"`,
				`"positionSizingMode":"allIn", "leverage":"3"`),
			expectedStatus: http.StatusBadRequest, expectedField: "leverage", expectedMessage: "沒有人借錢給你",
		},
		{
			name: "a rate for being closed out is answered, not ignored",
			body: backtestBodyWith(`"positionSizingMode":"allIn"`,
				`"positionSizingMode":"allIn", "maintenanceMarginRate":"0.5"`),
			expectedStatus: http.StatusBadRequest, expectedField: "leverage", expectedMessage: "沒有維持保證金率",
		},
		{
			name: "a negative slippage names the slippage box",
			body: backtestBodyWith(`"positionSizingMode":"allIn"`,
				`"positionSizingMode":"allIn", "slippagePercentage":"-1"`),
			expectedStatus: http.StatusBadRequest, expectedField: "slippage", expectedMessage: "滑點不得為負",
		},
		{
			name:           "a script that is somebody else's is not found",
			body:           backtestBodyWith(`"strategyScriptId":9`, `"strategyScriptId":90`),
			expectedStatus: http.StatusNotFound,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBacktestRouterUnderTest(t)
			// Even at the owner limit the request's own fault is what is reported.
			fixture.runs.ownerHasActive(routerBacktestRunOwnerActiveLimit)

			response := fixture.post(testCase.body)

			require.Equal(t, testCase.expectedStatus, response.Code, response.Body.String())
			body := struct {
				Message string `json:"message"`
				Field   string `json:"field"`
			}{}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
			assert.Equal(t, testCase.expectedField, body.Field)
			assert.Contains(t, body.Message, testCase.expectedMessage)
		})
	}
}

func TestSubmitBacktestEndpointAtTheOwnerLimit(t *testing.T) {
	fixture := newBacktestRouterUnderTest(t)
	fixture.runs.ownerHasActive(routerBacktestRunOwnerActiveLimit)

	response := fixture.post(backtestBody)

	require.Equal(t, http.StatusTooManyRequests, response.Code)
	assert.JSONEq(t, `{"message":"你同時最多 3 筆回測在排隊或進行中，等其中一筆結束再送","ownerActiveLimit":3}`,
		response.Body.String())
}

func TestSubmitBacktestEndpointWhenTheQueueCannotBeRead(t *testing.T) {
	fixture := newBacktestRouterUnderTest(t)
	fixture.runs.runRepository.EXPECT().CountActiveByOwner(gomock.Any(), testsupport.SignedInViewerID).
		Return(0, assert.AnError)

	response := fixture.post(backtestBody)

	assert.Equal(t, http.StatusBadGateway, response.Code)
}

func TestSubmitBacktestEndpointNeedsASignedInCaller(t *testing.T) {
	fixture := newBacktestRouterUnderTest(t)

	response := testsupport.RequestWithoutProof(fixture.engine, http.MethodPost, "/backtests", backtestBody)

	assert.Equal(t, http.StatusUnauthorized, response.Code)
}

func TestSubmitBacktestEndpointWhenTheRunCannotBeRecorded(t *testing.T) {
	fixture := newBacktestRouterUnderTest(t)
	fixture.runs.ownerHasActive(0)
	fixture.runs.runRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		Return(BacktestRun{}, assert.AnError)

	response := fixture.post(backtestBody)

	assert.Equal(t, http.StatusBadGateway, response.Code)
	assert.NotContains(t, response.Body.String(), `"id"`)
}

// The rule is shared with the strategy bots; the status and the whole body are those of the feature that asked.
func TestABacktestSizedByAnUnknownModeAnswersWithTheStatusOfABacktest(t *testing.T) {
	response := newBacktestRouterUnderTest(t).post(
		backtestBodyWith(`"positionSizingMode":"allIn"`, `"positionSizingMode":"martingale"`))

	assert.Equal(t, http.StatusBadRequest, response.Code)
	assert.Equal(t,
		`{"message":"backtest validation failed: 每次開倉押多少只能是 allIn、percentage、fixedAmount 其中之一"}`,
		response.Body.String())
}

const (
	accumulating = `"executionMode":"dcaAccumulation"`
	depositing   = `"recurringDeposit":{"amount":10000,"interval":"weekly","depositDay":"firstTradingDay","forceDeployDaysBeforeEnd":2}`
	halving      = `"orderSizing":{"mode":"halfRemainingBudget"}`
	spreading    = `"portfolio":{"symbols":["btcusdt","ETHUSDT"],"weights":[0.6,"0.4"]}`
)

// accumulatingBody turns a single-position body into one that starts from nothing and deposits.
func accumulatingBody(singlePositionBody string, settings ...string) string {
	withoutCapital := strings.NewReplacer(`"initialCapital":"10000"`, `"initialCapital":"0"`,
		`"positionSizingMode":"allIn"`, `"allowScaleIn":false`).Replace(singlePositionBody)

	return withSweep(withoutCapital, strings.Join(settings, ","))
}

func requireRefusalNaming(t *testing.T, response *httptest.ResponseRecorder, expectedField string, expectedMessage string) {
	t.Helper()

	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	refusal := struct {
		Message string `json:"message"`
		Field   string `json:"field"`
	}{}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &refusal))
	assert.Equal(t, expectedField, refusal.Field)
	assert.Contains(t, refusal.Message, expectedMessage)
}

func TestSpotSubmitsQueueAnAccumulatingReplay(t *testing.T) {
	t.Run("a script", func(t *testing.T) {
		fixture := newBacktestRouterUnderTest(t)
		saved := fixture.runs.expectQueued()

		response := fixture.post(accumulatingBody(backtestBody, accumulating, depositing, halving))

		require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
		execution := saved.Request.SpotScript.Execution
		assert.Equal(t, "dcaAccumulation", execution.ExecutionMode)
		require.NotNil(t, execution.AllowScaleIn)
		assert.False(t, *execution.AllowScaleIn)
		assert.Equal(t, "10000", execution.RecurringDeposit.Amount.String())
		assert.Equal(t, "weekly", execution.RecurringDeposit.Interval)
		assert.Equal(t, "firstTradingDay", execution.RecurringDeposit.DepositDay)
		assert.Equal(t, 2, execution.RecurringDeposit.ForceDeployDaysBeforeEnd)
		assert.Equal(t, "halfRemainingBudget", execution.OrderSizing.Mode)
	})

	t.Run("a trading strategy", func(t *testing.T) {
		fixture := newTradingStrategyBacktestRouterUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), uint(11)).Return(aRoutedTradingStrategy("1h"), nil)
		saved := fixture.runs.expectQueued()

		response := fixture.send("/trading-strategies/11/backtests", accumulatingBody(
			tradingStrategyBacktestBody, accumulating, depositing, `"orderSizing":{"mode":"fixedAmount","value":"5000"}`))

		require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
		execution := saved.Request.SpotTradingStrategy.Execution
		assert.Equal(t, "dcaAccumulation", execution.ExecutionMode)
		assert.Equal(t, "5000", execution.OrderSizing.Value.String())
	})
}

func TestSpotSubmitsRefuseWhatAccumulationCannotTake(t *testing.T) {
	testCases := []struct {
		name            string
		settings        []string
		expectedField   string
		expectedMessage string
	}{
		{"a negative forced-purchase day count",
			[]string{accumulating, `"recurringDeposit":{"amount":10000,"forceDeployDaysBeforeEnd":-1}`, halving},
			"recurringDeposit.forceDeployDaysBeforeEnd", "不得為負"},
		{"a missing order sizing", []string{accumulating, depositing}, "orderSizing", "買入信號"},
		{"a parameter sweep", []string{accumulating, depositing, halving, stopLossSweep}, "parameterSweep", "參數掃描"},
		{"a walk-forward validation", []string{accumulating, depositing, halving, walkingForwardBy(1)},
			"walkForwardValidation", "滾動驗證"},
		{"a recurring deposit without accumulating", []string{depositing}, "recurringDeposit", "定期定額累積"},
		{"a word where a number belongs", []string{accumulating, `"recurringDeposit":{"amount":"many"}`, halving}, "", ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name+", on a script", func(t *testing.T) {
			response := newBacktestRouterUnderTest(t).post(accumulatingBody(backtestBody, testCase.settings...))

			requireRefusalNaming(t, response, testCase.expectedField, testCase.expectedMessage)
		})

		t.Run(testCase.name+", on a trading strategy", func(t *testing.T) {
			fixture := newTradingStrategyBacktestRouterUnderTest(t)
			fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), uint(11)).
				Return(aRoutedTradingStrategy("1h"), nil).AnyTimes()

			response := fixture.send("/trading-strategies/11/backtests",
				accumulatingBody(tradingStrategyBacktestBody, testCase.settings...))

			requireRefusalNaming(t, response, testCase.expectedField, testCase.expectedMessage)
		})
	}
}

func TestContractSubmitsRefuseSpotOnlySettings(t *testing.T) {
	for _, refused := range []struct{ name, setting, expectedField string }{
		{"accumulating", accumulating, "executionMode"}, {"a portfolio", spreading, "portfolio.symbols"},
	} {
		for _, target := range []struct{ name, path, body string }{
			{"a script", "/contract-backtests", fmt.Sprintf(contractBacktestBody, contractRouterScriptID, ","+refused.setting)},
			{"a trading strategy", "/trading-strategies/11/contract-backtests",
				fmt.Sprintf(contractTradingStrategyBacktestBody, ","+refused.setting)},
		} {
			t.Run(refused.name+", on "+target.name, func(t *testing.T) {
				fixture := newContractBacktestRouterUnderTest(t)
				fixture.expectASpecifiedSymbol()
				fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractRouterStrategyID).
					Return(aContractRouterStrategy(), nil).AnyTimes()

				requireRefusalNaming(t, fixture.post(target.path, target.body), refused.expectedField, "只有現貨回測支援")
			})
		}
	}
}

func TestContractSubmitsRefuseAPortfolioThatNamesNoSymbolOfItsOwn(t *testing.T) {
	for _, target := range []struct{ name, path, body string }{
		{"a script", "/contract-backtests", fmt.Sprintf(contractBacktestBody, contractRouterScriptID, ","+spreading)},
		{"a trading strategy", "/trading-strategies/11/contract-backtests",
			fmt.Sprintf(contractTradingStrategyBacktestBody, ","+spreading)},
	} {
		t.Run(target.name, func(t *testing.T) {
			fixture := newContractBacktestRouterUnderTest(t)
			fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractRouterStrategyID).
				Return(aContractRouterStrategy(), nil).AnyTimes()

			requireRefusalNaming(t, fixture.post(target.path, withoutASymbol(target.body)), "portfolio.symbols", "只有現貨回測支援")
		})
	}
}

func withoutASymbol(body string) string {
	return strings.Replace(body, `"symbol":"BTCUSDT",`, "", 1)
}

func TestSpotSubmitsQueueAPortfolioAsOneRun(t *testing.T) {
	t.Run("a script", func(t *testing.T) {
		fixture := newBacktestRouterUnderTest(t)
		saved := fixture.runs.expectQueued()

		response := fixture.post(withoutASymbol(withSweep(backtestBody, spreading)))

		require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
		assert.Contains(t, response.Body.String(), `"symbol":"BTCUSDT,ETHUSDT"`)
		assert.Equal(t, "spotScript", saved.Kind)
		assert.Equal(t, []string{"btcusdt", "ETHUSDT"}, saved.Request.Portfolio.Symbols)
		assert.Equal(t, "0.4", saved.Request.Portfolio.Weights[1].String())
	})

	t.Run("a trading strategy", func(t *testing.T) {
		fixture := newTradingStrategyBacktestRouterUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), uint(11)).Return(aRoutedTradingStrategy("1h"), nil)
		saved := fixture.runs.expectQueued()

		response := fixture.send("/trading-strategies/11/backtests", withoutASymbol(withSweep(tradingStrategyBacktestBody, spreading)))

		require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
		assert.Equal(t, "BTCUSDT,ETHUSDT", saved.Symbol)
		assert.Equal(t, "spotTradingStrategy", saved.Kind)
		assert.NotNil(t, saved.Request.Portfolio)
	})
}

func TestSpotSubmitsRefuseAPortfolioThatCannotBeReplayed(t *testing.T) {
	testCases := []struct {
		name            string
		settings        []string
		expectedField   string
		expectedMessage string
	}{
		{"weights that miss one", []string{`"portfolio":{"symbols":["BTCUSDT","ETHUSDT"],"weights":[0.5,0.4]}`},
			"portfolio.weights", "0.9"},
		{"a parameter sweep", []string{spreading, stopLossSweep}, "parameterSweep", "參數掃描"},
		{"a walk-forward validation", []string{spreading, walkingForwardBy(1)}, "walkForwardValidation", "滾動驗證"},
		{"a setting no replay takes", []string{spreading, `"fillTiming":"whenever"`}, "fillTiming", ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name+", on a script", func(t *testing.T) {
			response := newBacktestRouterUnderTest(t).post(withSweep(backtestBody, strings.Join(testCase.settings, ",")))

			requireRefusalNaming(t, response, testCase.expectedField, testCase.expectedMessage)
		})

		t.Run(testCase.name+", on a trading strategy", func(t *testing.T) {
			fixture := newTradingStrategyBacktestRouterUnderTest(t)
			fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), uint(11)).
				Return(aRoutedTradingStrategy("1h"), nil)

			response := fixture.send("/trading-strategies/11/backtests",
				withSweep(tradingStrategyBacktestBody, strings.Join(testCase.settings, ",")))

			requireRefusalNaming(t, response, testCase.expectedField, testCase.expectedMessage)
		})
	}
}
