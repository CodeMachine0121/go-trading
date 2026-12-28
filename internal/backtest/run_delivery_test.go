package backtest

import (
	"context"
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
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/tradingsymboltest"
)

type backtestRunRouterUnderTest struct {
	engine *gin.Engine
	runs   routerBacktestRuns
	// now and sleep fail the test until it says what time it is, or that a read may wait.
	now   func() time.Time
	sleep func(time.Duration)
}

func newBacktestRunRouterUnderTest(t *testing.T) *backtestRunRouterUnderTest {
	gin.SetMode(gin.TestMode)
	fixture := &backtestRunRouterUnderTest{now: testsupport.NeverReadsTime(t), sleep: testsupport.NeverSleeps(t)}
	runs := newRouterBacktestRuns(t,
		func() time.Time { return fixture.now() }, func(pause time.Duration) { fixture.sleep(pause) }, nil, nil)
	backtestRunHandler := NewBacktestRunHandler(
		runs.backtestRunUseCase)

	engine := gin.New()
	engine.GET("/backtest-runs", testsupport.DoorOpenFor(t, testsupport.SignedInViewerID), backtestRunHandler.List)
	engine.GET("/backtest-runs/:id", testsupport.DoorOpenFor(t, testsupport.SignedInViewerID), backtestRunHandler.Get)
	engine.POST("/backtest-runs/:id/cancel", testsupport.DoorOpenFor(t, testsupport.SignedInViewerID), backtestRunHandler.Cancel)

	fixture.engine, fixture.runs = engine, runs

	return fixture
}

func (b backtestRunRouterUnderTest) send(method string, target string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, nil)
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()
	b.engine.ServeHTTP(recorder, request)

	return recorder
}

func aStoredBacktestRun(id uint, status BacktestRunStatusVo) BacktestRun {
	return BacktestRun{
		ID: id, OwnerID: testsupport.SignedInViewerID, Kind: string(BacktestRunSpotScript), Symbol: "BTCUSDT", Interval: "1h",
		StartTime: backtestRouterStart, EndTime: backtestRouterStart.Add(4 * time.Hour),
		Status: string(status), SubmittedAt: backtestRouterNow,
	}
}

func aSucceededBacktestRun(id uint, kind BacktestRunKindVo) BacktestRun {
	backtestRun := aStoredBacktestRun(id, BacktestRunSucceeded)
	backtestRun.Kind = string(kind)
	totalReturnRate, maximumDrawdown, tradeCount := 0.255, 0.101, 4
	finishedAt := backtestRouterNow.Add(time.Hour)
	backtestRun.TotalReturnRate, backtestRun.MaximumDrawdown, backtestRun.TradeCount =
		&totalReturnRate, &maximumDrawdown, &tradeCount
	backtestRun.FinishedAt = &finishedAt
	if kind == BacktestRunContractScript {
		backtestRun.Leverage = decimal.NewNullDecimal(decimal.RequireFromString("5"))
		backtestRun.TradingMode = "longShort"
	}

	return backtestRun
}

