package controller_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/contractorderflowtest"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/tradingsymboltest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const (
	contractRouterScriptID        = uint(9)
	contractRouterKCandleScriptID = uint(10)
	contractRouterStrategyID      = uint(11)
)

const contractBacktestBody = `{
	"symbol":"BTCUSDT",
	"aggregationInterval":"1h",
	"startTime":"2026-08-29T00:00:00Z",
	"endTime":"2026-08-29T04:00:00Z",
	"strategyScriptId":%d,
	"initialCapital":"10000",
	"leverage":"5"
	%s
}`

type contractBacktestRouterUnderTest struct {
	engine                      *gin.Engine
	runs                        routerBacktestRuns
	contractTradingSymbolReader *backtest.MockContractTradingSymbolReader
	tradingStrategyRepository   *tradingstrategy.MockTradingStrategyRepository
}

func newContractBacktestRouterUnderTest(t *testing.T) contractBacktestRouterUnderTest {
	gin.SetMode(gin.TestMode)
	mockController := gomock.NewController(t)
	now := func() time.Time { return backtestRouterNow }

	kCandleContractRepository := contractkcandle.NewMockKCandleContractRepository(mockController)
	settlementRepository := contractmarketdata.NewMockContractFundingRateSettlementRepository(mockController)
	settlementRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]contractmarketdata.ContractFundingRateSettlement{}, nil).AnyTimes()
	settlementRepository.EXPECT().FindLatestBefore(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil).AnyTimes()
	statisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(mockController)
	statisticRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return([]contractmarketdata.ContractPositionStatistic{}, nil).AnyTimes()
	contractTradingSymbolReader := backtest.NewMockContractTradingSymbolReader(mockController)
	tierRepository := contractmarketdata.NewMockContractMaintenanceMarginTierRepository(mockController)
	tierRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return([]contractmarketdata.ContractMaintenanceMarginTier{}, nil).AnyTimes()
	contractIndicatorScriptProxy := indicator.NewMockContractIndicatorScriptProxy(mockController)

	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(mockController)
	strategyScriptRepository.EXPECT().FindOne(gomock.Any(), contractRouterScriptID).
		Return(strategyscript.StrategyScript{
			ID: contractRouterScriptID, OwnerID: testsupport.SignedInViewerID, Script: "the script",
			MarketDataKind: string(market.MarketDataKindContractKCandle),
		}, nil).AnyTimes()
	strategyScriptRepository.EXPECT().FindOne(gomock.Any(), contractRouterKCandleScriptID).
		Return(strategyscript.StrategyScript{
			ID: contractRouterKCandleScriptID, OwnerID: testsupport.SignedInViewerID, Script: "the script",
			MarketDataKind: string(market.MarketDataKindKCandle),
		}, nil).AnyTimes()
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(mockController)
	publishedStrategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).AnyTimes()
	tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(mockController)

	strategyScriptService := strategyscript.NewStrategyScriptService(strategyScriptRepository, publishedStrategyScriptRepository)
	backtestService := service.NewBacktestService(
		kcandle.NewMockKCandleRepository(mockController), indicator.NewMockIndicatorScriptProxy(mockController),
		now, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), backtestRouterQueryMaxResults, 0)
	contractBacktestService := service.NewContractBacktestService(
		kCandleContractRepository, settlementRepository, statisticRepository,
		contractTradingSymbolReader, tierRepository, contractIndicatorScriptProxy, contractorderflowtest.NoOrderFlow(t), now, backtestRouterQueryMaxResults, 0)

	runs := newRouterBacktestRuns(t, mockController, now, testsupport.NeverSleeps(t), backtestService, contractBacktestService)
	parameterSweepService := service.NewBacktestParameterSweepService(backtestService, contractBacktestService, 100)
	walkForwardService := service.NewBacktestWalkForwardValidationService(parameterSweepService, now, 100)

	backtestController := controller.NewBacktestController(application.NewBacktestApplication(
		strategyScriptService, backtestService, contractBacktestService, runs.backtestRunService, parameterSweepService,
		walkForwardService, nil))
	tradingStrategyBacktestController := controller.NewTradingStrategyBacktestController(
		application.NewTradingStrategyBacktestApplication(
			tradingstrategy.NewTradingStrategyService(tradingStrategyRepository),
			service.NewBacktestSignalSourceService(strategyScriptService), backtestService, contractBacktestService, runs.backtestRunService,
			parameterSweepService, walkForwardService, nil, time.Minute))

	engine := gin.New()
	engine.POST("/contract-backtests", testsupport.DoorOpenFor(t, testsupport.SignedInViewerID), backtestController.SubmitContractBacktest)
	engine.POST("/trading-strategies/:id/contract-backtests", testsupport.DoorOpenFor(t, testsupport.SignedInViewerID),
		tradingStrategyBacktestController.SubmitContractTradingStrategyBacktest)

	return contractBacktestRouterUnderTest{
		engine:                      engine,
		runs:                        runs,
		contractTradingSymbolReader: contractTradingSymbolReader,
		tradingStrategyRepository:   tradingStrategyRepository,
	}
}

