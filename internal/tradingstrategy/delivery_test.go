package tradingstrategy_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/autoordertest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type tradingStrategyRouterUnderTest struct {
	engine                    *gin.Engine
	tradingStrategyRepository *tradingstrategy.MockTradingStrategyRepository
	strategyBotRepository     *strategybot.MockStrategyBotRepository
	strategyScriptRepository  *strategyscript.MockStrategyScriptRepository
}

func newTradingStrategyRouterUnderTest(t *testing.T) tradingStrategyRouterUnderTest {
	gin.SetMode(gin.TestMode)
	mockController := gomock.NewController(t)

	tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(mockController)
	strategyBotRepository := strategybot.NewMockStrategyBotRepository(mockController)
	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(mockController)
	strategyBotRunRecordRepository := strategybot.NewMockStrategyBotRunRecordRepository(mockController)

	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(mockController)
	publishedStrategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).AnyTimes()

	now := func() time.Time { return time.Date(2026, 9, 17, 13, 0, 0, 0, time.UTC) }

	tradingStrategyHandler := tradingstrategy.NewTradingStrategyHandler(
		tradingstrategy.NewTradingStrategyApplication(
			tradingstrategy.NewTradingStrategyService(tradingStrategyRepository),
			strategyscript.NewStrategyScriptAccessUseCase(
				strategyScriptRepository, publishedStrategyScriptRepository),
			strategybot.NewStrategyBotService(
				strategyBotRepository, strategyBotRunRecordRepository,
				tradingsymbol.NewMockContractTradingSymbolRepository(mockController),
				contractmarketdata.NewMockContractMaintenanceMarginTierRepository(mockController),
				contractmarketdata.NewMockContractFundingRateSettlementRepository(mockController), nil, autoordertest.NotInvolved(t), nil,
				now),
		))

	engine := gin.New()
	requiresSignIn := testsupport.DoorOpenFor(t, testsupport.SignedInViewerID)
	engine.POST("/trading-strategies", requiresSignIn, tradingStrategyHandler.CreateTradingStrategy)
	engine.GET("/trading-strategies", requiresSignIn, tradingStrategyHandler.ListTradingStrategies)
	engine.GET("/trading-strategies/:id", requiresSignIn, tradingStrategyHandler.GetTradingStrategy)
	engine.PUT("/trading-strategies/:id", requiresSignIn, tradingStrategyHandler.UpdateTradingStrategy)
	engine.DELETE("/trading-strategies/:id", requiresSignIn, tradingStrategyHandler.DeleteTradingStrategy)

	return tradingStrategyRouterUnderTest{
		engine:                    engine,
		tradingStrategyRepository: tradingStrategyRepository,
		strategyBotRepository:     strategyBotRepository,
		strategyScriptRepository:  strategyScriptRepository,
	}
}

func (fixture tradingStrategyRouterUnderTest) send(
	method string, target string, body string,
) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()
	fixture.engine.ServeHTTP(recorder, request)

	return recorder
}

// anUnknownIntervalTradingStrategyBody names an interval outside the six, the one otherwise valid shape that cannot be saved.
const anUnknownIntervalTradingStrategyBody = `{
	"name": "黃金交叉",
	"signalSources": [
		{"label": "A", "strategyScriptId": 9, "aggregationInterval": "1h"},
		{"label": "B", "strategyScriptId": 9, "aggregationInterval": "3h"}
	],
	"buyCondition": {"sourceLabel": "A", "signal": "buy"},
	"sellCondition": {"sourceLabel": "A", "signal": "sell"}
}`

// aTradingStrategyBody has a nested buy condition to prove nesting survives binding.
const aTradingStrategyBody = `{
	"name": "黃金交叉",
	"signalSources": [
		{"label": "A", "strategyScriptId": 9, "aggregationInterval": "1h",
		 "parameterValues": [{"name": "回看根數", "value": 20}]},
		{"label": "B", "strategyScriptId": 9, "aggregationInterval": "1h"}
	],
	"buyCondition": {
		"operator": "and",
		"conditions": [
			{"sourceLabel": "A", "signal": "buy"},
			{"sourceLabel": "B", "signal": "buy"}
		]
	},
	"sellCondition": {"sourceLabel": "A", "signal": "sell"}
}`