func TestBacktestRunHandler_GetBacktestRunEndpointAnswersTheReportExactlyAsTheReplayWrites(t *testing.T) {
	winRate := 0.5
	spotReport := BacktestResultDto{
		Symbol: "BTCUSDT", Interval: "1h", UsedCandleCount: 4,
		Summary:      BacktestSummaryDto{FinalEquity: decimal.RequireFromString("12550"), TotalReturnRate: 0.255, WinRate: &winRate},
		ClosedTrades: []position.ClosedTradeDto{},
		EquityCurve:  []EquityPointDto{{OpenTime: backtestRouterStart, Equity: decimal.RequireFromString("10000")}},
		FillTiming:   "close",
	}
	contractReport := ContractBacktestResultDto{
		Symbol: "BTCUSDT", Interval: "1h", TradingMode: "longShort", Leverage: decimal.NewFromInt(5),
		ClosedTrades: []position.ContractClosedTradeDto{}, EquityCurve: []EquityPointDto{}, FillTiming: "nextOpen",
		InSample:   &ContractBacktestResultDto{Symbol: "BTCUSDT", UsedCandleCount: 3, TradingMode: "longShort"},
		Validation: &ContractBacktestResultDto{Symbol: "BTCUSDT", UsedCandleCount: 1, TradingMode: "longShort"},
	}
	contractLeverage, contractTradingMode := "5", "longShort"
	testCases := []struct {
		name                string
		backtestRun         BacktestRun
		result              BacktestRunResult
		expectedResult      BacktestRunResultDto
		expectedLeverage    *string
		expectedTradingMode *string
		// splitForValidation pins that both replayed parts come back with the report.
		splitForValidation bool
	}{
		{
			name:           "a spot run",
			backtestRun:    aSucceededBacktestRun(12, BacktestRunSpotScript),
			result:         BacktestRunResult{BacktestRunID: 12, SpotResult: &spotReport},
			expectedResult: BacktestRunResultDto{Spot: &spotReport},
		},
		{
			name:             "a contract run",
			backtestRun:      aSucceededBacktestRun(12, BacktestRunContractScript),
			result:           BacktestRunResult{BacktestRunID: 12, ContractResult: &contractReport},
			expectedResult:   BacktestRunResultDto{Contract: &contractReport},
			expectedLeverage: &contractLeverage, expectedTradingMode: &contractTradingMode, splitForValidation: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBacktestRunRouterUnderTest(t)
			fixture.now = func() time.Time { return backtestRouterNow }
			fixture.runs.runRepository.EXPECT().FindByOwnerAndID(mock.Anything, testsupport.SignedInViewerID, uint(12)).
				Return(testCase.backtestRun, true, nil).Once()
			fixture.runs.resultRepository.EXPECT().FindByRun(mock.Anything, uint(12)).Return(testCase.result, true, nil).Once()

			response := fixture.send(http.MethodGet, "/backtest-runs/12")

			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			body := map[string]json.RawMessage{}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
			expectedResult, err := json.Marshal(testCase.expectedResult)
			require.NoError(t, err)
			assert.JSONEq(t, string(expectedResult), string(body["result"]))
			fields := map[string]any{}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &fields))
			assert.Equal(t, "succeeded", fields["status"])
			assert.Equal(t, float64(100), fields["progressPercent"])
			assert.Equal(t, 0.255, fields["totalReturnRate"])
			assert.Equal(t, 0.101, fields["maximumDrawdown"])
			assert.Equal(t, float64(4), fields["tradeCount"])
			contractTerms := struct {
				Leverage    *string `json:"leverage"`
				TradingMode *string `json:"tradingMode"`
			}{}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &contractTerms))
			assert.Equal(t, testCase.expectedLeverage, contractTerms.Leverage)
			assert.Equal(t, testCase.expectedTradingMode, contractTerms.TradingMode)
			if testCase.splitForValidation {
				result := fields["result"].(map[string]any)
				assert.Contains(t, result, "inSample")
				assert.Contains(t, result, "validation")
			}
		})
	}
}

func TestBacktestRunHandler_GetBacktestRunEndpointForARunNotYetDone(t *testing.T) {
	testCases := []struct {
		name            string
		backtestRun     func() BacktestRun
		expectedStatus  string
		expectedPercent float64
		expectedReason  string
	}{
		{
			name:           "a queued run has no report",
			backtestRun:    func() BacktestRun { return aStoredBacktestRun(12, BacktestRunQueued) },
			expectedStatus: "queued",
		},
		{
			name: "a running run says how far it has got",
			backtestRun: func() BacktestRun {
				backtestRun := aStoredBacktestRun(13, BacktestRunRunning)
				backtestRun.CompletedBarCount, backtestRun.TotalBarCount = 120, 480
				return backtestRun
			},
			expectedStatus: "running", expectedPercent: 25,
		},
		{
			name: "a failed run keeps why",
			backtestRun: func() BacktestRun {
				backtestRun := aStoredBacktestRun(14, BacktestRunFailed)
				backtestRun.FailureReason = "超過時間上限"
				return backtestRun
			},
			expectedStatus: "failed", expectedReason: "超過時間上限",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBacktestRunRouterUnderTest(t)
			fixture.now = func() time.Time { return backtestRouterNow }
			backtestRun := testCase.backtestRun()
			fixture.runs.runRepository.EXPECT().FindByOwnerAndID(mock.Anything, testsupport.SignedInViewerID, backtestRun.ID).
				Return(backtestRun, true, nil).Once()

			response := fixture.send(http.MethodGet, "/backtest-runs/"+jsonNumber(backtestRun.ID))

			require.Equal(t, http.StatusOK, response.Code)
			body := map[string]any{}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
			result, hasResult := body["result"]
			assert.True(t, hasResult)
			assert.Nil(t, result)
			assert.Equal(t, testCase.expectedStatus, body["status"])
			assert.Equal(t, testCase.expectedPercent, body["progressPercent"])
			assert.Equal(t, testCase.expectedReason, body["failureReason"])
			assert.Nil(t, body["totalReturnRate"])
		})
	}
}

