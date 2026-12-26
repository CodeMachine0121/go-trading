package controller_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// Later cuts move the wrapping of these refusals from the domain to its callers. What a caller of the API receives must
// not move with it, so each case holds the status and the whole body and is to survive those cuts unchanged.
func TestRefusalAnswersStayWordForWord(t *testing.T) {
	testCases := []struct {
		name           string
		answer         func(t *testing.T) *httptest.ResponseRecorder
		expectedStatus int
		expectedBody   string
	}{
		{
			name: "rewriting a spot script as a contract one",
			answer: func(t *testing.T) *httptest.ResponseRecorder {
				fixture := newStrategyScriptRouterUnderTest(t)
				fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(7)).
					Return(aStoredStrategyScriptRow(7, "二十根均線"), nil).AnyTimes()

				return fixture.send(http.MethodPut, "/strategy-scripts/7",
					strings.Replace(aStrategyScriptBody, "{", `{"marketDataKind": "contractKCandle",`, 1))
			},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   `{"message": "strategy script validation failed: 行情種類建立後不得更換——這支策略腳本吃的是 K 線；要吃合約行情請另建一支"}`,
		},
		{
			name: "rewriting a spot trading strategy as a contract one",
			answer: func(t *testing.T) *httptest.ResponseRecorder {
				fixture := newTradingStrategyRouterUnderTest(t)
				fixture.expectResolvableStrategyScript()
				fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), uint(11)).
					Return(aStoredTradingStrategyRow(), nil).AnyTimes()
				fixture.strategyBotRepository.EXPECT().FindAllByTradingStrategy(gomock.Any(), uint(11)).
					Return([]entities.StrategyBot{}, nil).AnyTimes()

				return fixture.send(http.MethodPut, "/trading-strategies/11",
					strings.Replace(aTradingStrategyBody, "{", `{"marketDataKind": "contractKCandle",`, 1))
			},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   `{"message": "trading strategy validation failed: 行情種類建立後不得更換——這份交易策略吃的是 K 線；要吃合約行情請另建一份"}`,
		},
		{
			name: "rewriting a spot bot as a contract one",
			answer: func(t *testing.T) *httptest.ResponseRecorder {
				fixture := newStrategyBotRouterUnderTest(t)
				fixture.expectResolvableTradingStrategy()
				fixture.strategyBotRepository.EXPECT().FindOne(gomock.Any(), uint(3)).
					Return(aStoredStrategyBotRow(vo.StrategyBotStopped), nil).AnyTimes()

				return fixture.send(http.MethodPut, "/strategy-bots/3", aContractStrategyBotBody)
			},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   `{"message": "strategy bot validation failed: 行情種類建立後不得更換——這台機器人吃的是 K 線；要吃合約行情請另建一台"}`,
		},
		{
			name: "a contract bot below one times",
			answer: func(t *testing.T) *httptest.ResponseRecorder {
				fixture := newStrategyBotRouterUnderTest(t)
				fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), uint(9)).
					Return(entities.TradingStrategy{
						ID: 9, OwnerID: testsupport.SignedInViewerID, MarketDataKind: string(market.MarketDataKindContractKCandle),
					}, nil).AnyTimes()

				return fixture.send(http.MethodPost, "/strategy-bots",
					strings.Replace(aContractStrategyBotBody, `"leverage": "5"`, `"leverage": "0.5"`, 1))
			},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   `{"message": "strategy bot validation failed: 槓桿倍數不得小於 1 倍"}`,
		},
		{
			name: "replaying a contract without a trading specification",
			answer: func(t *testing.T) *httptest.ResponseRecorder {
				fixture := newContractBacktestRouterUnderTest(t)
				fixture.contractTradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
					Return(tradingsymbol.ContractTradingSymbol{}, false, nil).AnyTimes()

				return fixture.post("/contract-backtests", fmt.Sprintf(contractBacktestBody, contractRouterScriptID, ""))
			},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   `{"message": "backtest validation failed: 這個合約標的還沒有交易規格，說不出它的倉位什麼時候撐不住——請先把它加入合約追蹤名單，等規格刷新之後再重演"}`,
		},
		{
			name: "switching on auto order with a key that cannot trade spot",
			answer: func(t *testing.T) *httptest.ResponseRecorder {
				fixture := newStrategyBotRouterUnderTest(t)
				fixture.strategyBotRepository.EXPECT().FindOne(gomock.Any(), uint(3)).
					Return(aStoredStrategyBotRow(vo.StrategyBotStopped), nil)
				fixture.binanceTradingKeyRepository.EXPECT().FindOneByUser(gomock.Any(), testsupport.SignedInViewerID).
					Return(binancetradingkey.BinanceTradingKey{
						ContractTradingEnabled: true, UpdatedAt: time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC),
					}, nil)

				return fixture.send(http.MethodPost, "/strategy-bots/3/auto-order", "")
			},
			expectedStatus: http.StatusConflict,
			expectedBody: `{
				"message": "strategy bot auto order market not covered: 這組幣安交易金鑰沒有現貨交易權限",
				"reason": "tradableMarketNotCovered"
			}`,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			response := testCase.answer(t)

			assert.Equal(t, testCase.expectedStatus, response.Code)
			assert.JSONEq(t, testCase.expectedBody, response.Body.String())
		})
	}
}