func (fixture tradingStrategyRouterUnderTest) expectResolvableStrategyScript() {
	fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).
		Return(strategyscript.StrategyScript{
			ID: 9, OwnerID: testsupport.SignedInViewerID, Name: "均線", Script: "//", ResultType: "signal",
			Parameters: []strategyscript.StrategyScriptParameter{
				{StrategyScriptID: 9, Name: "回看根數", Kind: "lookbackCount", DefaultValue: 20},
			},
		}, nil).AnyTimes()
}

func aStoredTradingStrategyRow() tradingstrategy.TradingStrategy {
	return tradingstrategy.TradingStrategy{
		ID: 11, OwnerID: testsupport.SignedInViewerID, Name: "黃金交叉",
		SignalSources: []tradingstrategy.TradingStrategySignalSource{
			{ID: 20, TradingStrategyID: 11, Label: "A", StrategyScriptID: 9, AggregationInterval: "1h"},
		},
		ConditionNodes: []tradingstrategy.TradingStrategyConditionNode{
			{ID: 10, TradingStrategyID: 11, Side: "buy", SourceLabel: "A", ExpectedSignal: "buy"},
			{ID: 11, TradingStrategyID: 11, Side: "sell", SourceLabel: "A", ExpectedSignal: "sell"},
		},
	}
}

func TestTradingStrategyRouterCreatesOneAndAnswersWithIt(t *testing.T) {
	fixture := newTradingStrategyRouterUnderTest(t)
	fixture.expectResolvableStrategyScript()

	fixture.tradingStrategyRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, tradingStrategy tradingstrategy.TradingStrategy,
		) (tradingstrategy.TradingStrategy, error) {
			// The nesting a person built on screen arrived intact.
			require.Len(t, tradingStrategy.ConditionNodes, 2)
			assert.Equal(t,
				string(tradingstrategy.ConditionOperatorAnd), tradingStrategy.ConditionNodes[0].Operator)
			require.Len(t, tradingStrategy.ConditionNodes[0].Children, 2)
			// The owner comes from the proof of identity, never from the body.
			assert.Equal(t, testsupport.SignedInViewerID, tradingStrategy.OwnerID)

			return aStoredTradingStrategyRow(), nil
		})

	response := fixture.send(http.MethodPost, "/trading-strategies", aTradingStrategyBody)

	require.Equal(t, http.StatusCreated, response.Code)
	answer := map[string]any{}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
	assert.Equal(t, "黃金交叉", answer["name"])
	assert.NotContains(t, answer, "ownerId")
}

func TestTradingStrategyRouterListsAndReadsThem(t *testing.T) {
	fixture := newTradingStrategyRouterUnderTest(t)

	fixture.tradingStrategyRepository.EXPECT().FindAllByOwner(gomock.Any(), testsupport.SignedInViewerID).
		Return([]tradingstrategy.TradingStrategy{aStoredTradingStrategyRow()}, nil)
	fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), uint(11)).
		Return(aStoredTradingStrategyRow(), nil)

	listResponse := fixture.send(http.MethodGet, "/trading-strategies", "")
	require.Equal(t, http.StatusOK, listResponse.Code)
	listed := []map[string]any{}
	require.NoError(t, json.Unmarshal(listResponse.Body.Bytes(), &listed))
	require.Len(t, listed, 1)

	readResponse := fixture.send(http.MethodGet, "/trading-strategies/11", "")
	require.Equal(t, http.StatusOK, readResponse.Code)
	answer := map[string]any{}
	require.NoError(t, json.Unmarshal(readResponse.Body.Bytes(), &answer))
	assert.Equal(t, "黃金交叉", answer["name"])
	// The two trees come back nested, in the shape a person wrote them.
	assert.NotNil(t, answer["buyCondition"])
	assert.NotNil(t, answer["sellCondition"])
}

func TestTradingStrategyRouterRewritesAndDeletes(t *testing.T) {
	fixture := newTradingStrategyRouterUnderTest(t)
	fixture.expectResolvableStrategyScript()

	fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), uint(11)).
		Return(aStoredTradingStrategyRow(), nil).AnyTimes()
	fixture.strategyBotRepository.EXPECT().
		FindAllByTradingStrategy(gomock.Any(), uint(11)).
		Return([]strategybot.StrategyBot{}, nil).AnyTimes()
	fixture.tradingStrategyRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		Return(aStoredTradingStrategyRow(), nil)
	fixture.tradingStrategyRepository.EXPECT().Delete(gomock.Any(), uint(11)).Return(nil)

	rewriteResponse := fixture.send(
		http.MethodPut, "/trading-strategies/11", aTradingStrategyBody)
	require.Equal(t, http.StatusOK, rewriteResponse.Code)

	deleteResponse := fixture.send(http.MethodDelete, "/trading-strategies/11", "")
	assert.Equal(t, http.StatusNoContent, deleteResponse.Code)
}

