package strategybot

import (
	"context"
	"encoding/json"
	"errors"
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
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/autoordertest"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/contractorderflowtest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type strategyBotRouterUnderTest struct {
	engine                      *gin.Engine
	strategyBotRepository       *MockStrategyBotRepository
	strategyScriptRepository    *strategyscript.MockStrategyScriptRepository
	tradingStrategyRepository   *tradingstrategy.MockTradingStrategyRepository
	telegramDeliveryRepository  *telegramdelivery.MockTelegramDeliveryRepository
	binanceTradingKeyRepository *binancetradingkey.MockBinanceTradingKeyRepository
	// contractTradingSymbolRepository and contractMaintenanceMarginTierRepository validate contract bots on save.
	contractTradingSymbolRepository         *tradingsymbol.MockContractTradingSymbolRepository
	contractMaintenanceMarginTierRepository *contractmarketdata.MockContractMaintenanceMarginTierRepository
	// outstandingEntry is whether the bot still has an entry order resting at the venue.
	outstandingEntry *bool
	// unsettledAutoOrderSymbols are the watched symbols with an auto order not yet done.
	unsettledAutoOrderSymbols map[string]bool
	// listedRunSymbols are the symbols each history read was narrowed to.
	listedRunSymbols *[]string
}

func newStrategyBotRouterUnderTest(t *testing.T) strategyBotRouterUnderTest {
	gin.SetMode(gin.TestMode)
	mockController := gomock.NewController(t)

	strategyBotRepository := NewMockStrategyBotRepository(t)
	strategyBotRunRecordRepository := NewMockStrategyBotRunRecordRepository(t)
	strategyBotRunRecordRepository.EXPECT().Append(mock.Anything, mock.Anything).Return(1, nil).Maybe()
	listedRunSymbols := []string{}
	strategyBotRunRecordRepository.EXPECT().
		FindLatestByBot(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ uint, symbol string) ([]StrategyBotRunRecord, error) {
			listedRunSymbols = append(listedRunSymbols, symbol)

			return []StrategyBotRunRecord{{RunNumber: 7, Symbol: "ETHUSDT", Result: "buy"}}, nil
		}).Maybe()
	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(t)
	telegramDeliveryRepository := telegramdelivery.NewMockTelegramDeliveryRepository(t)

	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(t)
	publishedStrategyScriptRepository.EXPECT().FindOne(mock.Anything, mock.Anything).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).Maybe()

	now := func() time.Time { return time.Date(2026, 9, 16, 13, 0, 0, 0, time.UTC) }

	secretSealProxy := binancetradingkey.NewMockSecretSealProxy(t)
	secretSealProxy.EXPECT().Unseal(mock.Anything).Return("the-token", nil).Maybe()
	messageDeliveryProxy := telegramdelivery.NewMockMessageDeliveryProxy(t)
	// 啟停會寫一則待送通知；這些測試只關心路由與狀態碼，故一律放行。
	pendingMessageRepository := pendingmessage.NewMockPendingMessageRepository(t)
	pendingMessageRepository.EXPECT().Enqueue(mock.Anything, mock.Anything).Return(nil).Maybe()

	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(mockController)
	tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).AnyTimes()
	kCandleRepository := kcandle.NewMockKCandleRepository(mockController)
	marketCatalog := market.NewMarketCatalogDomain(
		map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}})

	// 兩邊共用同一組 service，因為一台機器人只有一份狀態。
	contractTradingSymbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
	contractMaintenanceMarginTierRepository := contractmarketdata.NewMockContractMaintenanceMarginTierRepository(mockController)
	contractFundingRateSettlementRepository := contractmarketdata.NewMockContractFundingRateSettlementRepository(mockController)
	outstandingEntry := false
	contractAutoOrderRepository := autoordertest.NotInvolved(t)
	contractAutoOrderRepository.EXPECT().ExistsOutstandingEntry(mock.Anything, mock.Anything).
		RunAndReturn(func(context.Context, uint) (bool, error) { return outstandingEntry, nil }).Maybe()
	unsettledAutoOrderSymbols := map[string]bool{}
	contractAutoOrderRepository.EXPECT().ExistsUnsettled(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ uint, symbol string) (bool, error) {
			return unsettledAutoOrderSymbols[symbol], nil
		}).Maybe()
	transactionRepository := NewMockTransactionRepository(t)
	transactionRepository.EXPECT().Atomically(mock.Anything, mock.Anything).
		RunAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
			return work(executionContext)
		}).Maybe()
	// The locked read answers whatever the plain read is set up to answer in each test.
	strategyBotRepository.EXPECT().FindOneLocked(mock.Anything, mock.Anything).
		RunAndReturn(func(executionContext context.Context, id uint) (StrategyBot, error) {
			return strategyBotRepository.FindOne(executionContext, id)
		}).Maybe()
	strategyBotAccessUseCase := NewStrategyBotAccessUseCase(strategyBotRepository, transactionRepository)
	strategyScriptAccessUseCase := strategyscript.NewStrategyScriptAccessUseCase(strategyScriptRepository, publishedStrategyScriptRepository)
	tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(t)
	tradingStrategyUseCase := tradingstrategy.NewTradingStrategyUseCase(tradingStrategyRepository, nil, nil)
	telegramDeliveryUseCase := telegramdelivery.NewTelegramDeliveryUseCase(
		telegramDeliveryRepository, secretSealProxy, messageDeliveryProxy)

	binanceTradingKeyRepository := binancetradingkey.NewMockBinanceTradingKeyRepository(t)
	binanceTradingKeyUseCase := binancetradingkey.NewBinanceTradingKeyUseCase(
		binanceTradingKeyRepository, secretSealProxy,
		binancetradingkey.NewMockTradingKeyVerificationProxy(t))

	strategyBotHandler := NewStrategyBotHandler(
		NewStrategyBotUseCase(
			strategyBotAccessUseCase,
			strategyBotRepository,
			strategyBotRunRecordRepository,
			contractTradingSymbolRepository,
			contractMaintenanceMarginTierRepository,
			contractAutoOrderRepository,
			transactionRepository,
			tradingStrategyUseCase,
			telegramDeliveryUseCase,
			binanceTradingKeyUseCase,
			pendingmessage.NewPendingMessageUseCase(
				pendingMessageRepository, strategyBotAccessUseCase, strategyBotAccessUseCase, telegramDeliveryUseCase, now,
				"replica-under-test", 2*time.Minute, 8),
			now),
		// 「立即運算」那一條走時鐘那一側，而它走的必須是同一條路。
		NewStrategyBotRoundUseCase(
			strategyBotAccessUseCase,
			NewStrategyBotRoundBookingUseCase(
				strategyBotRepository, strategyBotRunRecordRepository, nil, contractAutoOrderRepository, transactionRepository, now),
			tradingStrategyUseCase,
			strategyScriptAccessUseCase,
			indicator.NewSpotIndicatorCalculationUseCase(
				kCandleRepository, kcandle.NewMockKCandleSummaryDayRepository(mockController), tradingSymbolRepository,
				indicator.NewMockIndicatorScriptProxy(t),
				now, marketCatalog, 1000, nil),
			indicator.NewContractIndicatorCalculationUseCase(
				contractkcandle.NewMockKCandleContractRepository(mockController), contractkcandle.NewMockKCandleContractSummaryDayRepository(mockController),
				contractmarketdata.NewMockContractFundingRateSettlementRepository(mockController),
				contractmarketdata.NewMockContractPositionStatisticRepository(mockController),
				indicator.NewMockContractIndicatorScriptProxy(t), contractorderflowtest.NoOrderFlow(t),
				now, marketCatalog, 1000, nil),
			kcandle.NewKCandleUseCase(
				kCandleRepository, kcandle.NewMockKCandleSummaryDayRepository(mockController), tradingSymbolRepository, tradingSymbolRepository, now, marketCatalog, 1000, nil),
			contractkcandle.NewKCandleContractUseCase(
				contractkcandle.NewMockKCandleContractRepository(mockController), contractkcandle.NewMockKCandleContractSummaryDayRepository(mockController),
				tradingsymbol.NewMockContractTradingSymbolRepository(mockController), now, marketCatalog, 1000, nil),
			contractTradingSymbolRepository,
			contractMaintenanceMarginTierRepository,
			contractFundingRateSettlementRepository,
			NewMockJournalLinkOfferer(t),
			now,
			"replica-under-test",
			4,
			time.Minute,
			0))

	engine := gin.New()
	requiresSignIn := testsupport.DoorOpenFor(t, testsupport.SignedInViewerID)
	engine.POST("/strategy-bots", requiresSignIn, strategyBotHandler.CreateStrategyBot)
	engine.GET("/strategy-bots", requiresSignIn, strategyBotHandler.ListStrategyBots)
	engine.GET("/strategy-bots/:id", requiresSignIn, strategyBotHandler.GetStrategyBot)
	engine.PUT("/strategy-bots/:id", requiresSignIn, strategyBotHandler.UpdateStrategyBot)
	engine.DELETE("/strategy-bots/:id", requiresSignIn, strategyBotHandler.DeleteStrategyBot)
	engine.POST("/strategy-bots/:id/power", requiresSignIn, strategyBotHandler.StartStrategyBot)
	engine.DELETE("/strategy-bots/:id/power", requiresSignIn, strategyBotHandler.StopStrategyBot)
	engine.GET("/strategy-bots/:id/runs", requiresSignIn, strategyBotHandler.ListRunRecords)
	engine.POST("/strategy-bots/:id/runs", requiresSignIn, strategyBotHandler.RunRoundNow)
	engine.POST("/strategy-bots/:id/auto-order", requiresSignIn, strategyBotHandler.EnableAutoOrder)
	engine.DELETE("/strategy-bots/:id/auto-order", requiresSignIn, strategyBotHandler.DisableAutoOrder)

	return strategyBotRouterUnderTest{
		engine:                      engine,
		strategyBotRepository:       strategyBotRepository,
		strategyScriptRepository:    strategyScriptRepository,
		tradingStrategyRepository:   tradingStrategyRepository,
		telegramDeliveryRepository:  telegramDeliveryRepository,
		binanceTradingKeyRepository: binanceTradingKeyRepository,

		contractTradingSymbolRepository:         contractTradingSymbolRepository,
		contractMaintenanceMarginTierRepository: contractMaintenanceMarginTierRepository,
		outstandingEntry:                        &outstandingEntry,
		unsettledAutoOrderSymbols:               unsettledAutoOrderSymbols,
		listedRunSymbols:                        &listedRunSymbols,
	}
}

