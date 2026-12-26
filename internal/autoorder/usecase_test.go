package autoorder_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const (
	autoOrderID        = uint(41)
	autoOrderBotID     = uint(3)
	autoOrderOwnerID   = uint(7)
	autoOrderReplica   = "replica-a"
	autoOrderBotName   = "合約突破"
	openClientOrderID  = "gt-ao-41-open"
	closeClientOrderID = "gt-ao-41-close"
	stopLossClientID   = "gt-ao-41-sl"
	takeProfitClientID = "gt-ao-41-tp"
	// earlierStopLossID and earlierTakeProfitID guard a position an earlier order opened.
	earlierStopLossID   = "gt-ao-30-sl"
	earlierTakeProfitID = "gt-ao-30-tp"
)

// autoOrderRoundRanAt is when the order's round ran; the deadline is two minutes later.
var autoOrderRoundRanAt = time.Date(2026, 10, 4, 6, 30, 0, 0, time.UTC)

var theCredential = binancetradingkey.TradingKeyCredentialVo{ApiKey: "the-api-key", SecretKey: "the-secret-key"}

type autoOrderExecutionUnderTest struct {
	executionApplication  *autoorder.ContractAutoOrderExecutionApplication
	contractOrderProxy    *autoorder.MockContractOrderProxy
	verificationProxy     *binancetradingkey.MockTradingKeyVerificationProxy
	strategyBotRepository *mocks.MockIStrategyBotRepository
	// now is what the clock answers; a test moves it.
	now *time.Time
	// claimed is what the claim answers; claims counts how often it was asked.
	claimed *bool
	claims  *int
	bot     *entities.StrategyBot
	queue   *[]autoorder.ContractAutoOrder
	// saved, positions, messages and switchedOff are every write, in order.
	saved       *[]autoorder.ContractAutoOrder
	positions   *[]autoorder.AutoOrderPositionVo
	messages    *[]pendingmessage.PendingMessage
	switchedOff *[][]string
	// failures makes a storage read or write fail, or the claim be lost, at that point.
	failures *autoOrderStorageFailures
	// key is the owner's stored trading key; nil means none is stored.
	key *binancetradingkey.BinanceTradingKey
	// unsealFailure makes the stored key impossible to open.
	unsealFailure *error
	// laterOrderQueued is whether the bot has a newer order waiting behind this one.
	laterOrderQueued *bool
	// tickSize is the contract's price step; an invalid one means the contract has none.
	tickSize *decimal.NullDecimal
}

type autoOrderStorageFailures struct {
	candidates error
	findBot    error
	findKey    error
	saveError  error
	claimLost  bool
	position   error
	enqueue    error
	switchOff  error
	// laterOrders makes asking whether a newer order waits behind this one fail.
	laterOrders error
}

