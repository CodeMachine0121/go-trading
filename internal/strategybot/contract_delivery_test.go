package strategybot

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const aContractStrategyBotBody = `{
	"name": "合約突破",
	"symbols": ["BTCUSDT"],
	"marketDataKind": "contractKCandle",
	"tradingStrategyId": 9,
	"triggerIntervalMinutes": 5,
	"positionPlan": {
		"capital": "1000",
		"stopLossPercentage": "2",
		"leverage": "5"
	}
}`

func aStoredContractStrategyBotRow() StrategyBot {
	bot := aStoredStrategyBotRow(StrategyBotStopped)
	bot.Name = "合約突破"
	bot.MarketDataKind = string(market.MarketDataKindContractKCandle)
	bot.PositionPlanCapital = decimal.NewFromInt(1000)
	bot.PositionPlanStopLossPercentage = decimal.NewFromInt(2)
	bot.PositionPlanLeverage = decimal.NewFromInt(5)

	return bot
}

func TestStrategyBotRouterCreatesAContractBotAndAnswersWithItsKind(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, uint(9)).
		Return(tradingstrategy.TradingStrategy{
			ID: 9, OwnerID: testsupport.SignedInViewerID, Name: "合約黃金交叉",
			MarketDataKind: string(market.MarketDataKindContractKCandle),
		}, nil).Once()
	fixture.contractTradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil)
	fixture.contractMaintenanceMarginTierRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
		Return(nil, nil)
	fixture.strategyBotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, bot StrategyBot) (StrategyBot, error) {
			assert.Equal(t, string(market.MarketDataKindContractKCandle), bot.MarketDataKind)
			assert.Equal(t, "5", bot.PositionPlanLeverage.String())

			return aStoredContractStrategyBotRow(), nil
		})

	response := fixture.send(http.MethodPost, "/strategy-bots", aContractStrategyBotBody)

	require.Equal(t, http.StatusCreated, response.Code)
	answer := struct {
		MarketDataKind string `json:"marketDataKind"`
		PositionPlan   map[string]string
	}{}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
	assert.Equal(t, "contractKCandle", answer.MarketDataKind)
	// The plan is echoed back as sent, leverage included.
	assert.Equal(t, map[string]string{
		"capital": "1000", "sizingMode": "", "sizingValue": "0",
		"stopLossPercentage": "2", "takeProfitPercentage": "0", "leverage": "5",
	}, answer.PositionPlan)
}

func TestStrategyBotRouterRefusesAContractBotWatchingAnUnfollowedContract(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)
	fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, uint(9)).
		Return(tradingstrategy.TradingStrategy{
			ID: 9, OwnerID: testsupport.SignedInViewerID, MarketDataKind: string(market.MarketDataKindContractKCandle),
		}, nil).Once()
	fixture.contractTradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.ContractTradingSymbol{}, false, nil)
	fixture.contractMaintenanceMarginTierRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
		Return(nil, nil)

	response := fixture.send(http.MethodPost, "/strategy-bots", aContractStrategyBotBody)

	assert.Equal(t, http.StatusBadRequest, response.Code)
	assert.Contains(t, response.Body.String(), "請先把它加進合約追蹤名單")
}

func TestStrategyBotRouterListsOneKindOfBotWhenAsked(t *testing.T) {
	testCases := []struct {
		name          string
		target        string
		expectedCode  int
		expectedNames []string
	}{
		{name: "contract bots only", target: "/strategy-bots?marketDataKind=contractKCandle",
			expectedCode: http.StatusOK, expectedNames: []string{"合約突破"}},
		{name: "every bot", target: "/strategy-bots",
			expectedCode: http.StatusOK, expectedNames: []string{"早盤突破", "合約突破"}},
		{name: "a kind nobody recognises", target: "/strategy-bots?marketDataKind=futures",
			expectedCode: http.StatusBadRequest},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newStrategyBotRouterUnderTest(t)
			fixture.strategyBotRepository.EXPECT().FindAllByOwner(gomock.Any(), testsupport.SignedInViewerID).
				Return([]StrategyBot{
					aStoredStrategyBotRow(StrategyBotStopped), aStoredContractStrategyBotRow(),
				}, nil).AnyTimes()

			response := fixture.send(http.MethodGet, testCase.target, "")

			require.Equal(t, testCase.expectedCode, response.Code)
			if testCase.expectedCode != http.StatusOK {
				return
			}

			answer := []struct {
				Name string `json:"name"`
			}{}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
			listedNames := make([]string, 0, len(answer))
			for _, bot := range answer {
				listedNames = append(listedNames, bot.Name)
			}
			assert.Equal(t, testCase.expectedNames, listedNames)
		})
	}
}