func (fixture strategyBotRouterUnderTest) send(
	method string, target string, body string,
) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()
	fixture.engine.ServeHTTP(recorder, request)

	return recorder
}

// aStrategyBotBody names a trading strategy rather than carrying its rules.
const aStrategyBotBody = `{
	"name": "早盤突破",
	"symbols": ["BTCUSDT"],
	"tradingStrategyId": 9,
	"triggerIntervalMinutes": 5
}`

// expectResolvableTradingStrategy lets the viewer use the named trading strategy, the only outside check saving a bot makes.
func (fixture strategyBotRouterUnderTest) expectResolvableTradingStrategy() {
	fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, uint(9)).
		Return(tradingstrategy.TradingStrategy{
			ID: 9, OwnerID: testsupport.SignedInViewerID, Name: "黃金交叉",
		}, nil).Maybe()
}

func aStoredStrategyBotRow(runState StrategyBotRunStateVo) StrategyBot {
	return StrategyBot{
		ID: 3, OwnerID: testsupport.SignedInViewerID, Name: "早盤突破", WatchedSymbols: []StrategyBotWatchedSymbol{{Symbol: "BTCUSDT"}},
		TradingStrategyID:      9,
		TradingStrategy:        tradingstrategy.TradingStrategy{ID: 9, Name: "黃金交叉"},
		TriggerIntervalMinutes: 5,
		RunState:               string(runState),
	}
}