func newAutoOrderExecutionUnderTest(t *testing.T) autoOrderExecutionUnderTest {
	controller := gomock.NewController(t)

	now := autoOrderRoundRanAt.Add(10 * time.Second)

	queue := []autoorder.ContractAutoOrder{}
	claimed := true
	claims := 0
	saved := []autoorder.ContractAutoOrder{}
	contractAutoOrderRepository := autoorder.NewMockContractAutoOrderRepository(controller)
	failures := autoOrderStorageFailures{}
	contractAutoOrderRepository.EXPECT().FindDispatchCandidates(gomock.Any(), gomock.Any()).
		DoAndReturn(func(context.Context, int) ([]autoorder.ContractAutoOrder, error) {
			return queue, failures.candidates
		}).AnyTimes()
	contractAutoOrderRepository.EXPECT().Claim(gomock.Any(), autoOrderID, autoOrderReplica, gomock.Any(), gomock.Any()).
		DoAndReturn(func(context.Context, uint, string, time.Time, time.Time) (bool, error) {
			claims++

			return claimed, nil
		}).AnyTimes()
	contractAutoOrderRepository.EXPECT().SaveProgress(gomock.Any(), gomock.Any(), autoOrderReplica).
		DoAndReturn(func(_ context.Context, order autoorder.ContractAutoOrder, _ string) (bool, error) {
			if failures.saveError != nil {
				return false, failures.saveError
			}
			if failures.claimLost {
				return false, nil
			}
			saved = append(saved, order)

			return true, nil
		}).AnyTimes()

	laterOrderQueued := false
	contractAutoOrderRepository.EXPECT().ExistsUnsettledAfter(gomock.Any(), autoOrderBotID, "BTCUSDT", autoOrderID).
		DoAndReturn(func(context.Context, uint, string, uint) (bool, error) {
			return laterOrderQueued, failures.laterOrders
		}).AnyTimes()

	bot := entities.StrategyBot{
		ID: autoOrderBotID, OwnerID: autoOrderOwnerID, Name: autoOrderBotName, WatchedSymbols: []entities.StrategyBotWatchedSymbol{{Symbol: "BTCUSDT"}},
		MarketDataKind: string(market.MarketDataKindContractKCandle), RunState: string(vo.StrategyBotRunning),
		AutoOrderEnabled: true,
	}
	positions := []autoorder.AutoOrderPositionVo{}
	switchedOff := [][]string{}
	strategyBotRepository := mocks.NewMockIStrategyBotRepository(controller)
	strategyBotRepository.EXPECT().FindOne(gomock.Any(), autoOrderBotID).
		DoAndReturn(func(context.Context, uint) (entities.StrategyBot, error) { return bot, failures.findBot }).AnyTimes()
	strategyBotRepository.EXPECT().UpdateAutoOrderPosition(gomock.Any(), autoOrderBotID, "BTCUSDT", gomock.Any()).
		DoAndReturn(func(executionContext context.Context, _ uint, _ string, botPosition autoorder.AutoOrderPositionVo) error {
			assert.True(t, isInsideTransaction(executionContext), "the bot's position is written outside the step's transaction")
			if failures.position != nil {
				return failures.position
			}
			positions = append(positions, botPosition)

			return nil
		}).AnyTimes()
	strategyBotRepository.EXPECT().DisableAutoOrderByOwner(gomock.Any(), autoOrderOwnerID, gomock.Any()).
		DoAndReturn(func(executionContext context.Context, _ uint, kinds []string) error {
			assert.True(t, isInsideTransaction(executionContext), "auto order is switched off outside the settling transaction")
			if failures.switchOff != nil {
				return failures.switchOff
			}
			switchedOff = append(switchedOff, kinds)

			return nil
		}).AnyTimes()

	key := &binancetradingkey.BinanceTradingKey{
		UserID: autoOrderOwnerID, SealedApiKey: "sealed-api", SealedSecretKey: "sealed-secret",
		ContractTradingEnabled: true,
	}
	binanceTradingKeyRepository := binancetradingkey.NewMockBinanceTradingKeyRepository(controller)
	binanceTradingKeyRepository.EXPECT().FindOneByUser(gomock.Any(), autoOrderOwnerID).
		DoAndReturn(func(context.Context, uint) (binancetradingkey.BinanceTradingKey, error) {
			if failures.findKey != nil {
				return binancetradingkey.BinanceTradingKey{}, failures.findKey
			}
			if key == nil {
				return binancetradingkey.BinanceTradingKey{}, binancetradingkey.ErrBinanceTradingKeyNotConfigured
			}

			return *key, nil
		}).AnyTimes()
	unsealFailure := error(nil)
	secretSealProxy := binancetradingkey.NewMockSecretSealProxy(controller)
	secretSealProxy.EXPECT().Unseal("sealed-api").DoAndReturn(func(string) (string, error) {
		return "the-api-key", unsealFailure
	}).AnyTimes()
	secretSealProxy.EXPECT().Unseal("sealed-secret").Return("the-secret-key", nil).AnyTimes()

	tickSize := decimal.NewNullDecimal(decimal.RequireFromString("0.1"))
	contractTradingSymbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(controller)
	contractTradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
		DoAndReturn(func(context.Context, string) (tradingsymbol.ContractTradingSymbol, bool, error) {
			return tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", TickSize: tickSize}, true, nil
		}).AnyTimes()

	messages := []pendingmessage.PendingMessage{}
	pendingMessageRepository := pendingmessage.NewMockPendingMessageRepository(controller)
	pendingMessageRepository.EXPECT().Enqueue(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, message pendingmessage.PendingMessage) error {
			assert.True(t, isInsideTransaction(executionContext), "the result is queued outside the settling transaction")
			if failures.enqueue != nil {
				return failures.enqueue
			}
			messages = append(messages, message)

			return nil
		}).AnyTimes()

	transactionRepository := autoorder.NewMockTransactionRepository(controller)
	transactionRepository.EXPECT().Atomically(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
			return work(context.WithValue(executionContext, insideTransaction{}, true))
		}).AnyTimes()

	contractOrderProxy := autoorder.NewMockContractOrderProxy(controller)
	verificationProxy := binancetradingkey.NewMockTradingKeyVerificationProxy(controller)

	return autoOrderExecutionUnderTest{
		executionApplication: autoorder.NewContractAutoOrderExecutionApplication(autoorder.NewContractAutoOrderService(
			contractAutoOrderRepository,
			service.NewStrategyBotService(strategyBotRepository, nil, nil, nil, nil, nil, nil, nil, nil),
			strategyBotRepository, strategyBotRepository, binanceTradingKeyRepository,
			contractTradingSymbolRepository, pendingMessageRepository, transactionRepository, secretSealProxy,
			contractOrderProxy, verificationProxy, func() time.Time { return now }, autoOrderReplica, 2*time.Minute, 4)),
		contractOrderProxy:    contractOrderProxy,
		verificationProxy:     verificationProxy,
		strategyBotRepository: strategyBotRepository,
		now:                   &now,
		claimed:               &claimed,
		claims:                &claims,
		bot:                   &bot,
		queue:                 &queue,
		saved:                 &saved,
		positions:             &positions,
		messages:              &messages,
		switchedOff:           &switchedOff,
		failures:              &failures,
		key:                   key,
		unsealFailure:         &unsealFailure,
		laterOrderQueued:      &laterOrderQueued,
		tickSize:              &tickSize,
	}
}

// anAutoOrder is queued by a round that ran at autoOrderRoundRanAt with a reference price of 85000, a 0.1% entry tolerance and a 15-minute trigger interval; an empty openQuantity opens nothing.
func anAutoOrder(target string, openQuantity string, stopLoss string, takeProfit string) autoorder.ContractAutoOrder {
	entryFillDeadline := autoOrderRoundRanAt.Add(15 * time.Minute)
	order := autoorder.ContractAutoOrder{
		ID: autoOrderID, StrategyBotID: autoOrderBotID, OwnerUserID: autoOrderOwnerID, Symbol: "BTCUSDT",
		RoundDueAt: autoOrderRoundRanAt, RunNumber: 52, TargetPosition: target,
		Leverage: decimal.NewFromInt(3), StopLossPercentage: decimal.RequireFromString(stopLoss),
		TakeProfitPercentage: decimal.RequireFromString(takeProfit),
		Status:               string(autoorder.ContractAutoOrderReady), NextAttemptAt: autoOrderRoundRanAt,
		ExpiresAt: autoOrderRoundRanAt.Add(2 * time.Minute), CreatedAt: autoOrderRoundRanAt,
		ReferencePrice:                   decimal.NewNullDecimal(decimal.NewFromInt(85000)),
		EntrySlippageTolerancePercentage: decimal.RequireFromString("0.1"),
		EntryFillDeadline:                &entryFillDeadline,
	}
	if openQuantity != "" {
		order.OpenQuantity = decimal.NewNullDecimal(decimal.RequireFromString(openQuantity))
	}

	return order
}

func (underTest autoOrderExecutionUnderTest) queues(order autoorder.ContractAutoOrder) {
	*underTest.queue = append(*underTest.queue, order)
}