func TestBacktestRunHandler_GetBacktestRunEndpointWaitsUntilTheRunEnds(t *testing.T) {
	fixture := newBacktestRunRouterUnderTest(t)
	clock := backtestRouterNow
	fixture.now = func() time.Time { return clock }
	pauses := []time.Duration{}
	fixture.sleep = func(pause time.Duration) {
		pauses = append(pauses, pause)
		clock = clock.Add(pause)
	}
	running := aStoredBacktestRun(12, BacktestRunRunning)
	failed := aStoredBacktestRun(12, BacktestRunFailed)
	mock.InOrder(
		fixture.runs.runRepository.EXPECT().FindByOwnerAndID(mock.Anything, testsupport.SignedInViewerID, uint(12)).Return(running, true, nil).Times(2),
		fixture.runs.runRepository.EXPECT().FindByOwnerAndID(mock.Anything, testsupport.SignedInViewerID, uint(12)).Return(failed, true, nil).Once(),
	)

	response := fixture.send(http.MethodGet, "/backtest-runs/12?waitSeconds=30")

	require.Equal(t, http.StatusOK, response.Code)
	assert.Contains(t, response.Body.String(), `"status":"failed"`)
	assert.Equal(t, []time.Duration{time.Second, time.Second}, pauses)
}

func TestBacktestRunHandler_GetBacktestRunEndpointGivesUpWaitingAfterAMinuteAtMost(t *testing.T) {
	fixture := newBacktestRunRouterUnderTest(t)
	clock := backtestRouterNow
	fixture.now = func() time.Time { return clock }
	sleeps := 0
	fixture.sleep = func(pause time.Duration) {
		assert.Equal(t, time.Second, pause)
		sleeps++
		clock = clock.Add(pause)
	}
	fixture.runs.runRepository.EXPECT().FindByOwnerAndID(mock.Anything, testsupport.SignedInViewerID, uint(12)).
		Return(aStoredBacktestRun(12, BacktestRunRunning), true, nil).Maybe()

	response := fixture.send(http.MethodGet, "/backtest-runs/12?waitSeconds=600")

	require.Equal(t, http.StatusOK, response.Code)
	assert.Contains(t, response.Body.String(), `"status":"running"`)
	assert.Equal(t, 60, sleeps)
}

func TestBacktestRunHandler_GetBacktestRunEndpointForARunThatIsNotTheViewers(t *testing.T) {
	fixture := newBacktestRunRouterUnderTest(t)
	fixture.now = func() time.Time { return backtestRouterNow }
	fixture.runs.runRepository.EXPECT().FindByOwnerAndID(mock.Anything, testsupport.SignedInViewerID, uint(16)).
		Return(BacktestRun{}, false, nil).Once()

	response := fixture.send(http.MethodGet, "/backtest-runs/16")

	assert.Equal(t, http.StatusNotFound, response.Code)
}

func TestBacktestRunHandler_ListBacktestRunsEndpoint(t *testing.T) {
	testCases := []struct {
		name           string
		target         string
		expectedFilter BacktestRunListQueryDto
	}{
		{name: "no limit is twenty", target: "/backtest-runs", expectedFilter: BacktestRunListQueryDto{Limit: 20}},
		{name: "five hundred is two hundred", target: "/backtest-runs?limit=500",
			expectedFilter: BacktestRunListQueryDto{Limit: 200}},
		{name: "an unreadable limit is twenty", target: "/backtest-runs?limit=many",
			expectedFilter: BacktestRunListQueryDto{Limit: 20}},
		{name: "status and source filters pass through",
			target: "/backtest-runs?status=failed&strategyScriptId=88&tradingStrategyId=7&limit=5",
			expectedFilter: BacktestRunListQueryDto{
				Status: "failed", StrategyScriptID: 88, TradingStrategyID: 7, Limit: 5,
			}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBacktestRunRouterUnderTest(t)
			fixture.runs.runRepository.EXPECT().
				ListPageByOwner(mock.Anything, testsupport.SignedInViewerID, testCase.expectedFilter).
				Return([]BacktestRun{aSucceededBacktestRun(12, BacktestRunSpotScript)}, int64(25), nil).Once()

			response := fixture.send(http.MethodGet, testCase.target)

			require.Equal(t, http.StatusOK, response.Code)
			body := struct {
				Runs       []map[string]any `json:"runs"`
				TotalCount int              `json:"totalCount"`
			}{}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
			assert.Equal(t, 25, body.TotalCount)
			require.Len(t, body.Runs, 1)
			assert.Equal(t, "succeeded", body.Runs[0]["status"])
			assert.Equal(t, 0.255, body.Runs[0]["totalReturnRate"])
			assert.Equal(t, 0.101, body.Runs[0]["maximumDrawdown"])
			assert.Equal(t, float64(4), body.Runs[0]["tradeCount"])
			assert.NotContains(t, body.Runs[0], "result")
		})
	}
}