func TestStrategyBotRouterCreatesABotAndAnswersWithIt(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)
	fixture.expectResolvableTradingStrategy()

	fixture.strategyBotRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, bot StrategyBot) (StrategyBot, error) {
			// The trading strategy arrived as an identifier only.
			assert.Equal(t, uint(9), bot.TradingStrategyID)
			// The owner comes from the proof of identity, never from the body.
			assert.Equal(t, testsupport.SignedInViewerID, bot.OwnerID)

			return aStoredStrategyBotRow(StrategyBotStopped), nil
		}).Once()

	response := fixture.send(http.MethodPost, "/strategy-bots", aStrategyBotBody)

	require.Equal(t, http.StatusCreated, response.Code)
	answer := map[string]any{}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
	assert.Equal(t, "早盤突破", answer["name"])
	assert.Equal(t, string(StrategyBotStopped), answer["runState"])
	// The strategy's name comes back beside its identifier so lists need no extra call per bot.
	assert.Equal(t, "黃金交叉", answer["tradingStrategyName"])
	assert.NotContains(t, answer, "ownerId")
}

func TestStrategyBotRouterListsAndReadsBots(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)

	fixture.strategyBotRepository.EXPECT().FindAllByOwner(mock.Anything, testsupport.SignedInViewerID).
		Return([]StrategyBot{aStoredStrategyBotRow(StrategyBotRunning)}, nil).Once()
	fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).
		Return(aStoredStrategyBotRow(StrategyBotRunning), nil).Once()

	listResponse := fixture.send(http.MethodGet, "/strategy-bots", "")
	require.Equal(t, http.StatusOK, listResponse.Code)
	listed := []map[string]any{}
	require.NoError(t, json.Unmarshal(listResponse.Body.Bytes(), &listed))
	require.Len(t, listed, 1)
	assert.Equal(t, string(StrategyBotRunning), listed[0]["runState"])

	getResponse := fixture.send(http.MethodGet, "/strategy-bots/3", "")
	assert.Equal(t, http.StatusOK, getResponse.Code)
}

func TestStrategyBotRouterRewritesAndDeletes(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)
	fixture.expectResolvableTradingStrategy()

	fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).
		Return(aStoredStrategyBotRow(StrategyBotStopped), nil).Times(3)
	fixture.strategyBotRepository.EXPECT().Save(mock.Anything, mock.Anything).
		Return(aStoredStrategyBotRow(StrategyBotStopped), nil).Once()
	fixture.strategyBotRepository.EXPECT().Delete(mock.Anything, uint(3)).Return(nil).Once()

	updateResponse := fixture.send(http.MethodPut, "/strategy-bots/3", aStrategyBotBody)
	assert.Equal(t, http.StatusOK, updateResponse.Code)

	deleteResponse := fixture.send(http.MethodDelete, "/strategy-bots/3", "")
	assert.Equal(t, http.StatusNoContent, deleteResponse.Code)
}

func TestStrategyBotRouterKeepsABotWhoseEntryOrderStillRests(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)
	*fixture.outstandingEntry = true
	fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).
		Return(aStoredStrategyBotRow(StrategyBotRunning), nil).Once()

	response := fixture.send(http.MethodDelete, "/strategy-bots/3", "")

	require.Equal(t, http.StatusConflict, response.Code)
	answer := map[string]string{}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
	assert.Equal(t, "autoOrderEntryOutstanding", answer["reason"])
}

func TestStrategyBotRouterCarriesTheEntrySlippageTolerance(t *testing.T) {
	testCases := []struct {
		name              string
		body              string
		stored            string
		expectedTolerance string
	}{
		{name: "建立時沒給就是 0.1", body: aStrategyBotBody, expectedTolerance: "0.1"},
		{name: "建立時給 0", body: `{"name":"早盤突破","symbols":["BTCUSDT"],"tradingStrategyId":9,"triggerIntervalMinutes":5,
			"autoOrderEntrySlippageTolerancePercentage":0}`, expectedTolerance: "0"},
		{name: "建立時給 5", body: `{"name":"早盤突破","symbols":["BTCUSDT"],"tradingStrategyId":9,"triggerIntervalMinutes":5,
			"autoOrderEntrySlippageTolerancePercentage":"5"}`, expectedTolerance: "5"},
		{name: "改寫時沒給就保留", body: aStrategyBotBody, stored: "0.3", expectedTolerance: "0.3"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newStrategyBotRouterUnderTest(t)
			fixture.expectResolvableTradingStrategy()
			method, path := http.MethodPost, "/strategy-bots"
			if testCase.stored != "" {
				method, path = http.MethodPut, "/strategy-bots/3"
				storedRow := aStoredStrategyBotRow(StrategyBotStopped)
				storedRow.AutoOrderEntrySlippageTolerancePercentage = decimal.RequireFromString(testCase.stored)
				fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).Return(storedRow, nil).Maybe()
			}
			fixture.strategyBotRepository.EXPECT().Save(mock.Anything, mock.Anything).
				RunAndReturn(func(_ context.Context, bot StrategyBot) (StrategyBot, error) {
					return bot, nil
				}).Once()

			response := fixture.send(method, path, testCase.body)

			require.Less(t, response.Code, http.StatusMultipleChoices, response.Body.String())
			answer := map[string]any{}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
			assert.Equal(t, testCase.expectedTolerance, answer["autoOrderEntrySlippageTolerancePercentage"])
		})
	}
}

func TestStrategyBotRouterRefusesAnEntrySlippageToleranceOutOfRange(t *testing.T) {
	for _, tolerance := range []string{"5.01", "-0.1"} {
		t.Run(tolerance, func(t *testing.T) {
			fixture := newStrategyBotRouterUnderTest(t)
			fixture.expectResolvableTradingStrategy()
			// No Save expectation: saving fails the test.

			response := fixture.send(http.MethodPost, "/strategy-bots",
				`{"name":"早盤突破","symbols":["BTCUSDT"],"tradingStrategyId":9,"triggerIntervalMinutes":5,
				"autoOrderEntrySlippageTolerancePercentage":`+tolerance+`}`)

			require.Equal(t, http.StatusBadRequest, response.Code)
			assert.Contains(t, response.Body.String(), "進場滑價容忍度必須介於 0 到 5 之間（單位：%）")
		})
	}
}