func TestTradingStrategyRouterMapsEachRefusalOntoItsOwnStatus(t *testing.T) {
	testCases := []struct {
		name           string
		arrange        func(fixture tradingStrategyRouterUnderTest)
		method         string
		target         string
		body           string
		expectedStatus int
	}{
		{
			name:           "a body that breaks a rule is the caller's mistake",
			arrange:        func(fixture tradingStrategyRouterUnderTest) {},
			method:         http.MethodPost,
			target:         "/trading-strategies",
			body:           `{"name": "  "}`,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name: "somebody else's is not there",
			arrange: func(fixture tradingStrategyRouterUnderTest) {
				strangers := aStoredTradingStrategyRow()
				strangers.OwnerID = 4242
				fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), uint(11)).
					Return(strangers, nil)
			},
			method:         http.MethodGet,
			target:         "/trading-strategies/11",
			expectedStatus: http.StatusNotFound,
		},
		{
			name: "a name this person already uses is a conflict",
			arrange: func(fixture tradingStrategyRouterUnderTest) {
				fixture.expectResolvableStrategyScript()
				fixture.tradingStrategyRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
					Return(tradingstrategy.TradingStrategy{}, tradingstrategy.ErrTradingStrategyNameConflict)
			},
			method:         http.MethodPost,
			target:         "/trading-strategies",
			body:           aTradingStrategyBody,
			expectedStatus: http.StatusConflict,
		},
		{
			name: "a rewrite while a following bot runs is a conflict",
			arrange: func(fixture tradingStrategyRouterUnderTest) {
				fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), uint(11)).
					Return(aStoredTradingStrategyRow(), nil)
				fixture.strategyBotRepository.EXPECT().
					FindAllByTradingStrategy(gomock.Any(), uint(11)).
					Return([]strategybot.StrategyBot{{
						ID: 3, OwnerID: testsupport.SignedInViewerID, Name: "幣安盯盤",
						TradingStrategyID: 11, RunState: string(strategybot.StrategyBotRunning),
					}}, nil)
			},
			method:         http.MethodPut,
			target:         "/trading-strategies/11",
			body:           aTradingStrategyBody,
			expectedStatus: http.StatusConflict,
		},
		{
			name: "a delete while any bot follows it is a conflict",
			arrange: func(fixture tradingStrategyRouterUnderTest) {
				fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), uint(11)).
					Return(aStoredTradingStrategyRow(), nil)
				fixture.strategyBotRepository.EXPECT().
					FindAllByTradingStrategy(gomock.Any(), uint(11)).
					Return([]strategybot.StrategyBot{{
						ID: 3, OwnerID: testsupport.SignedInViewerID, Name: "已停止的",
						TradingStrategyID: 11, RunState: string(strategybot.StrategyBotStopped),
					}}, nil)
			},
			method:         http.MethodDelete,
			target:         "/trading-strategies/11",
			expectedStatus: http.StatusConflict,
		},
		{
			name: "someone else's published script must be adopted first",
			arrange: func(fixture tradingStrategyRouterUnderTest) {
				strangersPublishedScript := strategyscript.StrategyScript{
					ID: 9, OwnerID: 4242, Name: "別人的", Script: "//", ResultType: "signal",
					Publication: &strategyscript.PublishedStrategyScript{StrategyScriptID: 9},
				}
				fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).
					Return(strangersPublishedScript, nil)
			},
			method:         http.MethodPost,
			target:         "/trading-strategies",
			body:           aTradingStrategyBody,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name: "a script the caller cannot see is not there",
			arrange: func(fixture tradingStrategyRouterUnderTest) {
				strangersScript := strategyscript.StrategyScript{
					ID: 9, OwnerID: 4242, Name: "別人的", Script: "//", ResultType: "signal",
				}
				fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).
					Return(strangersScript, nil)
			},
			method:         http.MethodPost,
			target:         "/trading-strategies",
			body:           aTradingStrategyBody,
			expectedStatus: http.StatusNotFound,
		},
		{
			name: "a source reading an interval outside the six is the caller's mistake",
			arrange: func(fixture tradingStrategyRouterUnderTest) {
				fixture.expectResolvableStrategyScript()
			},
			method:         http.MethodPost,
			target:         "/trading-strategies",
			body:           anUnknownIntervalTradingStrategyBody,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name: "storage that could not answer is not the caller's fault",
			arrange: func(fixture tradingStrategyRouterUnderTest) {
				fixture.tradingStrategyRepository.EXPECT().
					FindAllByOwner(gomock.Any(), testsupport.SignedInViewerID).
					Return(nil, errors.New("the database went away"))
			},
			method:         http.MethodGet,
			target:         "/trading-strategies",
			expectedStatus: http.StatusBadGateway,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newTradingStrategyRouterUnderTest(t)
			testCase.arrange(fixture)

			response := fixture.send(testCase.method, testCase.target, testCase.body)

			assert.Equal(t, testCase.expectedStatus, response.Code)
		})
	}
}