// botHolds is the bot's own position before the order runs.
func (underTest autoOrderExecutionUnderTest) botHolds(direction string, quantity string, stopLossID string, takeProfitID string) {
	underTest.bot.WatchedSymbols[0].AutoOrderPositionDirection = direction
	underTest.bot.WatchedSymbols[0].AutoOrderPositionQuantity = decimal.RequireFromString(quantity)
	underTest.bot.WatchedSymbols[0].AutoOrderStopLossClientID = stopLossID
	underTest.bot.WatchedSymbols[0].AutoOrderTakeProfitClientID = takeProfitID
}

func (underTest autoOrderExecutionUnderTest) execute(t *testing.T) {
	_, executeError := underTest.executionApplication.ExecuteDueAutoOrders(t.Context())

	require.NoError(t, executeError)
}

func (underTest autoOrderExecutionUnderTest) lastSaved(t *testing.T) autoorder.ContractAutoOrder {
	require.NotEmpty(t, *underTest.saved)

	return (*underTest.saved)[len(*underTest.saved)-1]
}

func (underTest autoOrderExecutionUnderTest) lastPosition(t *testing.T) autoorder.AutoOrderPositionVo {
	require.NotEmpty(t, *underTest.positions)

	return (*underTest.positions)[len(*underTest.positions)-1]
}

func (underTest autoOrderExecutionUnderTest) onlyMessage(t *testing.T) pendingmessage.PendingMessage {
	require.Len(t, *underTest.messages, 1)

	return (*underTest.messages)[0]
}

func (underTest autoOrderExecutionUnderTest) venueHasNo(clientOrderID string) {
	underTest.contractOrderProxy.EXPECT().FindMarketOrder(gomock.Any(), theCredential, "BTCUSDT", clientOrderID).
		Return(autoorder.ContractOrderFillVo{}, autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureNotFound})
}

func (underTest autoOrderExecutionUnderTest) entryIsNotAtTheVenue() {
	underTest.contractOrderProxy.EXPECT().FindOrder(gomock.Any(), theCredential, "BTCUSDT", openClientOrderID).
		Return(autoorder.ContractOrderStateVo{}, autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureNotFound})
}

// entryLimitFor is the limit a 0.1% tolerance puts on a reference of 85000: 85085 to buy, 84915 to sell.
func entryLimitFor(side autoorder.ContractOrderSideVo) string {
	if side == autoorder.ContractOrderSideSell {
		return "84915"
	}

	return "85085"
}

// entryOrderStands checks the entry order sent and answers with the order as the venue holds it.
func (underTest autoOrderExecutionUnderTest) entryOrderStands(
	t *testing.T, side autoorder.ContractOrderSideVo, quantity string, state autoorder.ContractOrderStateVo,
) *gomock.Call {
	return underTest.contractOrderProxy.EXPECT().PlaceLimitOrder(gomock.Any(), theCredential, gomock.Any()).
		DoAndReturn(func(_ context.Context, _ binancetradingkey.TradingKeyCredentialVo, order autoorder.ContractLimitOrderVo) (autoorder.ContractOrderStateVo, autoorder.ContractOrderCallVo) {
			assert.Equal(t, "BTCUSDT", order.Symbol)
			assert.Equal(t, side, order.Side)
			assert.True(t, order.Quantity.Equal(decimal.RequireFromString(quantity)), "數量 %s", order.Quantity)
			assert.True(t, order.Price.Equal(decimal.RequireFromString(entryLimitFor(side))), "限價 %s", order.Price)
			assert.Equal(t, openClientOrderID, order.ClientOrderID)

			return state, autoorder.ContractOrderCallVo{}
		})
}

// entryOrderFills is an entry order the venue fills at once.
func (underTest autoOrderExecutionUnderTest) entryOrderFills(
	t *testing.T, side autoorder.ContractOrderSideVo, quantity string, filledQuantity string, averagePrice string,
) *gomock.Call {
	return underTest.entryOrderStands(t, side, quantity, autoorder.ContractOrderStateVo{
		ExchangeOrderID: "9001", Progress: autoorder.ContractOrderFilled,
		ExecutedQuantity: decimal.RequireFromString(filledQuantity), AveragePrice: decimal.RequireFromString(averagePrice),
	})
}

func (underTest autoOrderExecutionUnderTest) entryOrderAnswers(call autoorder.ContractOrderCallVo) {
	underTest.contractOrderProxy.EXPECT().PlaceLimitOrder(gomock.Any(), theCredential, gomock.Any()).
		Return(autoorder.ContractOrderStateVo{}, call)
}

func (underTest autoOrderExecutionUnderTest) accountIsOneWay() {
	underTest.contractOrderProxy.EXPECT().ReadPositionMode(gomock.Any(), theCredential).
		Return(false, autoorder.ContractOrderCallVo{})
}

func (underTest autoOrderExecutionUnderTest) leverageIsSet() {
	underTest.contractOrderProxy.EXPECT().PrepareIsolatedLeverage(gomock.Any(), theCredential, "BTCUSDT", 3).
		Return(autoorder.ContractOrderCallVo{})
}

// marketOrderFills checks the order sent and answers that it filled this much at this price.
func (underTest autoOrderExecutionUnderTest) marketOrderFills(
	t *testing.T, side autoorder.ContractOrderSideVo, quantity string, reduceOnly bool, clientOrderID string,
	filledQuantity string, averagePrice string,
) *gomock.Call {
	return underTest.contractOrderProxy.EXPECT().PlaceMarketOrder(gomock.Any(), theCredential, gomock.Any()).
		DoAndReturn(func(_ context.Context, _ binancetradingkey.TradingKeyCredentialVo, order autoorder.ContractMarketOrderVo) (autoorder.ContractOrderFillVo, autoorder.ContractOrderCallVo) {
			assert.Equal(t, "BTCUSDT", order.Symbol)
			assert.Equal(t, side, order.Side)
			assert.True(t, order.Quantity.Equal(decimal.RequireFromString(quantity)), "數量 %s", order.Quantity)
			assert.Equal(t, reduceOnly, order.ReduceOnly)
			assert.Equal(t, clientOrderID, order.ClientOrderID)

			return autoorder.ContractOrderFillVo{
				ExecutedQuantity: decimal.RequireFromString(filledQuantity),
				AveragePrice:     decimal.RequireFromString(averagePrice),
			}, autoorder.ContractOrderCallVo{}
		})
}