// TestBacktestRunHandler_ListBacktestRunsEndpointRowsKeepTheirJson pins whole rows, so not one key may appear, vanish
// or move unnoticed.
func TestBacktestRunHandler_ListBacktestRunsEndpointRowsKeepTheirJson(t *testing.T) {
	const succeededSpotRow = `{"id":12,"kind":"spotScript","status":"succeeded","progressPercent":100,"symbol":"%s",` +
		`"interval":"1h","startTime":"2026-08-29T00:00:00Z","endTime":"2026-08-29T04:00:00Z","leverage":null,"tradingMode":null,` +
		`"executionMode":"%s","strategyScriptId":null,"tradingStrategyId":null,"subjectName":"","submittedAt":"%s",` +
		`"startedAt":null,"finishedAt":"%s","totalReturnRate":0.255,"maximumDrawdown":0.101,"tradeCount":4,"failureReason":""}`
	submittedAt, finishedAt := backtestRouterNow.UTC().Format(time.RFC3339), backtestRouterNow.Add(time.Hour).UTC().Format(time.RFC3339)
	accumulation := BacktestExecutionDto{
		ExecutionMode:    " DCAaccumulation ",
		RecurringDeposit: &RecurringDepositDto{Amount: decimal.NewFromInt(10000)},
		OrderSizing:      &OrderSizingDto{Mode: "halfRemainingBudget"},
	}
	spotRow := func(symbol string, executionMode string) string {
		return fmt.Sprintf(succeededSpotRow, symbol, executionMode, submittedAt, finishedAt)
	}
	testCases := []struct {
		name     string
		symbol   string
		kind     BacktestRunKindVo
		request  BacktestRunRequestDto
		expected string
	}{
		{"a run that names no execution mode", "BTCUSDT", BacktestRunSpotScript,
			BacktestRunRequestDto{SpotScript: &BacktestRequestDto{}}, spotRow("BTCUSDT", "singlePosition")},
		{"a run naming the single position", "BTCUSDT", BacktestRunSpotScript,
			BacktestRunRequestDto{SpotScript: &BacktestRequestDto{
				Execution: BacktestExecutionDto{ExecutionMode: "singleposition"}}}, spotRow("BTCUSDT", "singlePosition")},
		{"an accumulating script", "BTCUSDT", BacktestRunSpotScript,
			BacktestRunRequestDto{SpotScript: &BacktestRequestDto{Execution: accumulation}},
			spotRow("BTCUSDT", "dcaAccumulation")},
		{"an accumulating portfolio", "0050,2330", BacktestRunSpotScript,
			BacktestRunRequestDto{SpotScript: &BacktestRequestDto{Execution: accumulation},
				Portfolio: &BacktestPortfolioDto{Symbols: []string{"0050", "2330"}}},
			spotRow("0050,2330", "dcaAccumulation")},
		{"an accumulating trading strategy", "BTCUSDT", BacktestRunSpotTradingStrategy,
			BacktestRunRequestDto{SpotTradingStrategy: &TradingStrategyBacktestRequestDto{Execution: accumulation}},
			strings.Replace(spotRow("BTCUSDT", "dcaAccumulation"), "spotScript", "spotTradingStrategy", 1)},
		{"a contract run", "BTCUSDT", BacktestRunContractScript,
			BacktestRunRequestDto{ContractScript: &ContractBacktestRequestDto{}},
			strings.NewReplacer("spotScript", "contractScript", `"leverage":null,"tradingMode":null`,
				`"leverage":"5","tradingMode":"longShort"`).Replace(spotRow("BTCUSDT", "singlePosition"))},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBacktestRunRouterUnderTest(t)
			backtestRun := aSucceededBacktestRun(12, testCase.kind)
			backtestRun.Symbol, backtestRun.Request = testCase.symbol, testCase.request
			fixture.runs.runRepository.EXPECT().ListPageByOwner(mock.Anything, testsupport.SignedInViewerID, mock.Anything).
				Return([]BacktestRun{backtestRun}, int64(1), nil).Once()

			response := fixture.send(http.MethodGet, "/backtest-runs")

			require.Equal(t, http.StatusOK, response.Code)
			assert.Equal(t, `{"runs":[`+testCase.expected+`],"totalCount":1}`, response.Body.String())
		})
	}
}