func (fixture contractBacktestRouterUnderTest) post(path string, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()
	fixture.engine.ServeHTTP(recorder, request)

	return recorder
}

func (fixture contractBacktestRouterUnderTest) expectASpecifiedSymbol() {
	confirmedAt := backtestRouterStart
	fundingIntervalHours := 8
	fixture.contractTradingSymbolReader.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.ContractTradingSymbol{
			Symbol:                 "BTCUSDT",
			QuantityStep:           decimal.NewNullDecimal(decimal.RequireFromString("0.001")),
			MaintenanceMarginRate:  decimal.NewNullDecimal(decimal.RequireFromString("0.005")),
			FundingIntervalHours:   &fundingIntervalHours,
			SpecificationUpdatedAt: &confirmedAt,
		}, true, nil).AnyTimes()
}

// aContractRouterStrategy is the signed-in viewer's one-source contract strategy.
func aContractRouterStrategy() tradingstrategy.TradingStrategy {
	return tradingstrategy.TradingStrategy{
		ID: contractRouterStrategyID, OwnerID: testsupport.SignedInViewerID, Name: "合約",
		MarketDataKind: "contractKCandle",
		SignalSources: []tradingstrategy.TradingStrategySignalSource{{
			Label: "A", StrategyScriptID: contractRouterScriptID, AggregationInterval: "1h",
		}},
		ConditionNodes: []tradingstrategy.TradingStrategyConditionNode{
			{ID: 1, Side: "buy", SourceLabel: "A", ExpectedSignal: "buy"},
			{ID: 2, Side: "sell", SourceLabel: "A", ExpectedSignal: "sell"},
		},
	}
}

const contractTradingStrategyBacktestBody = `{
	"symbol":"BTCUSDT",
	"startTime":"2026-08-29T00:00:00Z",
	"endTime":"2026-08-29T04:00:00Z",
	"initialCapital":"10000",
	"leverage":"5"
	%s
}`

func TestSubmitContractBacktestEndpoint(t *testing.T) {
	t.Run("a valid contract replay is queued with its leverage and trading mode", func(t *testing.T) {
		fixture := newContractBacktestRouterUnderTest(t)
		fixture.expectASpecifiedSymbol()
		saved := fixture.runs.expectQueued()

		response := fixture.post("/contract-backtests", fmt.Sprintf(contractBacktestBody, 9,
			`,"tradingMode":"longOnly","fillTiming":"nextOpen","validationStartTime":"2026-08-29T01:00:00Z"`))

		require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
		body := map[string]any{}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
		assert.Equal(t, "contractScript", body["kind"])
		assert.Equal(t, "queued", body["status"])
		assert.Equal(t, "5", body["leverage"])
		assert.Equal(t, "longOnly", body["tradingMode"])
		assert.Equal(t, float64(contractRouterScriptID), body["strategyScriptId"])
		assert.NotContains(t, body, "result")
		require.NotNil(t, saved.Request.ContractScript)
		assert.Equal(t, "nextOpen", saved.Request.ContractScript.FillTiming)
		assert.True(t, backtestRouterStart.Add(time.Hour).Equal(saved.Request.ContractScript.ValidationStartTime))
	})

	t.Run("a written script is queued as written, knobs included", func(t *testing.T) {
		fixture := newContractBacktestRouterUnderTest(t)
		fixture.expectASpecifiedSymbol()
		saved := fixture.runs.expectQueued()

		response := fixture.post("/contract-backtests", `{
			"symbol":"BTCUSDT",
			"aggregationInterval":"1h",
			"startTime":"2026-08-29T00:00:00Z",
			"endTime":"2026-08-29T04:00:00Z",
			"script":"written here",
			"parameters":[{"name":"回看根數","kind":"lookbackCount","defaultValue":20}],
			"parameterValues":[{"name":"回看根數","value":5}],
			"initialCapital":"10000"
		}`)

		require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
		assert.Equal(t, "written here", saved.Request.ContractScript.Script)
		assert.Equal(t, 5.0, saved.Request.ContractScript.ParameterValues[0].Value)
		assert.Nil(t, saved.StrategyScriptID)
	})

	t.Run("a contract trading strategy is queued under the trading mode it was sent and its name", func(t *testing.T) {
		fixture := newContractBacktestRouterUnderTest(t)
		fixture.expectASpecifiedSymbol()
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractRouterStrategyID).
			Return(aContractRouterStrategy(), nil)
		fixture.runs.expectQueued()

		response := fixture.post("/trading-strategies/11/contract-backtests",
			fmt.Sprintf(contractTradingStrategyBacktestBody, `,"tradingMode":"longOnly"`))

		require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
		body := map[string]any{}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
		assert.Equal(t, "contractTradingStrategy", body["kind"])
		assert.Equal(t, "longOnly", body["tradingMode"])
		assert.Equal(t, float64(contractRouterStrategyID), body["tradingStrategyId"])
		assert.Nil(t, body["strategyScriptId"])
		assert.Equal(t, "合約", body["subjectName"])
	})
}