func (underTest autoOrderExecutionUnderTest) marketOrderAnswers(call autoorder.ContractOrderCallVo) {
	underTest.contractOrderProxy.EXPECT().PlaceMarketOrder(gomock.Any(), theCredential, gomock.Any()).
		Return(autoorder.ContractOrderFillVo{}, call)
}

// protectiveOrderAnswers checks the protective order sent and gives the venue's answer.
func (underTest autoOrderExecutionUnderTest) protectiveOrderAnswers(
	t *testing.T, kind autoorder.ContractProtectiveOrderKindVo, side autoorder.ContractOrderSideVo, triggerPrice string,
	quantity string, clientOrderID string, call autoorder.ContractOrderCallVo,
) {
	underTest.contractOrderProxy.EXPECT().FindProtectiveOrder(gomock.Any(), theCredential, "BTCUSDT", clientOrderID).
		Return(autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureNotFound})
	underTest.contractOrderProxy.EXPECT().PlaceProtectiveOrder(gomock.Any(), theCredential, gomock.Any()).
		DoAndReturn(func(_ context.Context, _ binancetradingkey.TradingKeyCredentialVo, order autoorder.ContractProtectiveOrderVo) autoorder.ContractOrderCallVo {
			assert.Equal(t, kind, order.Kind)
			assert.Equal(t, side, order.Side)
			assert.True(t, order.TriggerPrice.Equal(decimal.RequireFromString(triggerPrice)), "觸發價 %s", order.TriggerPrice)
			assert.True(t, order.Quantity.Equal(decimal.RequireFromString(quantity)))
			assert.Equal(t, clientOrderID, order.ClientOrderID)

			return call
		})
}

func (underTest autoOrderExecutionUnderTest) protectiveOrdersAreTakenDown(clientOrderIDs ...string) []any {
	cancels := []any{}
	for _, clientOrderID := range clientOrderIDs {
		cancels = append(cancels, underTest.contractOrderProxy.EXPECT().
			CancelProtectiveOrder(gomock.Any(), theCredential, "BTCUSDT", clientOrderID).
			Return(autoorder.ContractOrderCallVo{}))
	}

	return cancels
}

func (underTest autoOrderExecutionUnderTest) venueHolds(longQuantity string, shortQuantity string) {
	underTest.contractOrderProxy.EXPECT().ReadPosition(gomock.Any(), theCredential, "BTCUSDT").
		Return(autoorder.ContractExchangePositionVo{
			LongQuantity: decimal.RequireFromString(longQuantity), ShortQuantity: decimal.RequireFromString(shortQuantity),
		}, autoorder.ContractOrderCallVo{})
}

func assertFigure(t *testing.T, expected string, figure decimal.NullDecimal) {
	t.Helper()
	require.True(t, figure.Valid, "expected %s, got nothing", expected)
	assert.True(t, figure.Decimal.Equal(decimal.RequireFromString(expected)), "expected %s, got %s", expected, figure.Decimal)
}

func TestAnAutoOrderOpensALongAndGuardsItFromTheFill(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("long", "0.002", "1.5", "3"))
	underTest.entryIsNotAtTheVenue()
	underTest.accountIsOneWay()
	underTest.leverageIsSet()
	underTest.entryOrderFills(t, autoorder.ContractOrderSideBuy, "0.002", "0.002", "85000")
	underTest.protectiveOrderAnswers(t, autoorder.ContractProtectiveOrderStopLoss, autoorder.ContractOrderSideSell,
		"83725.0", "0.002", stopLossClientID, autoorder.ContractOrderCallVo{})
	underTest.protectiveOrderAnswers(t, autoorder.ContractProtectiveOrderTakeProfit, autoorder.ContractOrderSideSell,
		"87550.0", "0.002", takeProfitClientID, autoorder.ContractOrderCallVo{})

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderFilled), settled.Outcome)
	assert.Equal(t, string(autoorder.ContractAutoOrderSettled), settled.Status)
	assertFigure(t, "83725", settled.StopLossPrice)
	assertFigure(t, "87550", settled.TakeProfitPrice)
	assert.False(t, settled.ProtectionMissing)
	botPosition := underTest.lastPosition(t)
	assert.Equal(t, position.TargetPositionLong, botPosition.Direction)
	assert.True(t, botPosition.Quantity.Equal(decimal.RequireFromString("0.002")))
	assert.Equal(t, stopLossClientID, botPosition.StopLossClientID)
	assert.Equal(t, takeProfitClientID, botPosition.TakeProfitClientID)

	message := underTest.onlyMessage(t)
	assert.Equal(t, string(pendingmessage.PendingMessageAutoOrder), message.Kind)
	assert.Equal(t, autoOrderOwnerID, message.RecipientUserID)
	assert.Nil(t, message.RoundDueAt)
	assert.Contains(t, message.Text, "做多")
	assert.Contains(t, message.Text, "0.002 @ 85000")
	assert.Contains(t, message.Text, "止損 83725")
	assert.Contains(t, message.Text, "止盈 87550")
}

func TestAnAutoOrderWhoseSendGotNoClearAnswerWaitsToAskAgain(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("long", "0.002", "1.5", "3"))
	underTest.entryIsNotAtTheVenue()
	underTest.accountIsOneWay()
	underTest.leverageIsSet()
	underTest.entryOrderAnswers(autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureUncertain})

	underTest.execute(t)

	waiting := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderReady), waiting.Status)
	assert.Equal(t, 1, waiting.AttemptCount)
	assert.Equal(t, autoOrderRoundRanAt.Add(15*time.Second), waiting.NextAttemptAt)
	assert.Empty(t, waiting.Outcome)
	assert.Empty(t, *underTest.positions)
	assert.Empty(t, *underTest.messages)
}