func TestBacktestRunHandler_ListBacktestRunsEndpointWithNoRunsAnswersAnEmptyList(t *testing.T) {
	fixture := newBacktestRunRouterUnderTest(t)
	fixture.runs.runRepository.EXPECT().ListPageByOwner(mock.Anything, testsupport.SignedInViewerID, mock.Anything).
		Return(nil, int64(0), nil).Once()

	response := fixture.send(http.MethodGet, "/backtest-runs")

	require.Equal(t, http.StatusOK, response.Code)
	assert.JSONEq(t, `{"runs":[],"totalCount":0}`, response.Body.String())
}

func TestBacktestRunHandler_CancelBacktestRunEndpoint(t *testing.T) {
	t.Run("a queued run of the viewer becomes cancelled", func(t *testing.T) {
		fixture := newBacktestRunRouterUnderTest(t)
		fixture.now = func() time.Time { return backtestRouterNow }
		fixture.runs.runRepository.EXPECT().FindByOwnerAndID(mock.Anything, testsupport.SignedInViewerID, uint(20)).
			Return(aStoredBacktestRun(20, BacktestRunQueued), true, nil).Once()
		fixture.runs.runRepository.EXPECT().CancelIfActive(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, backtestRun BacktestRun) (bool, error) {
				assert.Equal(t, "cancelled", backtestRun.Status)
				assert.Equal(t, testsupport.SignedInViewerID, backtestRun.OwnerID)
				return true, nil
			}).Once()

		response := fixture.send(http.MethodPost, "/backtest-runs/20/cancel")

		require.Equal(t, http.StatusOK, response.Code)
		body := map[string]any{}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
		assert.Equal(t, "cancelled", body["status"])
		assert.Equal(t, "2026-08-30T00:00:00Z", body["finishedAt"])
	})

	t.Run("a run already ended is refused as such", func(t *testing.T) {
		fixture := newBacktestRunRouterUnderTest(t)
		fixture.now = func() time.Time { return backtestRouterNow }
		fixture.runs.runRepository.EXPECT().FindByOwnerAndID(mock.Anything, testsupport.SignedInViewerID, uint(22)).
			Return(aSucceededBacktestRun(22, BacktestRunSpotScript), true, nil).Once()

		response := fixture.send(http.MethodPost, "/backtest-runs/22/cancel")

		require.Equal(t, http.StatusConflict, response.Code)
		assert.Contains(t, response.Body.String(), "已經結束")
	})

	t.Run("a run that ends between the read and the cancel is refused the same way", func(t *testing.T) {
		fixture := newBacktestRunRouterUnderTest(t)
		fixture.now = func() time.Time { return backtestRouterNow }
		fixture.runs.runRepository.EXPECT().FindByOwnerAndID(mock.Anything, testsupport.SignedInViewerID, uint(21)).
			Return(aStoredBacktestRun(21, BacktestRunRunning), true, nil).Once()
		fixture.runs.runRepository.EXPECT().CancelIfActive(mock.Anything, mock.Anything).Return(false, nil).Once()

		response := fixture.send(http.MethodPost, "/backtest-runs/21/cancel")

		assert.Equal(t, http.StatusConflict, response.Code)
	})

	t.Run("somebody else's run is not found and left alone", func(t *testing.T) {
		fixture := newBacktestRunRouterUnderTest(t)
		fixture.now = func() time.Time { return backtestRouterNow }
		fixture.runs.runRepository.EXPECT().FindByOwnerAndID(mock.Anything, testsupport.SignedInViewerID, uint(25)).
			Return(BacktestRun{}, false, nil).Once()

		response := fixture.send(http.MethodPost, "/backtest-runs/25/cancel")

		assert.Equal(t, http.StatusNotFound, response.Code)
	})
}