func TestStrategyBotRouterStartsAndStops(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)

	fixture.telegramDeliveryRepository.EXPECT().FindOneByUser(mock.Anything, testsupport.SignedInViewerID).
		Return(telegramdelivery.TelegramDelivery{UserID: testsupport.SignedInViewerID}, nil).Maybe()
	fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).
		Return(aStoredStrategyBotRow(StrategyBotStopped), nil).Once()
	fixture.strategyBotRepository.EXPECT().
		CountRunningByOwner(mock.Anything, testsupport.SignedInViewerID).Return(0, nil).Once()
	fixture.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	startResponse := fixture.send(http.MethodPost, "/strategy-bots/3/power", "")
	require.Equal(t, http.StatusOK, startResponse.Code)
	assert.Contains(t, startResponse.Body.String(), string(StrategyBotRunning))

	fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).
		Return(aStoredStrategyBotRow(StrategyBotRunning), nil).Once()
	fixture.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	stopResponse := fixture.send(http.MethodDelete, "/strategy-bots/3/power", "")
	require.Equal(t, http.StatusOK, stopResponse.Code)
	assert.Contains(t, stopResponse.Body.String(), string(StrategyBotStopped))
}

func TestStrategyBotRouterMapsEachRefusalOntoItsOwnStatus(t *testing.T) {
	testCases := []struct {
		name           string
		arrange        func(fixture strategyBotRouterUnderTest)
		method         string
		target         string
		body           string
		expectedStatus int
	}{
		{
			name:           "an identifier that is not a positive number",
			arrange:        func(strategyBotRouterUnderTest) {},
			method:         http.MethodGet,
			target:         "/strategy-bots/0",
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "a body that is not readable",
			arrange:        func(strategyBotRouterUnderTest) {},
			method:         http.MethodPost,
			target:         "/strategy-bots",
			body:           "{",
			expectedStatus: http.StatusBadRequest,
		},
		{
			name: "a bot that breaks a rule",
			arrange: func(fixture strategyBotRouterUnderTest) {
				fixture.expectResolvableTradingStrategy()
			},
			method:         http.MethodPost,
			target:         "/strategy-bots",
			body:           `{"name": "", "symbols": ["BTCUSDT"], "triggerIntervalMinutes": 5}`,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name: "a bot that is not this person's",
			arrange: func(fixture strategyBotRouterUnderTest) {
				strangersBot := aStoredStrategyBotRow(StrategyBotStopped)
				strangersBot.OwnerID = testsupport.SignedInViewerID + 1
				fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).
					Return(strangersBot, nil).Once()
			},
			method:         http.MethodGet,
			target:         "/strategy-bots/3",
			expectedStatus: http.StatusNotFound,
		},
		{
			name: "starting with nowhere to be spoken to",
			arrange: func(fixture strategyBotRouterUnderTest) {
				fixture.telegramDeliveryRepository.EXPECT().
					FindOneByUser(mock.Anything, testsupport.SignedInViewerID).
					Return(telegramdelivery.TelegramDelivery{}, telegramdelivery.ErrTelegramDeliveryNotConfigured).Once()
				fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).
					Return(aStoredStrategyBotRow(StrategyBotStopped), nil).Once()
				fixture.strategyBotRepository.EXPECT().
					CountRunningByOwner(mock.Anything, testsupport.SignedInViewerID).Return(0, nil).Once()
			},
			method:         http.MethodPost,
			target:         "/strategy-bots/3/power",
			expectedStatus: http.StatusBadRequest,
		},
		{
			name: "rewriting a bot that is running",
			arrange: func(fixture strategyBotRouterUnderTest) {
				fixture.expectResolvableTradingStrategy()
				fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).
					Return(aStoredStrategyBotRow(StrategyBotRunning), nil).Once()
			},
			method:         http.MethodPut,
			target:         "/strategy-bots/3",
			body:           aStrategyBotBody,
			expectedStatus: http.StatusConflict,
		},
		{
			name: "a name this person already uses",
			arrange: func(fixture strategyBotRouterUnderTest) {
				fixture.expectResolvableTradingStrategy()
				fixture.strategyBotRepository.EXPECT().Save(mock.Anything, mock.Anything).
					Return(StrategyBot{}, ErrStrategyBotNameConflict).Once()
			},
			method:         http.MethodPost,
			target:         "/strategy-bots",
			body:           aStrategyBotBody,
			expectedStatus: http.StatusConflict,
		},
		{
			name: "starting at the running limit",
			arrange: func(fixture strategyBotRouterUnderTest) {
				fixture.telegramDeliveryRepository.EXPECT().
					FindOneByUser(mock.Anything, testsupport.SignedInViewerID).
					Return(telegramdelivery.TelegramDelivery{UserID: testsupport.SignedInViewerID}, nil).Once()
				fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).
					Return(aStoredStrategyBotRow(StrategyBotStopped), nil).Once()
				fixture.strategyBotRepository.EXPECT().
					CountRunningByOwner(mock.Anything, testsupport.SignedInViewerID).Return(10, nil).Once()
			},
			method:         http.MethodPost,
			target:         "/strategy-bots/3/power",
			expectedStatus: http.StatusConflict,
		},
		{
			name: "storage that could not answer",
			arrange: func(fixture strategyBotRouterUnderTest) {
				fixture.strategyBotRepository.EXPECT().
					FindAllByOwner(mock.Anything, testsupport.SignedInViewerID).
					Return(nil, errors.New("the database went away")).Once()
			},
			method:         http.MethodGet,
			target:         "/strategy-bots",
			expectedStatus: http.StatusBadGateway,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newStrategyBotRouterUnderTest(t)
			testCase.arrange(fixture)

			response := fixture.send(testCase.method, testCase.target, testCase.body)

			assert.Equal(t, testCase.expectedStatus, response.Code)
		})
	}
}

func TestStrategyBotRouterRefusesEveryRouteWithoutProofOfIdentity(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)

	targets := []struct {
		method string
		target string
	}{
		{http.MethodPost, "/strategy-bots"},
		{http.MethodGet, "/strategy-bots"},
		{http.MethodGet, "/strategy-bots/3"},
		{http.MethodPut, "/strategy-bots/3"},
		{http.MethodDelete, "/strategy-bots/3"},
		{http.MethodPost, "/strategy-bots/3/power"},
		{http.MethodDelete, "/strategy-bots/3/power"},
	}

	for _, target := range targets {
		t.Run(target.method+" "+target.target, func(t *testing.T) {
			request := httptest.NewRequest(target.method, target.target, strings.NewReader(""))
			recorder := httptest.NewRecorder()
			fixture.engine.ServeHTTP(recorder, request)

			assert.Equal(t, http.StatusUnauthorized, recorder.Code)
		})
	}
}