func TestAnAutoOrderTheVenueAlreadyFilledIsNotSentAgain(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	retried := anAutoOrder("long", "0.002", "0", "0")
	retried.AttemptCount = 1
	underTest.queues(retried)
	underTest.contractOrderProxy.EXPECT().FindOrder(gomock.Any(), theCredential, "BTCUSDT", openClientOrderID).
		Return(autoorder.ContractOrderStateVo{
			Progress: autoorder.ContractOrderFilled, ExecutedQuantity: decimal.RequireFromString("0.002"),
			AveragePrice: decimal.NewFromInt(85000),
		}, autoorder.ContractOrderCallVo{})
	// No PlaceMarketOrder expectation: sending it again fails the test.

	underTest.execute(t)

	botPosition := underTest.lastPosition(t)
	assert.Equal(t, position.TargetPositionLong, botPosition.Direction)
	assert.True(t, botPosition.Quantity.Equal(decimal.RequireFromString("0.002")))
	assert.Equal(t, string(autoorder.ContractAutoOrderFilled), underTest.lastSaved(t).Outcome)
}

func TestAnAutoOrderTheVenueNeverReceivedIsSentAgainUnderTheSameID(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	retried := anAutoOrder("long", "0.002", "0", "0")
	retried.AttemptCount = 1
	underTest.queues(retried)
	underTest.entryIsNotAtTheVenue()
	underTest.accountIsOneWay()
	underTest.leverageIsSet()
	underTest.entryOrderFills(t, autoorder.ContractOrderSideBuy, "0.002", "0.002", "85000")

	underTest.execute(t)

	assert.Equal(t, string(autoorder.ContractAutoOrderFilled), underTest.lastSaved(t).Outcome)
}

func TestAnAutoOrderWithNothingToOpenSendsNothing(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	planless := anAutoOrder("long", "", "0", "0")
	planless.NoOpenReason = "沒有部位規劃，不下單"
	underTest.queues(planless)

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderNotPlaced), settled.Outcome)
	assert.Equal(t, "沒有部位規劃，不下單", settled.Reason)
}

func TestAnAutoOrderRefusedForLackOfBalanceKeepsAutoOrderOn(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("long", "0.002", "0", "0"))
	underTest.entryIsNotAtTheVenue()
	underTest.accountIsOneWay()
	underTest.leverageIsSet()
	underTest.entryOrderAnswers(autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureInsufficientBalance})

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderNotPlaced), settled.Outcome)
	assert.Equal(t, "餘額不足", settled.Reason)
	assert.Empty(t, *underTest.switchedOff)
}

func TestAnAutoOrderClosesOnlyWhatTheBotOpened(t *testing.T) {
	testCases := []struct {
		name             string
		botQuantity      string
		venueLong        string
		expectedQuantity string
	}{
		{name: "使用者自己另有多倉", botQuantity: "0.002", venueLong: "0.012", expectedQuantity: "0.002"},
		{name: "幣安上只剩一部分", botQuantity: "0.01", venueLong: "0.006", expectedQuantity: "0.006"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newAutoOrderExecutionUnderTest(t)
			underTest.queues(anAutoOrder("flat", "", "0", "0"))
			underTest.botHolds("long", testCase.botQuantity, earlierStopLossID, earlierTakeProfitID)
			underTest.venueHasNo(closeClientOrderID)
			underTest.accountIsOneWay()
			underTest.venueHolds(testCase.venueLong, "0")
			closing := underTest.marketOrderFills(t, autoorder.ContractOrderSideSell, testCase.expectedQuantity, true,
				closeClientOrderID, testCase.expectedQuantity, "84000")
			cancels := underTest.protectiveOrdersAreTakenDown(earlierStopLossID, earlierTakeProfitID)
			// The guards come down only once the position is gone, so a close that never happens leaves it guarded.
			gomock.InOrder(append([]any{closing}, cancels...)...)

			underTest.execute(t)

			settled := underTest.lastSaved(t)
			assert.Equal(t, string(autoorder.ContractAutoOrderFilled), settled.Outcome)
			botPosition := underTest.lastPosition(t)
			assert.Empty(t, botPosition.Direction)
			assert.True(t, botPosition.Quantity.IsZero())
			assert.Contains(t, underTest.onlyMessage(t).Text, "平多")
		})
	}
}

func TestAnAutoOrderWithNothingOfItsOwnToCloseSendsNothing(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("flat", "", "0", "0"))

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderNotPlaced), settled.Outcome)
	assert.Equal(t, "沒有自動開出的倉位，不需要平倉", settled.Reason)
}

func TestAnAutoOrderNeverAddsToWhatTheBotAlreadyHolds(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("long", "0.002", "0", "0"))
	underTest.botHolds("long", "0.002", "", "")

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderNotPlaced), settled.Outcome)
	assert.Equal(t, "已經持有多倉，不加倉", settled.Reason)
}

func TestAnAutoOrderOpensAShortWithItsExitsSwapped(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("short", "0.002", "1.5", "3"))
	underTest.entryIsNotAtTheVenue()
	underTest.accountIsOneWay()
	underTest.leverageIsSet()
	underTest.entryOrderFills(t, autoorder.ContractOrderSideSell, "0.002", "0.002", "85000")
	underTest.protectiveOrderAnswers(t, autoorder.ContractProtectiveOrderStopLoss, autoorder.ContractOrderSideBuy,
		"86275.0", "0.002", stopLossClientID, autoorder.ContractOrderCallVo{})
	underTest.protectiveOrderAnswers(t, autoorder.ContractProtectiveOrderTakeProfit, autoorder.ContractOrderSideBuy,
		"82450.0", "0.002", takeProfitClientID, autoorder.ContractOrderCallVo{})

	underTest.execute(t)

	assert.Equal(t, position.TargetPositionShort, underTest.lastPosition(t).Direction)
	assert.Contains(t, underTest.onlyMessage(t).Text, "做空")
}