func TestTradingStrategyRouterRefusesAnUnreadableIdentifier(t *testing.T) {
	fixture := newTradingStrategyRouterUnderTest(t)

	for _, target := range []string{"/trading-strategies/abc", "/trading-strategies/0"} {
		for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
			response := fixture.send(method, target, aTradingStrategyBody)

			assert.Equal(t, http.StatusBadRequest, response.Code, "%s %s", method, target)
		}
	}
}

func TestTradingStrategyRouterRefusesAnUnreadableBody(t *testing.T) {
	fixture := newTradingStrategyRouterUnderTest(t)

	response := fixture.send(http.MethodPost, "/trading-strategies", `{"name":`)

	assert.Equal(t, http.StatusBadRequest, response.Code)
}

// A trading strategy answers without a mode, whatever its kind.
func TestTradingStrategyRouterAnswersWithoutAMode(t *testing.T) {
	fixture := newTradingStrategyRouterUnderTest(t)
	fixture.expectResolvableStrategyScript()

	fixture.tradingStrategyRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		Return(aStoredTradingStrategyRow(), nil)

	response := fixture.send(http.MethodPost, "/trading-strategies", aTradingStrategyBody)

	require.Equal(t, http.StatusCreated, response.Code)
	answer := map[string]any{}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
	assert.NotContains(t, answer, "tradingMode")
}

// Any mode, spot included, is refused: the direction is the bot's or the replay's to say.
func TestTradingStrategyRouterRefusesATradingMode(t *testing.T) {
	for _, declaredMode := range []string{"spot", "longShort"} {
		t.Run(declaredMode, func(t *testing.T) {
			fixture := newTradingStrategyRouterUnderTest(t)
			fixture.expectResolvableStrategyScript()

			body := strings.Replace(aTradingStrategyBody, `"name": "黃金交叉",`,
				`"name": "黃金交叉", "tradingMode": "`+declaredMode+`",`, 1)

			response := fixture.send(http.MethodPost, "/trading-strategies", body)

			// Nothing was stored: gomock has no expectation for Save.
			require.Equal(t, http.StatusBadRequest, response.Code)
			assert.Contains(t, response.Body.String(), "交易方向改由機器人在自己身上選")
		})
	}
}

// The refusal comes from a rule that several features share. What a caller of the API receives keeps the status and the
// whole body of the feature that was asked.
func TestTradingStrategyRouterRefusesAnotherKindOfMarketWordForWord(t *testing.T) {
	fixture := newTradingStrategyRouterUnderTest(t)
	fixture.expectResolvableStrategyScript()
	fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), uint(11)).
		Return(aStoredTradingStrategyRow(), nil).AnyTimes()
	fixture.strategyBotRepository.EXPECT().FindAllByTradingStrategy(gomock.Any(), uint(11)).
		Return([]strategybot.StrategyBot{}, nil).AnyTimes()

	response := fixture.send(http.MethodPut, "/trading-strategies/11",
		strings.Replace(aTradingStrategyBody, "{", `{"marketDataKind": "contractKCandle",`, 1))

	assert.Equal(t, http.StatusBadRequest, response.Code)
	assert.JSONEq(t,
		`{"message": "trading strategy validation failed: 行情種類建立後不得更換——這份交易策略吃的是 K 線；要吃合約行情請另建一份"}`,
		response.Body.String())
}

func TestTradingStrategyRouterRefusesARewriteItCannotRead(t *testing.T) {
	fixture := newTradingStrategyRouterUnderTest(t)

	response := fixture.send(http.MethodPut, "/trading-strategies/11", "{")

	assert.Equal(t, http.StatusBadRequest, response.Code)
	assert.JSONEq(t, `{"message":"unexpected EOF"}`, response.Body.String())
}