func TestStrategyBotRouterRefusesAnUnreadableIdentifierOnEveryRouteThatTakesOne(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)

	targets := []struct {
		method string
		target string
		body   string
	}{
		{http.MethodGet, "/strategy-bots/abc", ""},
		{http.MethodPut, "/strategy-bots/abc", aStrategyBotBody},
		{http.MethodDelete, "/strategy-bots/abc", ""},
		{http.MethodPost, "/strategy-bots/abc/power", ""},
		{http.MethodDelete, "/strategy-bots/abc/power", ""},
		{http.MethodPut, "/strategy-bots/0", aStrategyBotBody},
		{http.MethodDelete, "/strategy-bots/0", ""},
		{http.MethodPost, "/strategy-bots/0/power", ""},
		{http.MethodDelete, "/strategy-bots/0/power", ""},
	}

	for _, target := range targets {
		t.Run(target.method+" "+target.target, func(t *testing.T) {
			response := fixture.send(target.method, target.target, target.body)

			assert.Equal(t, http.StatusBadRequest, response.Code)
		})
	}
}

func TestStrategyBotRouterRefusesAnUnreadableBodyOnARewrite(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)

	response := fixture.send(http.MethodPut, "/strategy-bots/3", "{")

	assert.Equal(t, http.StatusBadRequest, response.Code)
}

func TestStrategyBotRouterReportsStorageThatCouldNotAnswerOnEveryRoute(t *testing.T) {
	testCases := []struct {
		name    string
		arrange func(fixture strategyBotRouterUnderTest)
		method  string
		target  string
		body    string
	}{
		{
			name: "reading one",
			arrange: func(fixture strategyBotRouterUnderTest) {
				fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).
					Return(StrategyBot{}, errors.New("the database went away")).Once()
			},
			method: http.MethodGet, target: "/strategy-bots/3",
		},
		{
			name: "deleting one",
			arrange: func(fixture strategyBotRouterUnderTest) {
				fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).
					Return(aStoredStrategyBotRow(StrategyBotStopped), nil).Once()
				fixture.strategyBotRepository.EXPECT().Delete(mock.Anything, uint(3)).
					Return(errors.New("the database went away")).Once()
			},
			method: http.MethodDelete, target: "/strategy-bots/3",
		},
		{
			name: "rewriting one",
			arrange: func(fixture strategyBotRouterUnderTest) {
				fixture.expectResolvableTradingStrategy()
				fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).
					Return(aStoredStrategyBotRow(StrategyBotStopped), nil).Maybe()
				fixture.strategyBotRepository.EXPECT().Save(mock.Anything, mock.Anything).
					Return(StrategyBot{}, errors.New("the database went away")).Once()
			},
			method: http.MethodPut, target: "/strategy-bots/3", body: aStrategyBotBody,
		},
		{
			name: "starting one",
			arrange: func(fixture strategyBotRouterUnderTest) {
				fixture.telegramDeliveryRepository.EXPECT().
					FindOneByUser(mock.Anything, testsupport.SignedInViewerID).
					Return(telegramdelivery.TelegramDelivery{UserID: testsupport.SignedInViewerID}, nil).Once()
				fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).
					Return(StrategyBot{}, errors.New("the database went away")).Once()
			},
			method: http.MethodPost, target: "/strategy-bots/3/power",
		},
		{
			name: "stopping one",
			arrange: func(fixture strategyBotRouterUnderTest) {
				fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).
					Return(aStoredStrategyBotRow(StrategyBotRunning), nil).Once()
				fixture.strategyBotRepository.EXPECT().
					UpdateRunState(mock.Anything, mock.Anything).
					Return(errors.New("the database went away")).Once()
			},
			method: http.MethodDelete, target: "/strategy-bots/3/power",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newStrategyBotRouterUnderTest(t)
			testCase.arrange(fixture)

			response := fixture.send(testCase.method, testCase.target, testCase.body)

			assert.Equal(t, http.StatusBadGateway, response.Code)
		})
	}
}

// aPositionPlannedStrategyBotBody is the same bot with a position plan.
const aPositionPlannedStrategyBotBody = `{
	"name": "早盤突破",
	"symbols": ["BTCUSDT"],
	"tradingStrategyId": 9,
	"triggerIntervalMinutes": 5,
	"positionPlan": {
		"capital": "50000",
		"sizingMode": "percentage",
		"sizingValue": "10",
		"stopLossPercentage": "3",
		"takeProfitPercentage": "5"
	}
}`

func TestStrategyBotRouterCarriesThePositionPlanInAndBackOut(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)
	fixture.expectResolvableTradingStrategy()

	fixture.strategyBotRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, bot StrategyBot) (StrategyBot, error) {
			assert.Equal(t, "50000", bot.PositionPlanCapital.String())
			assert.Equal(t, "percentage", bot.PositionPlanSizingMode)
			assert.Equal(t, "10", bot.PositionPlanSizingValue.String())
			assert.Equal(t, "3", bot.PositionPlanStopLossPercentage.String())
			assert.Equal(t, "5", bot.PositionPlanTakeProfitPercentage.String())

			storedRow := aStoredStrategyBotRow(StrategyBotStopped)
			storedRow.PositionPlanCapital = bot.PositionPlanCapital
			storedRow.PositionPlanSizingMode = bot.PositionPlanSizingMode
			storedRow.PositionPlanSizingValue = bot.PositionPlanSizingValue
			storedRow.PositionPlanStopLossPercentage = bot.PositionPlanStopLossPercentage
			storedRow.PositionPlanTakeProfitPercentage = bot.PositionPlanTakeProfitPercentage

			return storedRow, nil
		}).Once()

	response := fixture.send(
		http.MethodPost, "/strategy-bots", aPositionPlannedStrategyBotBody)

	require.Equal(t, http.StatusCreated, response.Code)

	// It is echoed back so an edit screen can show the current plan.
	answer := struct {
		PositionPlan struct {
			Capital            string `json:"capital"`
			SizingMode         string `json:"sizingMode"`
			StopLossPercentage string `json:"stopLossPercentage"`
		} `json:"positionPlan"`
	}{}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
	assert.Equal(t, "50000", answer.PositionPlan.Capital)
	assert.Equal(t, "percentage", answer.PositionPlan.SizingMode)
	assert.Equal(t, "3", answer.PositionPlan.StopLossPercentage)

	// No leverage field either: an unfilled multiplier would read "0" forever, so the word itself is checked.
	assert.NotContains(t, response.Body.String(), "everage")
}