func TestAnAutoOrderClosesAShortByBuyingBack(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("flat", "", "0", "0"))
	underTest.botHolds("short", "0.002", earlierStopLossID, earlierTakeProfitID)
	underTest.venueHasNo(closeClientOrderID)
	underTest.accountIsOneWay()
	underTest.venueHolds("0", "0.002")
	closing := underTest.marketOrderFills(t, autoorder.ContractOrderSideBuy, "0.002", true, closeClientOrderID, "0.002", "84000")
	cancels := underTest.protectiveOrdersAreTakenDown(earlierStopLossID, earlierTakeProfitID)
	gomock.InOrder(append([]any{closing}, cancels...)...)

	underTest.execute(t)

	assert.Empty(t, underTest.lastPosition(t).Direction)
	assert.Contains(t, underTest.onlyMessage(t).Text, "平空")
}

func TestAnAutoOrderReversesByClosingThenOpening(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("short", "0.003", "0", "0"))
	underTest.botHolds("long", "0.002", "", "")
	underTest.venueHasNo(closeClientOrderID)
	underTest.accountIsOneWay()
	underTest.venueHolds("0.002", "0")
	closing := underTest.marketOrderFills(t, autoorder.ContractOrderSideSell, "0.002", true, closeClientOrderID, "0.002", "84000")
	underTest.entryIsNotAtTheVenue()
	underTest.leverageIsSet()
	opening := underTest.entryOrderFills(t, autoorder.ContractOrderSideSell, "0.003", "0.003", "84000")
	gomock.InOrder(closing, opening)

	underTest.execute(t)

	botPosition := underTest.lastPosition(t)
	assert.Equal(t, position.TargetPositionShort, botPosition.Direction)
	assert.True(t, botPosition.Quantity.Equal(decimal.RequireFromString("0.003")))
	assert.Equal(t, string(autoorder.ContractAutoOrderFilled), underTest.lastSaved(t).Outcome)
	assert.Contains(t, underTest.onlyMessage(t).Text, "反手做空")
}

func TestAReverseWhoseOpenIsRefusedSaysItClosedButDidNotOpen(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("short", "0.003", "0", "0"))
	underTest.botHolds("long", "0.002", "", "")
	underTest.venueHasNo(closeClientOrderID)
	underTest.accountIsOneWay()
	underTest.venueHolds("0.002", "0")
	underTest.marketOrderFills(t, autoorder.ContractOrderSideSell, "0.002", true, closeClientOrderID, "0.002", "84000")
	underTest.entryIsNotAtTheVenue()
	underTest.leverageIsSet()
	underTest.entryOrderAnswers(autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureInsufficientBalance})

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderPartiallyDone), settled.Outcome)
	assert.Equal(t, "已平倉，但做空沒開成：餘額不足", settled.Reason)
	assert.Empty(t, underTest.lastPosition(t).Direction)
}

func TestAnAutoOrderFindingThePositionGoneSendsNoClose(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("flat", "", "0", "0"))
	underTest.botHolds("long", "0.002", earlierStopLossID, earlierTakeProfitID)
	underTest.venueHasNo(closeClientOrderID)
	underTest.accountIsOneWay()
	underTest.venueHolds("0", "0")
	underTest.protectiveOrdersAreTakenDown(earlierStopLossID, earlierTakeProfitID)

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderNotPlaced), settled.Outcome)
	assert.Equal(t, "幣安上已沒有這筆倉位（可能已觸發止損或止盈）", settled.Reason)
	assert.Empty(t, underTest.lastPosition(t).Direction)
}

func TestAStopTheVenueRefusesLeavesThePositionAndSaysSoLoudly(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("long", "0.002", "1.5", "3"))
	underTest.entryIsNotAtTheVenue()
	underTest.accountIsOneWay()
	underTest.leverageIsSet()
	underTest.entryOrderFills(t, autoorder.ContractOrderSideBuy, "0.002", "0.002", "85000")
	underTest.protectiveOrderAnswers(t, autoorder.ContractProtectiveOrderStopLoss, autoorder.ContractOrderSideSell,
		"83725.0", "0.002", stopLossClientID,
		autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureVenueRefused, ExchangeMessage: "Order would immediately trigger."})
	underTest.protectiveOrderAnswers(t, autoorder.ContractProtectiveOrderTakeProfit, autoorder.ContractOrderSideSell,
		"87550.0", "0.002", takeProfitClientID, autoorder.ContractOrderCallVo{})

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderFilled), settled.Outcome)
	assert.True(t, settled.ProtectionMissing)
	assert.Equal(t, position.TargetPositionLong, underTest.lastPosition(t).Direction)
	assert.True(t, strings.HasPrefix(underTest.onlyMessage(t).Text, "⚠️ 止損沒有掛上，請立刻到幣安自己處理"),
		underTest.onlyMessage(t).Text)
}

func TestAnAutoOrderWithoutExitDistancesPlacesNoProtection(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("long", "0.002", "0", "0"))
	underTest.entryIsNotAtTheVenue()
	underTest.accountIsOneWay()
	underTest.leverageIsSet()
	underTest.entryOrderFills(t, autoorder.ContractOrderSideBuy, "0.002", "0.002", "85000")

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderFilled), settled.Outcome)
	assert.False(t, settled.StopLossPrice.Valid)
	assert.False(t, settled.TakeProfitPrice.Valid)
}

func TestAnAutoOrderTheAccountSettingsRefuseKeepsAutoOrderOn(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("long", "0.002", "0", "0"))
	underTest.entryIsNotAtTheVenue()
	underTest.accountIsOneWay()
	underTest.contractOrderProxy.EXPECT().PrepareIsolatedLeverage(gomock.Any(), theCredential, "BTCUSDT", 3).
		Return(autoorder.ContractOrderCallVo{
			Failure: autoorder.ContractOrderFailureAccountSettingRefused, ExchangeMessage: "Margin type cannot be changed if there exists position.",
		})

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderNotPlaced), settled.Outcome)
	assert.True(t, strings.HasPrefix(settled.Reason, "幣安帳戶設定不符"), settled.Reason)
	assert.Empty(t, *underTest.switchedOff)
}