func TestSubmitContractBacktestEndpointRefusesBeforeQueueing(t *testing.T) {
	testCases := []struct {
		name            string
		path            string
		body            string
		expectedStatus  int
		expectedField   string
		expectedMessage string
	}{
		{
			name: "a K candle strategy script is the caller's choice, not a script failure",
			path: "/contract-backtests", body: fmt.Sprintf(contractBacktestBody, 10, ""),
			expectedStatus: http.StatusBadRequest, expectedMessage: "吃的是 K 線",
		},
		{
			name: "a refused figure names the field it came from",
			path: "/contract-backtests", body: fmt.Sprintf(contractBacktestBody, 9, `,"slippagePercentage":"-1"`),
			expectedStatus: http.StatusBadRequest, expectedField: "slippage",
		},
		{
			name: "an unknown fill timing names its field",
			path: "/contract-backtests", body: fmt.Sprintf(contractBacktestBody, 9, `,"fillTiming":"intraday"`),
			expectedStatus: http.StatusBadRequest, expectedField: "fillTiming",
		},
		{
			name:           "a trading mode no replay can face names the field",
			path:           "/trading-strategies/11/contract-backtests",
			body:           fmt.Sprintf(contractTradingStrategyBacktestBody, `,"tradingMode":"sideways"`),
			expectedStatus: http.StatusBadRequest, expectedField: "tradingMode",
		},
		{name: "a contract replay body that is not JSON", path: "/contract-backtests", body: "not json",
			expectedStatus: http.StatusBadRequest},
		{
			name: "a contract replay naming a script and carrying one", path: "/contract-backtests",
			body:           `{"strategyScriptId":9,"script":"written here","symbol":"BTCUSDT"}`,
			expectedStatus: http.StatusBadRequest,
		},
		{name: "a trading strategy replay body that is not JSON", path: "/trading-strategies/11/contract-backtests",
			body: "not json", expectedStatus: http.StatusBadRequest},
		{name: "a trading strategy identifier that is not a number", path: "/trading-strategies/abc/contract-backtests",
			body: "{}", expectedStatus: http.StatusBadRequest},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newContractBacktestRouterUnderTest(t)
			fixture.expectASpecifiedSymbol()
			fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractRouterStrategyID).
				Return(aContractRouterStrategy(), nil).AnyTimes()
			fixture.runs.ownerHasActive(0)

			response := fixture.post(testCase.path, testCase.body)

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

func TestSubmitContractTradingStrategyBacktestEndpointForSomebodyElsesStrategy(t *testing.T) {
	fixture := newContractBacktestRouterUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractRouterStrategyID).
		Return(tradingstrategy.TradingStrategy{}, tradingstrategy.TradingStrategyNotFound(contractRouterStrategyID))

	response := fixture.post("/trading-strategies/11/contract-backtests", fmt.Sprintf(contractTradingStrategyBacktestBody, ""))

	assert.Equal(t, http.StatusNotFound, response.Code)
}

func TestSubmitContractBacktestEndpointsAtTheOwnerLimit(t *testing.T) {
	for _, path := range []string{"/contract-backtests", "/trading-strategies/11/contract-backtests"} {
		t.Run(path, func(t *testing.T) {
			fixture := newContractBacktestRouterUnderTest(t)
			fixture.expectASpecifiedSymbol()
			fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractRouterStrategyID).
				Return(aContractRouterStrategy(), nil).AnyTimes()
			fixture.runs.ownerHasActive(routerBacktestRunOwnerActiveLimit)

			body := fmt.Sprintf(contractBacktestBody, 9, "")
			if path != "/contract-backtests" {
				body = fmt.Sprintf(contractTradingStrategyBacktestBody, "")
			}
			response := fixture.post(path, body)

			require.Equal(t, http.StatusTooManyRequests, response.Code)
			assert.JSONEq(t, `{"message":"你同時最多 3 筆回測在排隊或進行中，等其中一筆結束再送","ownerActiveLimit":3}`,
				response.Body.String())
		})
	}
}

func TestContractBacktestEndpointsNeedASignedInCaller(t *testing.T) {
	for _, path := range []string{"/contract-backtests", "/trading-strategies/11/contract-backtests"} {
		t.Run(path, func(t *testing.T) {
			fixture := newContractBacktestRouterUnderTest(t)

			response := testsupport.RequestWithoutProof(fixture.engine, http.MethodPost, path, "{}")

			assert.Equal(t, http.StatusUnauthorized, response.Code)
		})
	}
}

func TestReplayingAContractWithoutATradingSpecificationIsRefusedInWords(t *testing.T) {
	fixture := newContractBacktestRouterUnderTest(t)
	fixture.contractTradingSymbolReader.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.ContractTradingSymbol{}, false, nil).AnyTimes()

	response := fixture.post("/contract-backtests", fmt.Sprintf(contractBacktestBody, contractRouterScriptID, ""))

	assert.Equal(t, http.StatusBadRequest, response.Code)
	assert.JSONEq(t,
		`{"message": "backtest validation failed: 這個合約標的還沒有交易規格，說不出它的倉位什麼時候撐不住——請先把它加入合約追蹤名單，等規格刷新之後再重演"}`,
		response.Body.String())
}