// A bot asking to borrow is refused on save only, since refusing during a round would silently stop bots saved before the rule.
func TestStrategyBotRouterRefusesABotThatAsksToBorrow(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)
	fixture.expectResolvableTradingStrategy()

	// Nothing is stored: gomock has no expectation for Save.
	response := fixture.send(http.MethodPost, "/strategy-bots", strings.Replace(
		aPositionPlannedStrategyBotBody,
		`"capital": "50000",`, `"capital": "50000", "leverage": "3",`, 1))

	require.Equal(t, http.StatusBadRequest, response.Code)
	// Reuses the replay's own message.
	assert.Contains(t, response.Body.String(), "沒有人借錢給你")
}

func TestStrategyBotRouterRefusesAPositionPlanItCannotUse(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)
	fixture.expectResolvableTradingStrategy()

	// Nothing is stored: gomock has no expectation for Save.
	response := fixture.send(http.MethodPost, "/strategy-bots", strings.Replace(
		aPositionPlannedStrategyBotBody, `"sizingValue": "10"`, `"sizingValue": "150"`, 1))

	// Same status as any refused bot, because it carries the same sentinel.
	require.Equal(t, http.StatusBadRequest, response.Code)
	// The replay's message is passed through, with no mention of a backtest.
	assert.Contains(t, response.Body.String(), "百分比必須大於零且不超過一百")
	assert.NotContains(t, response.Body.String(), "backtest")
}

// Such a bot suggests no position and sends the plain message.
func TestStrategyBotRouterAcceptsABotWithNoPositionPlan(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)
	fixture.expectResolvableTradingStrategy()

	fixture.strategyBotRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, bot StrategyBot) (StrategyBot, error) {
			assert.True(t, bot.PositionPlanCapital.IsZero())

			return aStoredStrategyBotRow(StrategyBotStopped), nil
		}).Once()

	response := fixture.send(http.MethodPost, "/strategy-bots", aStrategyBotBody)

	require.Equal(t, http.StatusCreated, response.Code)
}

func TestStrategyBotRouterAutoOrder(t *testing.T) {
	keyConfiguredAt := time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)

	t.Run("switching on answers with the bot showing it on", func(t *testing.T) {
		fixture := newStrategyBotRouterUnderTest(t)
		fixture.binanceTradingKeyRepository.EXPECT().FindOneByUser(mock.Anything, testsupport.SignedInViewerID).
			Return(binancetradingkey.BinanceTradingKey{SpotTradingEnabled: true, UpdatedAt: keyConfiguredAt}, nil).Once()
		fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).
			Return(aStoredStrategyBotRow(StrategyBotStopped), nil).Once()
		fixture.strategyBotRepository.EXPECT().
			EnableAutoOrder(mock.Anything, uint(3), testsupport.SignedInViewerID, keyConfiguredAt).Return(nil).Once()

		response := fixture.send(http.MethodPost, "/strategy-bots/3/auto-order", "")

		require.Equal(t, http.StatusOK, response.Code)
		assert.Contains(t, response.Body.String(), `"autoOrderEnabled":true`)
	})

	t.Run("each refusal to switch on is a conflict with a named reason", func(t *testing.T) {
		testCases := []struct {
			name           string
			arrange        func(fixture strategyBotRouterUnderTest)
			expectedReason string
		}{
			{
				name: "no trading key",
				arrange: func(fixture strategyBotRouterUnderTest) {
					fixture.binanceTradingKeyRepository.EXPECT().FindOneByUser(mock.Anything, testsupport.SignedInViewerID).
						Return(binancetradingkey.BinanceTradingKey{}, binancetradingkey.ErrBinanceTradingKeyNotConfigured).Once()
				},
				expectedReason: "binanceTradingKeyNotConfigured",
			},
			{
				name: "the key cannot trade spot",
				arrange: func(fixture strategyBotRouterUnderTest) {
					fixture.binanceTradingKeyRepository.EXPECT().FindOneByUser(mock.Anything, testsupport.SignedInViewerID).
						Return(binancetradingkey.BinanceTradingKey{ContractTradingEnabled: true, UpdatedAt: keyConfiguredAt}, nil).Once()
				},
				expectedReason: "tradableMarketNotCovered",
			},
			{
				name: "the key changed meanwhile",
				arrange: func(fixture strategyBotRouterUnderTest) {
					fixture.binanceTradingKeyRepository.EXPECT().FindOneByUser(mock.Anything, testsupport.SignedInViewerID).
						Return(binancetradingkey.BinanceTradingKey{SpotTradingEnabled: true, UpdatedAt: keyConfiguredAt}, nil).Once()
					fixture.strategyBotRepository.EXPECT().
						EnableAutoOrder(mock.Anything, uint(3), testsupport.SignedInViewerID, keyConfiguredAt).
						Return(ErrStrategyBotAutoOrderKeyChanged).Once()
				},
				expectedReason: "binanceTradingKeyChanged",
			},
		}

		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				fixture := newStrategyBotRouterUnderTest(t)
				fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).
					Return(aStoredStrategyBotRow(StrategyBotStopped), nil).Once()
				testCase.arrange(fixture)

				response := fixture.send(http.MethodPost, "/strategy-bots/3/auto-order", "")

				require.Equal(t, http.StatusConflict, response.Code)
				assert.Contains(t, response.Body.String(), `"reason":"`+testCase.expectedReason+`"`)
			})
		}
	})

	t.Run("switching off answers with the bot showing it off", func(t *testing.T) {
		fixture := newStrategyBotRouterUnderTest(t)
		switchedOn := aStoredStrategyBotRow(StrategyBotRunning)
		switchedOn.AutoOrderEnabled = true
		fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).Return(switchedOn, nil).Once()
		fixture.strategyBotRepository.EXPECT().DisableAutoOrder(mock.Anything, uint(3)).Return(nil).Once()

		response := fixture.send(http.MethodDelete, "/strategy-bots/3/auto-order", "")

		require.Equal(t, http.StatusOK, response.Code)
		assert.Contains(t, response.Body.String(), `"autoOrderEnabled":false`)
	})

	t.Run("a bot that is not there is not found either way", func(t *testing.T) {
		for _, method := range []string{http.MethodPost, http.MethodDelete} {
			fixture := newStrategyBotRouterUnderTest(t)
			fixture.binanceTradingKeyRepository.EXPECT().FindOneByUser(mock.Anything, testsupport.SignedInViewerID).
				Return(binancetradingkey.BinanceTradingKey{SpotTradingEnabled: true, UpdatedAt: keyConfiguredAt}, nil).Maybe()
			fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).
				Return(StrategyBot{}, StrategyBotNotFound(3)).Once()

			response := fixture.send(method, "/strategy-bots/3/auto-order", "")

			assert.Equal(t, http.StatusNotFound, response.Code, method)
		}
	})

	t.Run("an unreadable bot identifier is a bad request", func(t *testing.T) {
		fixture := newStrategyBotRouterUnderTest(t)

		assert.Equal(t, http.StatusBadRequest, fixture.send(http.MethodPost, "/strategy-bots/zero/auto-order", "").Code)
		assert.Equal(t, http.StatusBadRequest, fixture.send(http.MethodDelete, "/strategy-bots/0/auto-order", "").Code)
	})
}