func TestAnAutoOrderOnAHedgeModeAccountSendsNothing(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("long", "0.002", "0", "0"))
	underTest.entryIsNotAtTheVenue()
	underTest.contractOrderProxy.EXPECT().ReadPositionMode(gomock.Any(), theCredential).
		Return(true, autoorder.ContractOrderCallVo{})

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderNotPlaced), settled.Outcome)
	assert.Equal(t, "請先在幣安把持倉模式改成單向持倉", settled.Reason)
}

func TestAnAutoOrderAnotherReplicaTookIsLeftAlone(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("long", "0.002", "0", "0"))
	*underTest.claimed = false

	underTest.execute(t)

	assert.Empty(t, *underTest.saved)
}

func TestAnAutoOrderNotSentByItsDeadlineIsGivenUp(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("long", "0.002", "0", "0"))
	*underTest.now = autoOrderRoundRanAt.Add(2 * time.Minute)
	underTest.entryIsNotAtTheVenue()

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderAbandoned), settled.Outcome)
	assert.Equal(t, "訊號已經過時，沒有下單", settled.Reason)
}

func TestAnAutoOrderThatCannotReachTheVenueWaitsWithinItsDeadline(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("long", "0.002", "0", "0"))
	*underTest.now = autoOrderRoundRanAt.Add(time.Minute)
	underTest.contractOrderProxy.EXPECT().FindOrder(gomock.Any(), theCredential, "BTCUSDT", openClientOrderID).
		Return(autoorder.ContractOrderStateVo{}, autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureUncertain})

	underTest.execute(t)

	waiting := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderReady), waiting.Status)
	assert.Equal(t, autoOrderRoundRanAt.Add(time.Minute+5*time.Second), waiting.NextAttemptAt)
}

func TestAKeyTheVenueRejectsSwitchesOffEveryAutoOrder(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("long", "0.002", "0", "0"))
	underTest.entryIsNotAtTheVenue()
	underTest.accountIsOneWay()
	underTest.leverageIsSet()
	underTest.entryOrderAnswers(autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureKeyRejected})
	underTest.verificationProxy.EXPECT().VerifyTradingKey(gomock.Any(), theCredential).
		Return(binancetradingkey.TradingKeyVerificationVo{FailureReason: binancetradingkey.TradingKeyVerificationFailureKeyRejected}, nil)

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderNotPlaced), settled.Outcome)
	assert.Equal(t, "幣安不接受你的交易金鑰，已關掉你所有機器人的自動下單，請重存金鑰", settled.Reason)
	require.Len(t, *underTest.switchedOff, 1)
	assert.Empty(t, (*underTest.switchedOff)[0])
}

func TestAKeyWithoutContractTradingSwitchesOffOnlyContractBots(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("long", "0.002", "0", "0"))
	underTest.entryIsNotAtTheVenue()
	underTest.accountIsOneWay()
	underTest.leverageIsSet()
	underTest.entryOrderAnswers(autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureKeyRejected})
	underTest.verificationProxy.EXPECT().VerifyTradingKey(gomock.Any(), theCredential).
		Return(binancetradingkey.TradingKeyVerificationVo{SpotTradingEnabled: true}, nil)

	underTest.execute(t)

	require.Len(t, *underTest.switchedOff, 1)
	assert.Equal(t, []string{string(market.MarketDataKindContractKCandle)}, (*underTest.switchedOff)[0])
}

func TestARejectionAGoodKeyContradictsSwitchesNothingOff(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anAutoOrder("long", "0.002", "0", "0"))
	underTest.entryIsNotAtTheVenue()
	underTest.accountIsOneWay()
	underTest.leverageIsSet()
	underTest.entryOrderAnswers(autoorder.ContractOrderCallVo{
		Failure: autoorder.ContractOrderFailureKeyRejected, ExchangeMessage: "Invalid API-key, IP, or permissions for action."})
	underTest.verificationProxy.EXPECT().VerifyTradingKey(gomock.Any(), theCredential).
		Return(binancetradingkey.TradingKeyVerificationVo{SpotTradingEnabled: true, ContractTradingEnabled: true}, nil)

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderNotPlaced), settled.Outcome)
	assert.Equal(t, "幣安拒絕：Invalid API-key, IP, or permissions for action.", settled.Reason)
	assert.Empty(t, *underTest.switchedOff)
}

func TestAnAutoOrderSendsNothingOnceTheBrakeIsPulled(t *testing.T) {
	testCases := []struct {
		name           string
		pullTheBrake   func(bot *entities.StrategyBot)
		expectedReason string
	}{
		{name: "自動下單已關", pullTheBrake: func(bot *entities.StrategyBot) { bot.AutoOrderEnabled = false },
			expectedReason: "自動下單已關閉，沒有下單"},
		{name: "機器人已停止", pullTheBrake: func(bot *entities.StrategyBot) { bot.RunState = string(vo.StrategyBotStopped) },
			expectedReason: "機器人已停止，沒有下單"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newAutoOrderExecutionUnderTest(t)
			underTest.queues(anAutoOrder("long", "0.002", "0", "0"))
			testCase.pullTheBrake(underTest.bot)
			underTest.entryIsNotAtTheVenue()

			underTest.execute(t)

			settled := underTest.lastSaved(t)
			assert.Equal(t, string(autoorder.ContractAutoOrderAbandoned), settled.Outcome)
			assert.Equal(t, testCase.expectedReason, settled.Reason)
		})
	}
}