func TestStrategyBotRouterAnswersASpotBotsPlanWithoutLeverage(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)
	storedRow := aStoredStrategyBotRow(StrategyBotStopped)
	storedRow.PositionPlanCapital = decimal.NewFromInt(50000)
	fixture.strategyBotRepository.EXPECT().FindOne(gomock.Any(), uint(3)).Return(storedRow, nil)

	response := fixture.send(http.MethodGet, "/strategy-bots/3", "")

	require.Equal(t, http.StatusOK, response.Code)
	assert.Contains(t, response.Body.String(), `"capital":"50000"`)
	assert.Contains(t, response.Body.String(), `"marketDataKind":"kCandle"`)
	assert.NotContains(t, response.Body.String(), "everage")
}

// expectTheContractBotCanBeSaved answers the contract trading strategy and the followed BTCUSDT a contract bot save reads.
func (fixture strategyBotRouterUnderTest) expectTheContractBotCanBeSaved() {
	fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, uint(9)).
		Return(tradingstrategy.TradingStrategy{
			ID: 9, OwnerID: testsupport.SignedInViewerID, Name: "合約黃金交叉",
			MarketDataKind: string(market.MarketDataKindContractKCandle),
		}, nil).Maybe()
	fixture.contractTradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil).AnyTimes()
	fixture.contractMaintenanceMarginTierRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
		Return(nil, nil).AnyTimes()
}

func TestStrategyBotRouterCarriesTheDirectionAndNotificationsBothWays(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)
	fixture.expectTheContractBotCanBeSaved()
	fixture.strategyBotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, bot StrategyBot) (StrategyBot, error) {
			return bot, nil
		})
	body := strings.Replace(aContractStrategyBotBody, `"triggerIntervalMinutes": 5,`,
		`"triggerIntervalMinutes": 5, "tradingDirections": ["short"], "notifications": {"buy": false, "hold": true},`, 1)

	response := fixture.send(http.MethodPost, "/strategy-bots", body)

	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	answer := struct {
		TradingDirections []string        `json:"tradingDirections"`
		Notifications     map[string]bool `json:"notifications"`
	}{}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
	assert.Equal(t, []string{"short"}, answer.TradingDirections)
	assert.Equal(t, map[string]bool{"buy": false, "sell": true, "hold": true}, answer.Notifications)
}

func TestStrategyBotRouterAnswersASpotBotWithoutADirection(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)
	fixture.strategyBotRepository.EXPECT().FindOne(gomock.Any(), uint(3)).
		Return(aStoredStrategyBotRow(StrategyBotStopped), nil)

	response := fixture.send(http.MethodGet, "/strategy-bots/3", "")

	require.Equal(t, http.StatusOK, response.Code)
	answer := map[string]any{}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
	assert.NotContains(t, answer, "tradingDirections")
	assert.Equal(t, map[string]any{"buy": true, "sell": true, "hold": false}, answer["notifications"])
}

func TestStrategyBotRouterNamesWhyABotCannotTurnAround(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)
	fixture.expectTheContractBotCanBeSaved()
	stored := aStoredContractStrategyBotRow()
	stored.ContractTradingMode = string(position.ContractTradingModeLongOnly)
	stored.AutoOrderEnabled = true
	fixture.strategyBotRepository.EXPECT().FindOne(gomock.Any(), uint(3)).Return(stored, nil).AnyTimes()
	fixture.strategyBotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)
	body := strings.Replace(aContractStrategyBotBody, `"triggerIntervalMinutes": 5,`,
		`"triggerIntervalMinutes": 5, "tradingDirections": ["short"],`, 1)

	response := fixture.send(http.MethodPut, "/strategy-bots/3", body)

	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	answer := map[string]any{}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
	assert.Equal(t, "tradingDirectionAutoOrderOn", answer["reason"])
}

func TestStrategyBotRouterRefusesAnEmptyDirectionAsABadRequest(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)
	fixture.expectTheContractBotCanBeSaved()
	fixture.strategyBotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)
	body := strings.Replace(aContractStrategyBotBody, `"triggerIntervalMinutes": 5,`,
		`"triggerIntervalMinutes": 5, "tradingDirections": [],`, 1)

	response := fixture.send(http.MethodPost, "/strategy-bots", body)

	require.Equal(t, http.StatusBadRequest, response.Code)
	assert.Contains(t, response.Body.String(), "至少要選一個交易方向")
}