func TestStrategyBotRouterTakesAListOfSymbolsAndShowsEachOnesState(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)
	fixture.expectResolvableTradingStrategy()

	fixture.strategyBotRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, bot StrategyBot) (StrategyBot, error) {
			assert.Equal(t, []string{"BTCUSDT", "ETHUSDT"}, bot.Symbols())

			storedBot := aStoredStrategyBotRow(StrategyBotStopped)
			storedBot.MarketDataKind = string(market.MarketDataKindKCandle)
			storedBot.WatchedSymbols = []StrategyBotWatchedSymbol{
				{Symbol: "BTCUSDT", AllocationPercentage: decimal.NewFromInt(50), LastSentSignal: string(position.SignalBuy)},
				{Symbol: "ETHUSDT", AllocationPercentage: decimal.NewFromInt(50), Conflicting: true, HaltReason: string(StrategyBotHaltScriptFailed)},
			}

			return storedBot, nil
		}).Once()

	response := fixture.send(http.MethodPost, "/strategy-bots", `{
		"name": "早盤突破", "symbols": ["btcusdt", "ETHUSDT"], "tradingStrategyId": 9, "triggerIntervalMinutes": 5
	}`)

	require.Equal(t, http.StatusCreated, response.Code)
	answer := map[string]any{}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
	assert.NotContains(t, answer, "symbol")
	assert.Equal(t, []any{
		map[string]any{"symbol": "BTCUSDT", "allocationPercentage": "50", "lastSentSignal": "buy", "conflicting": false},
		map[string]any{"symbol": "ETHUSDT", "allocationPercentage": "50", "conflicting": true, "haltReason": "scriptFailed"},
	}, answer["watchedSymbols"])
}

func TestStrategyBotRouterRefusesRemovingASymbolThatIsNotYetFlat(t *testing.T) {
	testCases := []struct {
		name                string
		ethereumPosition    string
		ethereumOrderInWork bool
		expectedReason      string
		expectedMessage     string
	}{
		{
			name: "a symbol still holding what auto orders opened", ethereumPosition: "long",
			expectedReason: "watchedSymbolHoldsPosition", expectedMessage: "ETHUSDT 還有機器人持倉，要先讓它空手才能移除",
		},
		{
			name: "a symbol with an auto order not yet done", ethereumOrderInWork: true,
			expectedReason: "watchedSymbolAutoOrderOutstanding", expectedMessage: "ETHUSDT 還有沒做完的自動下單，要等它做完才能移除",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newStrategyBotRouterUnderTest(t)
			fixture.expectResolvableTradingStrategy()
			storedBot := aStoredStrategyBotRow(StrategyBotStopped)
			storedBot.WatchedSymbols = []StrategyBotWatchedSymbol{
				{Symbol: "BTCUSDT"},
				{Symbol: "ETHUSDT", AutoOrderPositionDirection: testCase.ethereumPosition},
			}
			fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).Return(storedBot, nil).Maybe()
			fixture.unsettledAutoOrderSymbols["ETHUSDT"] = testCase.ethereumOrderInWork

			response := fixture.send(http.MethodPut, "/strategy-bots/3", aStrategyBotBody)

			require.Equal(t, http.StatusConflict, response.Code)
			answer := map[string]string{}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
			assert.Equal(t, testCase.expectedReason, answer["reason"])
			assert.Contains(t, answer["message"], testCase.expectedMessage)
		})
	}
}

func TestStrategyBotRouterRefusesAListOfSymbolsItCannotWatch(t *testing.T) {
	testCases := []struct {
		name            string
		symbols         string
		expectedMessage string
	}{
		{name: "no symbols at all", symbols: `[]`, expectedMessage: "必須指定這台機器人要盯哪些交易標的"},
		{name: "the same symbol twice", symbols: `["BTCUSDT", "btcusdt"]`, expectedMessage: "交易標的 BTCUSDT 重複了"},
		{
			name:            "eleven symbols",
			symbols:         `["A1","A2","A3","A4","A5","A6","A7","A8","A9","A10","A11"]`,
			expectedMessage: "一台機器人最多盯 10 個交易標的",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newStrategyBotRouterUnderTest(t)
			fixture.expectResolvableTradingStrategy()

			response := fixture.send(http.MethodPost, "/strategy-bots", fmt.Sprintf(
				`{"name": "早盤突破", "symbols": %s, "tradingStrategyId": 9, "triggerIntervalMinutes": 5}`,
				testCase.symbols))

			require.Equal(t, http.StatusBadRequest, response.Code)
			assert.Contains(t, response.Body.String(), testCase.expectedMessage)
		})
	}
}