// anOpenedOrder has its open done a minute after its round and still owes its stop.
func anOpenedOrder() autoorder.ContractAutoOrder {
	opened := anAutoOrder("long", "0.002", "1.5", "0")
	openedAt := autoOrderRoundRanAt.Add(time.Minute)
	opened.OpenDone = true
	opened.OpenedAt = &openedAt
	opened.OpenedQuantity = decimal.NewNullDecimal(decimal.RequireFromString("0.002"))
	opened.OpenAveragePrice = decimal.NewNullDecimal(decimal.NewFromInt(85000))
	opened.StopLossPrice = decimal.NewNullDecimal(decimal.NewFromInt(83725))

	return opened
}

func TestAProtectiveOrderWithNoClearAnswerIsTriedAgainForAWhile(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anOpenedOrder())
	underTest.botHolds("long", "0.002", "", "")
	*underTest.now = autoOrderRoundRanAt.Add(2 * time.Minute)
	underTest.protectiveOrderAnswers(t, autoorder.ContractProtectiveOrderStopLoss, autoorder.ContractOrderSideSell,
		"83725", "0.002", stopLossClientID, autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureUncertain})

	underTest.execute(t)

	waiting := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderReady), waiting.Status)
	assert.Empty(t, *underTest.messages)
}

func TestAProtectiveOrderStillStuckAfterAWhileIsHandedToTheOwner(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anOpenedOrder())
	underTest.botHolds("long", "0.002", "", "")
	*underTest.now = autoOrderRoundRanAt.Add(6 * time.Minute)
	underTest.protectiveOrderAnswers(t, autoorder.ContractProtectiveOrderStopLoss, autoorder.ContractOrderSideSell,
		"83725", "0.002", stopLossClientID, autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureUncertain})

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderFilled), settled.Outcome)
	assert.True(t, settled.ProtectionMissing)
	// The venue may have taken it after all; the bot's next close must still take it down.
	assert.Equal(t, stopLossClientID, underTest.lastPosition(t).StopLossClientID)
}

func TestAProtectiveOrderTheVenueRefusedIsNotTakenDownLater(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.queues(anOpenedOrder())
	underTest.botHolds("long", "0.002", "", "")
	underTest.protectiveOrderAnswers(t, autoorder.ContractProtectiveOrderStopLoss, autoorder.ContractOrderSideSell,
		"83725", "0.002", stopLossClientID, autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureVenueRefused})

	underTest.execute(t)

	assert.True(t, underTest.lastSaved(t).ProtectionMissing)
	assert.Empty(t, underTest.lastPosition(t).StopLossClientID)
}

func TestAFractionalLeverageIsNeverSentToTheVenue(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	fractional := anAutoOrder("long", "0.002", "0", "0")
	fractional.Leverage = decimal.RequireFromString("2.5")
	underTest.queues(fractional)

	underTest.execute(t)

	settled := underTest.lastSaved(t)
	assert.Equal(t, string(autoorder.ContractAutoOrderNotPlaced), settled.Outcome)
	assert.Equal(t, "交易所不收這一筆：幣安只接受整數槓桿", settled.Reason)
}

// Another symbol's position is none of this order's business: opening BTC while ETH holds a long neither closes ETH nor adds to it.
func TestAnAutoOrderActsOnlyOnItsOwnSymbolsPosition(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.bot.WatchedSymbols = []entities.StrategyBotWatchedSymbol{
		{Symbol: "ETHUSDT", AutoOrderPositionDirection: "long", AutoOrderPositionQuantity: decimal.RequireFromString("0.5"),
			AutoOrderStopLossClientID: earlierStopLossID, AutoOrderTakeProfitClientID: earlierTakeProfitID},
		{Symbol: "BTCUSDT"},
	}
	underTest.queues(anAutoOrder("long", "0.002", "1.5", "3"))
	underTest.entryIsNotAtTheVenue()
	underTest.accountIsOneWay()
	underTest.leverageIsSet()
	underTest.entryOrderFills(t, autoorder.ContractOrderSideBuy, "0.002", "0.002", "85000")
	underTest.protectiveOrderAnswers(t, autoorder.ContractProtectiveOrderStopLoss, autoorder.ContractOrderSideSell,
		"83725.0", "0.002", stopLossClientID, autoorder.ContractOrderCallVo{})
	underTest.protectiveOrderAnswers(t, autoorder.ContractProtectiveOrderTakeProfit, autoorder.ContractOrderSideSell,
		"87550.0", "0.002", takeProfitClientID, autoorder.ContractOrderCallVo{})

	underTest.execute(t)

	botPosition := underTest.lastPosition(t)
	assert.Equal(t, position.TargetPositionLong, botPosition.Direction)
	assert.True(t, botPosition.Quantity.Equal(decimal.RequireFromString("0.002")))
	assert.Equal(t, stopLossClientID, botPosition.StopLossClientID)
}

// Closing one symbol closes only what the bot opened on that symbol, however large another symbol's position is.
func TestAnAutoOrderClosesOnlyItsOwnSymbolsPosition(t *testing.T) {
	underTest := newAutoOrderExecutionUnderTest(t)
	underTest.bot.WatchedSymbols = []entities.StrategyBotWatchedSymbol{
		{Symbol: "ETHUSDT", AutoOrderPositionDirection: "long", AutoOrderPositionQuantity: decimal.RequireFromString("0.5")},
		{Symbol: "BTCUSDT", AutoOrderPositionDirection: "long", AutoOrderPositionQuantity: decimal.RequireFromString("0.002"),
			AutoOrderStopLossClientID: earlierStopLossID, AutoOrderTakeProfitClientID: earlierTakeProfitID},
	}
	underTest.queues(anAutoOrder("flat", "", "0", "0"))
	underTest.venueHasNo(closeClientOrderID)
	underTest.accountIsOneWay()
	underTest.venueHolds("0.012", "0")
	underTest.marketOrderFills(t, autoorder.ContractOrderSideSell, "0.002", true, closeClientOrderID, "0.002", "84000")
	underTest.protectiveOrdersAreTakenDown(earlierStopLossID, earlierTakeProfitID)

	underTest.execute(t)

	botPosition := underTest.lastPosition(t)
	assert.Empty(t, botPosition.Direction)
	assert.True(t, botPosition.Quantity.IsZero())
}