func TestBacktestRunHandler_EndpointsRefuseAnUnreadableIdentifier(t *testing.T) {
	for _, target := range []string{"/backtest-runs/abc", "/backtest-runs/0/cancel"} {
		t.Run(target, func(t *testing.T) {
			fixture := newBacktestRunRouterUnderTest(t)
			method := http.MethodGet
			if target == "/backtest-runs/0/cancel" {
				method = http.MethodPost
			}

			response := fixture.send(method, target)

			assert.Equal(t, http.StatusBadRequest, response.Code)
		})
	}
}

func TestBacktestRunHandler_EndpointsWhenStorageFails(t *testing.T) {
	fixture := newBacktestRunRouterUnderTest(t)
	fixture.runs.runRepository.EXPECT().ListPageByOwner(mock.Anything, testsupport.SignedInViewerID, mock.Anything).
		Return(nil, int64(0), assert.AnError).Once()

	response := fixture.send(http.MethodGet, "/backtest-runs")

	assert.Equal(t, http.StatusBadGateway, response.Code)
}

func TestBacktestRunHandler_EndpointsNeedASignedInCaller(t *testing.T) {
	fixture := newBacktestRunRouterUnderTest(t)
	for _, route := range []struct{ method, target string }{
		{http.MethodGet, "/backtest-runs"}, {http.MethodGet, "/backtest-runs/12"},
		{http.MethodPost, "/backtest-runs/12/cancel"},
	} {
		response := testsupport.RequestWithoutProof(fixture.engine, route.method, route.target, "")
		assert.Equal(t, http.StatusUnauthorized, response.Code, route.target)
	}
}

func jsonNumber(id uint) string {
	encoded, _ := json.Marshal(id)

	return string(encoded)
}

const (
	routerBacktestRunOwnerActiveLimit = 3
	queuedBacktestRunID               = uint(31)
)

// routerBacktestRuns is the real run service over mocked storage; a submit that should leave nothing behind simply
// never expects a save.
type routerBacktestRuns struct {
	backtestRunUseCase *BacktestRunUseCase
	runRepository      *MockBacktestRunRepository
	resultRepository   *MockBacktestRunResultRepository
}

func newRouterBacktestRuns(
	t *testing.T,
	now func() time.Time,
	sleep func(time.Duration),
	backtestUseCase *BacktestUseCase,
	contractBacktestUseCase *ContractBacktestUseCase,
) routerBacktestRuns {
	t.Helper()
	runRepository := NewMockBacktestRunRepository(t)
	resultRepository := NewMockBacktestRunResultRepository(t)
	transactionRepository := NewMockTransactionRepository(t)
	transactionRepository.EXPECT().Atomically(mock.Anything, mock.Anything).
		RunAndReturn(func(ctx context.Context, work func(context.Context) error) error {
			return work(ctx)
		}).Maybe()
	parameterSweepUseCase := NewBacktestParameterSweepUseCase(backtestUseCase, contractBacktestUseCase, 100)

	return routerBacktestRuns{
		backtestRunUseCase: NewBacktestRunUseCase(
			runRepository, resultRepository, transactionRepository, now, sleep,
			backtestUseCase, contractBacktestUseCase, parameterSweepUseCase, NewBacktestWalkForwardValidationUseCase(parameterSweepUseCase, now, 100), NewBacktestPortfolioUseCase(backtestUseCase, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog()),
			NewBacktestRunAdmissionDomain(routerBacktestRunOwnerActiveLimit), BacktestRunSettingsDto{
				ReplicaName: "replica-a", TimeAllowance: 30 * time.Minute, ProgressWriteEveryBars: 100,
				StatusCheckInterval: time.Minute,
			}),
		runRepository:    runRepository,
		resultRepository: resultRepository,
	}
}

// ownerHasActive answers the per-owner count the submit checks against the limit.
func (r routerBacktestRuns) ownerHasActive(activeCount int) {
	r.runRepository.EXPECT().CountActiveByOwner(mock.Anything, testsupport.SignedInViewerID).
		Return(activeCount, nil).Maybe()
}

// expectQueued accepts exactly one save and hands back what was saved.
func (r routerBacktestRuns) expectQueued() *BacktestRun {
	r.ownerHasActive(0)
	saved := &BacktestRun{}
	r.runRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, backtestRun BacktestRun) (BacktestRun, error) {
			backtestRun.ID = queuedBacktestRunID
			*saved = backtestRun

			return backtestRun, nil
		}).Once()

	return saved
}