func TestStrategyBotRouterNarrowsTheHistoryToOneSymbol(t *testing.T) {
	testCases := []struct {
		name           string
		target         string
		expectedSymbol string
	}{
		{name: "the whole history when no symbol is named", target: "/strategy-bots/3/runs", expectedSymbol: ""},
		{name: "one symbol's, read the way symbols are stored", target: "/strategy-bots/3/runs?symbol=ethusdt",
			expectedSymbol: "ETHUSDT"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newStrategyBotRouterUnderTest(t)
			fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).
				Return(aStoredStrategyBotRow(StrategyBotRunning), nil).Once()

			response := fixture.send(http.MethodGet, testCase.target, "")

			require.Equal(t, http.StatusOK, response.Code)
			assert.Equal(t, []string{testCase.expectedSymbol}, *fixture.listedRunSymbols)
			listed := []map[string]any{}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &listed))
			require.Len(t, listed, 1)
			assert.Equal(t, "ETHUSDT", listed[0]["symbol"])
		})
	}
}

func TestStrategyBotRouterTakesEachWatchedSymbolsShareInsideThePositionPlan(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)
	fixture.expectResolvableTradingStrategy()
	fixture.strategyBotRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, bot StrategyBot) (StrategyBot, error) {
			require.Len(t, bot.WatchedSymbols, 2)
			assert.Equal(t, "60", bot.WatchedSymbols[0].AllocationPercentage.String())
			assert.Equal(t, "40", bot.WatchedSymbols[1].AllocationPercentage.String())

			storedBot := aStoredStrategyBotRow(StrategyBotStopped)
			storedBot.WatchedSymbols = bot.WatchedSymbols

			return storedBot, nil
		}).Once()

	response := fixture.send(http.MethodPost, "/strategy-bots", `{
		"name": "早盤突破", "symbols": ["BTCUSDT", "ETHUSDT"], "tradingStrategyId": 9, "triggerIntervalMinutes": 5,
		"positionPlan": {"capital": "1000", "capitalAllocations": [
			{"symbol": "btcusdt", "allocationPercentage": 60}, {"symbol": "ETHUSDT", "allocationPercentage": "40"}
		]}
	}`)

	require.Equal(t, http.StatusCreated, response.Code)
	answer := map[string]any{}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
	watchedSymbols := answer["watchedSymbols"].([]any)
	require.Len(t, watchedSymbols, 2)
	assert.Equal(t, "60", watchedSymbols[0].(map[string]any)["allocationPercentage"])
	assert.Equal(t, "40", watchedSymbols[1].(map[string]any)["allocationPercentage"])
}

func TestStrategyBotRouterRefusesSharesPastTheWholeAsABadRequest(t *testing.T) {
	fixture := newStrategyBotRouterUnderTest(t)
	fixture.expectResolvableTradingStrategy()

	response := fixture.send(http.MethodPost, "/strategy-bots", `{
		"name": "早盤突破", "symbols": ["BTCUSDT", "ETHUSDT"], "tradingStrategyId": 9, "triggerIntervalMinutes": 5,
		"positionPlan": {"capital": "1000", "capitalAllocations": [
			{"symbol": "BTCUSDT", "allocationPercentage": 70}, {"symbol": "ETHUSDT", "allocationPercentage": 40}
		]}
	}`)

	require.Equal(t, http.StatusBadRequest, response.Code)
	answer := map[string]any{}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
	assert.Contains(t, answer["message"], "分配比例加起來是 110%，不得超過 100%")
}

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
			name: "rewriting a spot bot as a contract one",
			answer: func(t *testing.T) *httptest.ResponseRecorder {
				fixture := newStrategyBotRouterUnderTest(t)
				fixture.expectResolvableTradingStrategy()
				fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).
					Return(aStoredStrategyBotRow(StrategyBotStopped), nil).Maybe()

				return fixture.send(http.MethodPut, "/strategy-bots/3", aContractStrategyBotBody)
			},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   `{"message": "strategy bot validation failed: 行情種類建立後不得更換——這台機器人吃的是 K 線；要吃合約行情請另建一台"}`,
		},
		{
			name: "a contract bot below one times",
			answer: func(t *testing.T) *httptest.ResponseRecorder {
				fixture := newStrategyBotRouterUnderTest(t)
				fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, uint(9)).
					Return(tradingstrategy.TradingStrategy{
						ID: 9, OwnerID: testsupport.SignedInViewerID, MarketDataKind: string(market.MarketDataKindContractKCandle),
					}, nil).Maybe()

				return fixture.send(http.MethodPost, "/strategy-bots",
					strings.Replace(aContractStrategyBotBody, `"leverage": "5"`, `"leverage": "0.5"`, 1))
			},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   `{"message": "strategy bot validation failed: 槓桿倍數不得小於 1 倍"}`,
		},
		{
			name: "switching on auto order with a key that cannot trade spot",
			answer: func(t *testing.T) *httptest.ResponseRecorder {
				fixture := newStrategyBotRouterUnderTest(t)
				fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).
					Return(aStoredStrategyBotRow(StrategyBotStopped), nil).Once()
				fixture.binanceTradingKeyRepository.EXPECT().FindOneByUser(mock.Anything, testsupport.SignedInViewerID).
					Return(binancetradingkey.BinanceTradingKey{
						ContractTradingEnabled: true, UpdatedAt: time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC),
					}, nil).Once()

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

// A refusal from a rule several features share keeps the status and the whole body of the feature that asked.
func TestSharedRuleRefusalsAnswerWithTheAskingFeaturesStatus(t *testing.T) {
	postBot := func(kind market.MarketDataKindVo, body string, replaced string, replacement string) func(*testing.T) (int, string) {
		return func(t *testing.T) (int, string) {
			t.Helper()
			require.Contains(t, body, replaced)
			fixture := newStrategyBotRouterUnderTest(t)
			fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, uint(9)).
				Return(tradingstrategy.TradingStrategy{
					ID: 9, OwnerID: testsupport.SignedInViewerID, MarketDataKind: string(kind),
				}, nil).Maybe()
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
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			status, body := testCase.post(t)

			assert.Equal(t, http.StatusBadRequest, status)
			assert.Equal(t, testCase.expectedBody, body)
		})
	}
}
