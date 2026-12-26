package controller_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
)

// A refusal from a rule several features share keeps the status and the whole body of the feature that asked.
func TestSharedRuleRefusalsAnswerWithTheAskingFeaturesStatus(t *testing.T) {
	postBot := func(kind market.MarketDataKindVo, body string, replaced string, replacement string) func(*testing.T) (int, string) {
		return func(t *testing.T) (int, string) {
			t.Helper()
			require.Contains(t, body, replaced)
			fixture := newStrategyBotRouterUnderTest(t)
			fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), uint(9)).
				Return(entities.TradingStrategy{
					ID: 9, OwnerID: testsupport.SignedInViewerID, MarketDataKind: string(kind),
				}, nil).AnyTimes()
			response := fixture.send(http.MethodPost, "/strategy-bots", strings.Replace(body, replaced, replacement, 1))

			return response.Code, response.Body.String()
		}
	}
	postSpotBot := func(replaced string, replacement string) func(*testing.T) (int, string) {
		return postBot(market.MarketDataKindKCandle, aPositionPlannedStrategyBotBody, replaced, replacement)
	}

	testCases := []struct {
		name         string
		post         func(*testing.T) (int, string)
		expectedBody string
	}{
		{
			name: "a backtest sized by an unknown mode",
			post: func(t *testing.T) (int, string) {
				response := newBacktestRouterUnderTest(t).post(
					backtestBodyWith(`"positionSizingMode":"allIn"`, `"positionSizingMode":"martingale"`))

				return response.Code, response.Body.String()
			},
			expectedBody: `{"message":"backtest validation failed: 每次開倉押多少只能是 allIn、percentage、fixedAmount 其中之一"}`,
		},
		{
			name:         "a spot bot asking to borrow",
			post:         postSpotBot(`"capital": "50000",`, `"capital": "50000", "leverage": "3",`),
			expectedBody: `{"message":"strategy bot validation failed: 這個系統只重演現貨，開不了槓桿——現貨是拿現金換東西，沒有人借錢給你"}`,
		},
		{
			name:         "a bot sized by an unknown mode",
			post:         postSpotBot(`"sizingMode": "percentage"`, `"sizingMode": "martingale"`),
			expectedBody: `{"message":"strategy bot validation failed: 每次開倉押多少只能是 allIn、percentage、fixedAmount 其中之一"}`,
		},
		{
			name: "a contract bot below one times",
			post: postBot(market.MarketDataKindContractKCandle, aContractStrategyBotBody,
				`"leverage": "5"`, `"leverage": "0.5"`),
			expectedBody: `{"message":"strategy bot validation failed: 槓桿倍數不得小於 1 倍"}`,
		},
		{
			name: "a script parameter of an unknown kind",
			post: func(t *testing.T) (int, string) {
				response := newStrategyScriptRouterUnderTest(t).send(http.MethodPost, "/strategy-scripts",
					`{"name": "均線", "script": "package main", "resultType": "float",`+
						` "parameters": [{"name": "period", "kind": "text", "defaultValue": 1}]}`)

				return response.Code, response.Body.String()
			},
			expectedBody: `{"message":"strategy script validation failed: strategy script parameter validation failed: 參數種類 \"text\" 不在可宣告的種類之內：lookbackCount、number、boolean、orderFlowPriceStep"}`,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			status, body := testCase.post(t)

			assert.Equal(t, http.StatusBadRequest, status)
			assert.Equal(t, testCase.expectedBody, body)
		})
	}
}
