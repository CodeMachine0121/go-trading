package strategybot_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/contractkcandletest"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/kcandletest"
	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

var botRunNow = at(9, 15)

// botOrderFlowPreparationAllowance is short so a round that cannot gather its order flow gives up quickly.
const botOrderFlowPreparationAllowance = 50 * time.Millisecond

// botRoundClaimedUntil is the one-minute round ceiling plus the fifteen seconds that booking a round in may take.
var botRoundClaimedUntil = at(9, 16).Add(15 * time.Second)

// insideTransaction marks the context the mocked transaction hands its work, so a write made outside the transaction shows.
type insideTransaction struct{}

func isInsideTransaction(executionContext context.Context) bool {
	marked, isMarked := executionContext.Value(insideTransaction{}).(bool)

	return isMarked && marked
}

// bookedRunNumber is the number the history hands every round booked in these tests.
const bookedRunNumber = 52

// roundMessageQueue collects what rounds queue; when the test ends every expected message must have been queued, in order, and nothing else.
type roundMessageQueue struct {
	mutex                  sync.Mutex
	queued                 []pendingmessage.PendingMessage
	checks                 []func(message string)
	roundMessagesForbidden bool
}

func newRoundMessageQueue(t *testing.T) *roundMessageQueue {
	queue := &roundMessageQueue{}
	t.Cleanup(func() {
		queue.mutex.Lock()
		defer queue.mutex.Unlock()

		if queue.roundMessagesForbidden {
			for _, queued := range queue.queued {
				assert.NotEqual(t, string(pendingmessage.PendingMessageRound), queued.Kind,
					"這一輪不該對市場說話，卻寫了：%s", queued.Text)
			}
			if len(queue.checks) == 0 {
				return
			}
		}

		if !assert.Len(t, queue.queued, len(queue.checks), "queued messages") {
			return
		}
		for index, check := range queue.checks {
			check(queue.queued[index].Text)
		}
	})

	return queue
}

func (queue *roundMessageQueue) add(pendingMessage pendingmessage.PendingMessage) {
	queue.mutex.Lock()
	defer queue.mutex.Unlock()

	queue.queued = append(queue.queued, pendingMessage)
}

type strategyBotRunUnderTest struct {
	strategyBotRoundUseCase                 *strategybot.StrategyBotRoundUseCase
	strategyBotRepository                   *strategybot.MockStrategyBotRepository
	kCandleRepository                       *kcandle.MockKCandleRepository
	kCandleSummaryDayRepository             *kcandle.MockKCandleSummaryDayRepository
	indicatorScriptProxy                    *indicator.MockIndicatorScriptProxy
	strategyScriptRepository                *strategyscript.MockStrategyScriptRepository
	kCandleContractRepository               *contractkcandle.MockKCandleContractRepository
	kCandleContractSummaryDayRepository     *contractkcandle.MockKCandleContractSummaryDayRepository
	contractIndicatorScriptProxy            *indicator.MockContractIndicatorScriptProxy
	contractTradingSymbolRepository         *tradingsymbol.MockContractTradingSymbolRepository
	contractMaintenanceMarginTierRepository *contractmarketdata.MockContractMaintenanceMarginTierRepository
	contractFundingRateSettlementRepository *contractmarketdata.MockContractFundingRateSettlementRepository
	// queue is what the rounds queued to say, checked against expectQueuedMessage when the test ends.
	queue *roundMessageQueue
	// appendFailure and enqueueFailure make booking a round in fail at that write.
	appendFailure  *error
	enqueueFailure *error
	// bookedOnACancelledContext is set when a round is booked on a context already cancelled.
	bookedOnACancelledContext *bool
	// claimHeldElsewhere makes a hand-pressed round find another replica already running the bot.
	claimHeldElsewhere *bool
	claimFailure       *error
	// releasedClaims lists every bot whose round claim this replica freed.
	releasedClaims *[]uint
	// Held by pointer so a test can edit the rules and the next round sees the change.
	tradingStrategy        *tradingstrategy.TradingStrategy
	tradeHistoryProxy      *contractorderflow.MockContractTradeHistoryProxy
	tradingStrategyFailure *error
	// Captured by the fixture's own AnyTimes expectation, since gomock would match it before any later one a test adds.
	appendedRunRecords *[]strategybot.StrategyBotRunRecordWriteDto
	// publishedStrategyScriptIDs are on the marketplace; everything else reads as unpublished.
	publishedStrategyScriptIDs map[uint]bool
	// queuedAutoOrders are every auto order rounds queued, in order; autoOrderEnqueueFailure makes queuing one fail.
	queuedAutoOrders        *[]autoorder.ContractAutoOrder
	autoOrderEnqueueFailure *error
	t                       *testing.T
}

// newStrategyBotRunUnderTest wires the real services a round goes through, mocking only storage, script execution and the carrier.
func newStrategyBotRunUnderTest(t *testing.T) strategyBotRunUnderTest {
	controller := gomock.NewController(t)

	strategyBotRepository := strategybot.NewMockStrategyBotRepository(t)
	// 歷史寫入與這些測試無關，一律放行。
	strategyBotRunRecordRepository := strategybot.NewMockStrategyBotRunRecordRepository(t)
	appendedRunRecords := []strategybot.StrategyBotRunRecordWriteDto{}
	appendFailure := error(nil)
	enqueueFailure := error(nil)
	strategyBotRunRecordRepository.EXPECT().
		Append(mock.Anything, mock.Anything).
		RunAndReturn(func(executionContext context.Context, writeDto strategybot.StrategyBotRunRecordWriteDto) (int, error) {
			assert.True(t, isInsideTransaction(executionContext), "a round's history is written outside its transaction")
			if appendFailure != nil {
				return 0, appendFailure
			}
			appendedRunRecords = append(appendedRunRecords, writeDto)

			return bookedRunNumber, nil
		}).Maybe()
	kCandleRepository := kcandle.NewMockKCandleRepository(t)
	kCandleSummaryDayRepository := kcandle.NewMockKCandleSummaryDayRepository(t)
	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(t)
	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(t)
	queue := newRoundMessageQueue(t)
	pendingMessageRepository := pendingmessage.NewMockPendingMessageRepository(t)
	pendingMessageRepository.EXPECT().Enqueue(mock.Anything, mock.Anything).
		RunAndReturn(func(executionContext context.Context, pendingMessage pendingmessage.PendingMessage) error {
			assert.True(t, isInsideTransaction(executionContext), "a round's message is queued outside its transaction")
			if enqueueFailure != nil {
				return enqueueFailure
			}
			queue.add(pendingMessage)

			return nil
		}).Maybe()
	// Booking a round in is one transaction; the mock runs it inline, so the real rollback is a storage test.
	transactionRepository := strategybot.NewMockTransactionRepository(t)
	bookedOnACancelledContext := false
	transactionRepository.EXPECT().Atomically(mock.Anything, mock.Anything).
		RunAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
			if executionContext.Err() != nil {
				bookedOnACancelledContext = true
			}

			return work(context.WithValue(executionContext, insideTransaction{}, true))
		}).Maybe()
	// The locked read answers whatever the plain read is set up to answer in each test.
	strategyBotRepository.EXPECT().FindOneLocked(mock.Anything, mock.Anything).
		RunAndReturn(func(executionContext context.Context, id uint) (strategybot.StrategyBot, error) {
			assert.True(t, isInsideTransaction(executionContext), "the bot is locked outside the round's transaction")

			return strategyBotRepository.FindOne(executionContext, id)
		}).Maybe()

	now := func() time.Time { return botRunNow }

	// 讓測試能模擬「別的分身正在跑的時候按下去」。
	claimHeldElsewhere := false
	claimFailure := error(nil)
	strategyBotRepository.EXPECT().
		ClaimOne(mock.Anything, strategyBotID, thisReplicaName, botRunNow, botRoundClaimedUntil).
		RunAndReturn(func(context.Context, uint, string, time.Time, time.Time) (bool, error) {
			if claimFailure != nil {
				return false, claimFailure
			}

			return !claimHeldElsewhere, nil
		}).Maybe()
	// Every round frees its claim when it is booked in, applied or not.
	releasedClaims := []uint{}
	strategyBotRepository.EXPECT().
		ReleaseRoundClaim(mock.Anything, mock.Anything, thisReplicaName).
		RunAndReturn(func(_ context.Context, id uint, _ string) error {
			releasedClaims = append(releasedClaims, id)

			return nil
		}).Maybe()

	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, mock.Anything).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).Maybe()

	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(t)
	publishedStrategyScriptIDs := map[uint]bool{}
	publishedStrategyScriptRepository.EXPECT().FindOne(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, id uint) (strategyscript.PublishedStrategyScript, error) {
			if publishedStrategyScriptIDs[id] {
				return strategyscript.PublishedStrategyScript{StrategyScriptID: id}, nil
			}

			return strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished
		}).Maybe()

	tradingStrategy := aDueTradingStrategy()
	tradingStrategyFailure := error(nil)
	tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(t)
	tradingStrategyRepository.EXPECT().FindOne(mock.Anything, botsTradingStrategyID).
		RunAndReturn(func(_ context.Context, _ uint) (tradingstrategy.TradingStrategy, error) {
			if tradingStrategyFailure != nil {
				return tradingstrategy.TradingStrategy{}, tradingStrategyFailure
			}

			return tradingStrategy, nil
		}).Maybe()

	// 只有合約機器人會讀到；資金費率與持倉統計與這些測試無關。
	kCandleContractRepository := contractkcandle.NewMockKCandleContractRepository(controller)
	kCandleContractSummaryDayRepository := contractkcandle.NewMockKCandleContractSummaryDayRepository(controller)
	contractFundingRateSettlementRepository := contractmarketdata.NewMockContractFundingRateSettlementRepository(controller)
	contractFundingRateSettlementRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, nil).AnyTimes()
	contractFundingRateSettlementRepository.EXPECT().FindLatestBefore(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil).AnyTimes()
	contractPositionStatisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(controller)
	contractPositionStatisticRepository.EXPECT().FindStatisticTimesInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, nil).AnyTimes()
	contractPositionStatisticRepository.EXPECT().FindAtTimes(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, nil).AnyTimes()
	contractIndicatorScriptProxy := indicator.NewMockContractIndicatorScriptProxy(t)
	tradeHistoryProxy := contractorderflow.NewMockContractTradeHistoryProxy(controller)
	contractTradingSymbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(t)
	contractMaintenanceMarginTierRepository := contractmarketdata.NewMockContractMaintenanceMarginTierRepository(controller)
	marketCatalog := market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}})
	queuedAutoOrders := []autoorder.ContractAutoOrder{}
	autoOrderEnqueueFailure := error(nil)
	contractAutoOrderRepository := autoorder.NewMockContractAutoOrderRepository(t)
	contractAutoOrderRepository.EXPECT().Enqueue(mock.Anything, mock.Anything).
		RunAndReturn(func(executionContext context.Context, contractAutoOrder autoorder.ContractAutoOrder) error {
			assert.True(t, isInsideTransaction(executionContext), "an auto order is queued outside its round's transaction")
			if autoOrderEnqueueFailure != nil {
				return autoOrderEnqueueFailure
			}
			queuedAutoOrders = append(queuedAutoOrders, contractAutoOrder)

			return nil
		}).Maybe()
	opaqueIdentifierProxy := user.NewMockOpaqueIdentifierProxy(t)
	opaqueIdentifierProxy.EXPECT().Mint().Return(user.OpaqueIdentifierVo{Value: "round-link-1"}, nil).Maybe()

	return strategyBotRunUnderTest{
		strategyBotRoundUseCase: strategybot.NewStrategyBotRoundUseCase(
			strategybot.NewStrategyBotAccessUseCase(strategyBotRepository, transactionRepository),
			strategybot.NewStrategyBotRoundBookingUseCase(
				strategyBotRepository, strategyBotRunRecordRepository, pendingMessageRepository, contractAutoOrderRepository, transactionRepository, now),
			tradingstrategy.NewTradingStrategyUseCase(tradingStrategyRepository, nil, nil),
			strategyscript.NewStrategyScriptAccessUseCase(strategyScriptRepository, publishedStrategyScriptRepository),
			indicator.NewSpotIndicatorCalculationUseCase(
				kCandleRepository, kCandleSummaryDayRepository, tradingSymbolRepository, indicatorScriptProxy, now,
				marketCatalog, queryMaxResults, nil),
			indicator.NewContractIndicatorCalculationUseCase(
				kCandleContractRepository, kCandleContractSummaryDayRepository, contractFundingRateSettlementRepository,
				contractPositionStatisticRepository, contractIndicatorScriptProxy,
				contractorderflow.NewContractOrderFlowUseCase(tradeHistoryProxy, now, contractorderflow.NewContractOrderFlowMemory(1<<20)),
				now,
				marketCatalog, queryMaxResults, nil),
			kcandle.NewKCandleUseCase(
				kCandleRepository, kCandleSummaryDayRepository, tradingSymbolRepository, tradingSymbolRepository, now, marketCatalog, queryMaxResults, nil),
			contractkcandle.NewKCandleContractUseCase(
				kCandleContractRepository, kCandleContractSummaryDayRepository, contractTradingSymbolRepository, now, marketCatalog, queryMaxResults, nil),
			contractTradingSymbolRepository,
			contractMaintenanceMarginTierRepository,
			contractFundingRateSettlementRepository,
			tradejournal.NewTradeJournalLinkUseCase(
				opaqueIdentifierProxy, nil, nil, "https://app.example.com"),
			now,
			thisReplicaName,
			4,
			time.Minute,
			botOrderFlowPreparationAllowance),
		strategyBotRepository:               strategyBotRepository,
		kCandleRepository:                   kCandleRepository,
		kCandleSummaryDayRepository:         kCandleSummaryDayRepository,
		indicatorScriptProxy:                indicatorScriptProxy,
		queue:                               queue,
		appendFailure:                       &appendFailure,
		bookedOnACancelledContext:           &bookedOnACancelledContext,
		enqueueFailure:                      &enqueueFailure,
		strategyScriptRepository:            strategyScriptRepository,
		kCandleContractRepository:           kCandleContractRepository,
		kCandleContractSummaryDayRepository: kCandleContractSummaryDayRepository,
		contractIndicatorScriptProxy:        contractIndicatorScriptProxy,

		contractTradingSymbolRepository:         contractTradingSymbolRepository,
		contractMaintenanceMarginTierRepository: contractMaintenanceMarginTierRepository,
		contractFundingRateSettlementRepository: contractFundingRateSettlementRepository,
		claimHeldElsewhere:                      &claimHeldElsewhere,
		claimFailure:                            &claimFailure,
		releasedClaims:                          &releasedClaims,
		tradingStrategy:                         &tradingStrategy,
		tradeHistoryProxy:                       tradeHistoryProxy,
		tradingStrategyFailure:                  &tradingStrategyFailure,
		appendedRunRecords:                      &appendedRunRecords,
		t:                                       t,
		publishedStrategyScriptIDs:              publishedStrategyScriptIDs,
		queuedAutoOrders:                        &queuedAutoOrders,
		autoOrderEnqueueFailure:                 &autoOrderEnqueueFailure,
	}
}

// expectNoRoundMessage 只禁止對市場說話的訊息；機器人關於自己停擺的通知仍放行。
func (underTest strategyBotRunUnderTest) expectNoRoundMessage() {
	underTest.queue.roundMessagesForbidden = true
}

// expectQueuedMessage expects the next message the round queues, in order, and checks its text.
func (underTest strategyBotRunUnderTest) expectQueuedMessage(check func(message string)) {
	underTest.queue.checks = append(underTest.queue.checks, check)
}

// queuedMessages are every message rounds queued, in order.
func (underTest strategyBotRunUnderTest) queuedMessages() []pendingmessage.PendingMessage {
	underTest.queue.mutex.Lock()
	defer underTest.queue.mutex.Unlock()

	return append([]pendingmessage.PendingMessage{}, underTest.queue.queued...)
}

func aDueBot(lastSentSignal string) strategybot.StrategyBot {
	return strategybot.StrategyBot{
		ID: strategyBotID, OwnerID: strategyBotOwnerID, Name: "早盤突破",
		WatchedSymbols: []strategybot.StrategyBotWatchedSymbol{
			{StrategyBotID: strategyBotID, Symbol: "BTCUSDT", LastSentSignal: lastSentSignal},
		},
		TradingStrategyID:      botsTradingStrategyID,
		TradingStrategy:        tradingstrategy.TradingStrategy{ID: botsTradingStrategyID, Name: "黃金交叉"},
		TriggerIntervalMinutes: 5,
		RunState:               string(strategybot.StrategyBotRunning),
		// 送出前與寫回前都會以此時刻確認這台機器人沒被別人動過。
		NextRunAt: botRunNow.Add(-time.Minute),
	}
}

// aDueTradingStrategy buys when A and B both say buy and sells when A says sell, on a spot
// account so these tests pin the exact wording of a spot bot's message.
func aDueTradingStrategy() tradingstrategy.TradingStrategy {
	return tradingstrategy.TradingStrategy{
		ID: botsTradingStrategyID, OwnerID: strategyBotOwnerID, Name: "黃金交叉",
		SignalSources: []tradingstrategy.TradingStrategySignalSource{
			{ID: 20, TradingStrategyID: botsTradingStrategyID, Label: "A",
				StrategyScriptID: 9, AggregationInterval: "1h"},
			{ID: 21, TradingStrategyID: botsTradingStrategyID, Label: "B",
				StrategyScriptID: 10, AggregationInterval: "5m"},
		},
		ConditionNodes: []tradingstrategy.TradingStrategyConditionNode{
			{ID: 10, TradingStrategyID: botsTradingStrategyID, Side: "buy",
				Operator: string(tradingstrategy.ConditionOperatorAnd)},
			{ID: 11, TradingStrategyID: botsTradingStrategyID, Side: "buy", ParentID: parentOf(10),
				Position: 0, SourceLabel: "A", ExpectedSignal: string(position.SignalBuy)},
			{ID: 12, TradingStrategyID: botsTradingStrategyID, Side: "buy", ParentID: parentOf(10),
				Position: 1, SourceLabel: "B", ExpectedSignal: string(position.SignalBuy)},
			{ID: 13, TradingStrategyID: botsTradingStrategyID, Side: "sell",
				SourceLabel: "A", ExpectedSignal: string(position.SignalSell)},
		},
	}
}

func parentOf(id uint) *uint {
	return &id
}

// expectSources keys each signal on the script, not call order, because sources run concurrently.
func (underTest strategyBotRunUnderTest) expectSources(
	firstSourceSignal position.SignalVo, secondSourceSignal position.SignalVo,
) {
	signalsByScript := map[string]position.SignalVo{
		scriptOfStrategyScript(9):  firstSourceSignal,
		scriptOfStrategyScript(10): secondSourceSignal,
	}

	underTest.strategyScriptRepository.EXPECT().FindOne(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			return strategyscript.StrategyScript{
				ID: id, OwnerID: strategyBotOwnerID,
				Script: scriptOfStrategyScript(id), ResultType: "signal",
			}, nil
		}).Maybe()

	kcandletest.HoldingCandles(underTest.kCandleRepository, underTest.kCandleSummaryDayRepository, "BTCUSDT",
		[]kcandle.KCandle{kCandleAt(at(8, 10), "100"), kCandleAt(at(9, 10), "100")})

	underTest.indicatorScriptProxy.EXPECT().
		Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, script string, _ strategyscript.IndicatorResultTypeDomain,
			_ []kcandle.KCandleVo, _ strategyscript.StrategyScriptParametersDomain,
		) (map[string]indicator.IndicatorValueVo, error) {
			return map[string]indicator.IndicatorValueVo{
				position.SignalIndicatorKey: {Signal: signalsByScript[script]},
			}, nil
		}).Maybe()
}

func scriptOfStrategyScript(id uint) string {
	return fmt.Sprintf("the script of %d", id)
}

func TestStrategyBotRoundUseCaseSendsAConclusionThatChanged(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{aDueBot("")}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(aDueBot(""), nil).Maybe()
	underTest.kCandleRepository.EXPECT().FindLatest(mock.Anything, "BTCUSDT", 1).
		Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil).Once()

	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "【買入】早盤突破 · BTCUSDT")
		assert.Contains(t, message, "64180.5")
	})

	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, bot strategybot.StrategyBot) error {
			assert.Equal(t, string(position.SignalBuy), bot.WatchedSymbols[0].LastSentSignal)
			assert.False(t, bot.WatchedSymbols[0].Conflicting)
			assert.Equal(t, botRunNow.Add(5*time.Minute), bot.NextRunAt)

			return nil
		}).Once()

	roundsRun, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
	assert.Equal(t, 1, roundsRun)
}

func TestStrategyBotRoundUseCaseSaysNothingWhenTheConclusionHasNotChanged(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{aDueBot(string(position.SignalBuy))}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(aDueBot(string(position.SignalBuy)), nil).Once()
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	// A repeated conclusion is not resent, or a long-held condition would spam the owner.
	underTest.expectNoRoundMessage()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
	// The round is still booked in; only the message is left out.
	assert.Len(t, *underTest.appendedRunRecords, 1)
}

func TestStrategyBotRoundUseCaseMarksAConflictAndSaysNothing(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)

	// Conditions overlap on purpose so buy (B) and sell (A) both hold at once.
	conflictingBot := aDueBot(string(position.SignalBuy))
	underTest.tradingStrategy.ConditionNodes = []tradingstrategy.TradingStrategyConditionNode{
		{ID: 10, TradingStrategyID: botsTradingStrategyID, Side: "buy",
			SourceLabel: "B", ExpectedSignal: string(position.SignalBuy)},
		{ID: 13, TradingStrategyID: botsTradingStrategyID, Side: "sell",
			SourceLabel: "A", ExpectedSignal: string(position.SignalSell)},
	}

	underTest.expectSources(position.SignalSell, position.SignalBuy)

	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{conflictingBot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(conflictingBot, nil).Once()
	underTest.expectNoRoundMessage()

	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, bot strategybot.StrategyBot) error {
			assert.True(t, bot.WatchedSymbols[0].Conflicting)
			// No side is picked, and what it last said stands.
			assert.Equal(t, string(position.SignalBuy), bot.WatchedSymbols[0].LastSentSignal)
			assert.Equal(t, string(strategybot.StrategyBotRunning), bot.RunState)

			return nil
		}).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

func TestStrategyBotRoundUseCaseHaltsForFailuresThatWillNeverFixThemselves(t *testing.T) {
	testCases := []struct {
		name                    string
		strategyScriptFound     strategyscript.StrategyScript
		strategyScriptFindError error
		expectedHaltReason      strategybot.StrategyBotHaltReasonVo
	}{
		{
			name:                    "a strategy script that can no longer be seen",
			strategyScriptFindError: strategyscript.StrategyScriptNotFound(9),
			expectedHaltReason:      strategybot.StrategyBotHaltStrategyScriptUnavailable,
		},
		{
			// A bot never runs someone else's rules, even ones they still publish.
			name: "a strategy script that belongs to someone else",
			strategyScriptFound: strategyscript.StrategyScript{
				ID: 9, OwnerID: strategyBotOwnerID + 1, Script: "the script", ResultType: "signal",
				Publication: &strategyscript.PublishedStrategyScript{StrategyScriptID: 9},
			},
			expectedHaltReason: strategybot.StrategyBotHaltStrategyScriptUnavailable,
		},
		{
			// Switched after the strategy was saved: the rules can no longer compute with it.
			name: "a strategy script switched to the chart",
			strategyScriptFound: strategyscript.StrategyScript{
				ID: 9, OwnerID: strategyBotOwnerID, Script: "the script", ResultType: "signal", Usage: "chart",
			},
			expectedHaltReason: strategybot.StrategyBotHaltStrategyScriptUnavailable,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotRunUnderTest(t)
			if testCase.strategyScriptFound.Publication != nil {
				underTest.publishedStrategyScriptIDs[testCase.strategyScriptFound.ID] = true
			}

			underTest.strategyScriptRepository.EXPECT().FindOne(mock.Anything, mock.Anything).
				Return(testCase.strategyScriptFound, testCase.strategyScriptFindError).Maybe()
			underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
				Return([]strategybot.StrategyBot{aDueBot("")}, nil).Once()
			underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
				Return(aDueBot(""), nil).Maybe()
			underTest.expectNoRoundMessage()

			underTest.strategyBotRepository.EXPECT().
				UpdateRunState(mock.Anything, mock.Anything).
				RunAndReturn(func(_ context.Context, bot strategybot.StrategyBot) error {
					assert.Equal(t, string(strategybot.StrategyBotStopped), bot.RunState)
					assert.Equal(t, string(testCase.expectedHaltReason), bot.HaltReason)

					return nil
				}).Once()

			_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

			require.NoError(t, runError)
		})
	}
}

func TestStrategyBotRoundUseCaseHaltsWhenAScriptWillNotRun(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)

	underTest.strategyScriptRepository.EXPECT().FindOne(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			return strategyscript.StrategyScript{
				ID: id, OwnerID: strategyBotOwnerID,
				Script: scriptOfStrategyScript(id), ResultType: "signal",
			}, nil
		}).Maybe()
	kcandletest.HoldingCandles(underTest.kCandleRepository, underTest.kCandleSummaryDayRepository, "BTCUSDT",
		[]kcandle.KCandle{kCandleAt(at(8, 10), "100"), kCandleAt(at(9, 10), "100")})
	underTest.indicatorScriptProxy.EXPECT().
		Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, strategyscript.ErrIndicatorScriptFailed).Maybe()
	underTest.expectNoRoundMessage()

	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{aDueBot("")}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(aDueBot(""), nil).Maybe()
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, bot strategybot.StrategyBot) error {
			assert.Equal(t, string(strategybot.StrategyBotStopped), bot.RunState)
			assert.Equal(t, string(strategybot.StrategyBotHaltScriptFailed), bot.HaltReason)

			return nil
		}).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

func TestStrategyBotRoundUseCaseKeepsRunningWhenTheCandlesAreNotThereYet(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)

	underTest.strategyScriptRepository.EXPECT().FindOne(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			return strategyscript.StrategyScript{
				ID: id, OwnerID: strategyBotOwnerID,
				Script: scriptOfStrategyScript(id), ResultType: "signal",
			}, nil
		}).Maybe()
	// No candles yet is a failure that fixes itself, so the bot waits.
	kcandletest.HoldingCandles(underTest.kCandleRepository, underTest.kCandleSummaryDayRepository, "BTCUSDT", nil)

	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{aDueBot(string(position.SignalBuy))}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(aDueBot(string(position.SignalBuy)), nil).Once()
	underTest.expectNoRoundMessage()

	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, bot strategybot.StrategyBot) error {
			// Halting here would switch off every bot in the system each weekend.
			assert.Equal(t, string(strategybot.StrategyBotRunning), bot.RunState)
			assert.Empty(t, bot.HaltReason)
			assert.Equal(t, string(position.SignalBuy), bot.WatchedSymbols[0].LastSentSignal)

			return nil
		}).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

func TestStrategyBotRoundUseCaseStillSendsWhenThereIsNoPriceToQuote(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{aDueBot("")}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(aDueBot(""), nil).Maybe()
	underTest.kCandleRepository.EXPECT().FindLatest(mock.Anything, "BTCUSDT", 1).
		Return(nil, errors.New("the database went away")).Once()

	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "【買入】")
		assert.Contains(t, message, "讀不到這個交易標的的最新 K 線")
	})
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

func TestStrategyBotRoundUseCaseRunsNothingWhenNothingIsDue(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)

	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{}, nil).Once()

	roundsRun, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
	assert.Equal(t, 0, roundsRun)
}

func TestStrategyBotRoundUseCaseReportsAFailedScan(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)

	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return(nil, errors.New("the database went away")).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	assert.Error(t, runError)
}

func TestStrategyBotRoundUseCaseSkipsARoundWhoseStoredConditionNoLongerReads(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	// A condition naming an undeclared label is not user-correctable, so it skips rather than halts.
	brokenBot := aDueBot("")
	underTest.tradingStrategy.ConditionNodes = []tradingstrategy.TradingStrategyConditionNode{
		{ID: 10, TradingStrategyID: botsTradingStrategyID, Side: "buy",
			SourceLabel: "Z", ExpectedSignal: string(position.SignalBuy)},
		{ID: 13, TradingStrategyID: botsTradingStrategyID, Side: "sell",
			SourceLabel: "A", ExpectedSignal: string(position.SignalSell)},
	}

	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{brokenBot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(brokenBot, nil).Once()
	underTest.expectNoRoundMessage()
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, bot strategybot.StrategyBot) error {
			assert.Equal(t, string(strategybot.StrategyBotRunning), bot.RunState)
			assert.Empty(t, bot.HaltReason)

			return nil
		}).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

func TestStrategyBotRoundUseCaseCarriesOnWhenARoundCannotBeBookedIn(t *testing.T) {
	testCases := []struct {
		name    string
		arrange func(underTest strategyBotRunUnderTest)
	}{
		{
			name: "the bot cannot be read back to record the round",
			arrange: func(underTest strategyBotRunUnderTest) {
				underTest.expectSources(position.SignalHold, position.SignalHold)
				underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
					Return(strategybot.StrategyBot{}, errors.New("the database went away")).Once()
			},
		},
		{
			name: "the round cannot be written back",
			arrange: func(underTest strategyBotRunUnderTest) {
				underTest.expectSources(position.SignalHold, position.SignalHold)
				underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
					Return(aDueBot(""), nil).Maybe()
				underTest.strategyBotRepository.EXPECT().
					UpdateRunState(mock.Anything, mock.Anything).
					Return(errors.New("the database went away")).Once()
			},
		},
		{
			name: "a halt cannot be written back",
			arrange: func(underTest strategyBotRunUnderTest) {
				underTest.strategyScriptRepository.EXPECT().FindOne(mock.Anything, mock.Anything).
					Return(strategyscript.StrategyScript{}, strategyscript.StrategyScriptNotFound(9)).Maybe()
				underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
					Return(aDueBot(""), nil).Maybe()
				underTest.strategyBotRepository.EXPECT().
					UpdateRunState(mock.Anything, mock.Anything).
					Return(errors.New("the database went away")).Once()
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotRunUnderTest(t)
			underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
				Return([]strategybot.StrategyBot{aDueBot("")}, nil).Once()
			testCase.arrange(underTest)

			// A failed record is that bot's problem; the scan must not give up on the others.
			roundsRun, runError := underTest.strategyBotRoundUseCase.RunDueRounds(
				context.Background())

			require.NoError(t, runError)
			assert.Equal(t, 1, roundsRun)
		})
	}
}

func TestStrategyBotRoundUseCaseSkipsARoundWhoseStoredSellConditionNoLongerReads(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	brokenBot := aDueBot("")
	underTest.tradingStrategy.ConditionNodes = []tradingstrategy.TradingStrategyConditionNode{
		{ID: 10, TradingStrategyID: botsTradingStrategyID, Side: "buy",
			SourceLabel: "A", ExpectedSignal: string(position.SignalBuy)},
		{ID: 13, TradingStrategyID: botsTradingStrategyID, Side: "sell",
			SourceLabel: "Z", ExpectedSignal: string(position.SignalSell)},
	}

	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{brokenBot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(brokenBot, nil).Once()
	underTest.expectNoRoundMessage()
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

func TestStrategyBotRoundUseCaseStillSendsWhenNoCandleIsStoredAtAll(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{aDueBot("")}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(aDueBot(""), nil).Maybe()
	underTest.kCandleRepository.EXPECT().FindLatest(mock.Anything, "BTCUSDT", 1).
		Return([]kcandle.KCandle{}, nil).Once()

	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "【買入】")
		assert.Contains(t, message, "讀不到這個交易標的的最新 K 線")
	})
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

func TestStrategyBotRoundUseCaseReadsEachSourceAtItsOwnCoarseness(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)

	underTest.strategyScriptRepository.EXPECT().FindOne(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			return strategyscript.StrategyScript{
				ID: id, OwnerID: strategyBotOwnerID,
				Script: scriptOfStrategyScript(id), ResultType: "signal",
			}, nil
		}).Maybe()
	underTest.indicatorScriptProxy.EXPECT().
		Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(map[string]indicator.IndicatorValueVo{
			position.SignalIndicatorKey: {Signal: position.SignalHold},
		}, nil).Maybe()

	// Each source stops at the start of its current interval: hourly at 09:00, five-minute at 09:15.
	cutoffs := make(chan time.Time, 8)
	underTest.kCandleRepository.EXPECT().
		FindLatestBefore(mock.Anything, "BTCUSDT", mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, _ string, cutoffTime time.Time, _ int,
		) ([]kcandle.KCandle, error) {
			cutoffs <- cutoffTime

			return []kcandle.KCandle{kCandleAt(at(9, 10), "100")}, nil
		}).Maybe()
	underTest.kCandleRepository.EXPECT().
		FindInRange(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, _ int) ([]kcandle.KCandle, error) {
			cutoffs <- query.EndTime().Add(time.Microsecond)

			return []kcandle.KCandle{kCandleAt(at(8, 10), "100")}, nil
		}).Maybe()

	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{aDueBot("")}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(aDueBot(""), nil).Maybe()
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())
	require.NoError(t, runError)

	close(cutoffs)
	readCutoffs := map[time.Time]bool{}
	for cutoff := range cutoffs {
		readCutoffs[cutoff.UTC()] = true
	}

	assert.True(t, readCutoffs[at(9, 0)], "the hourly source should stop at the top of the hour")
	assert.True(t, readCutoffs[at(9, 15)], "the five-minute source should stop at 09:15")
}

func TestStrategyBotRoundUseCaseSaysNothingForABotDeletedMidRound(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{aDueBot("")}, nil).Once()
	// 這一輪算完之後機器人已被刪除。
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(strategybot.StrategyBot{}, strategybot.StrategyBotNotFound(strategyBotID)).Maybe()
	// The message is composed before the round is booked in; booking is where a changed bot is caught.
	underTest.kCandleRepository.EXPECT().FindLatest(mock.Anything, "BTCUSDT", 1).
		Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil).Maybe()

	underTest.expectNoRoundMessage()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

func TestStrategyBotRoundUseCaseDoesNotUndoARestartThatHappenedMidRound(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	// 這一輪開始後擁有者停了又啟動，NextRunAt 被設成現在、上次訊號被清空。
	restarted := aDueBot("")
	restarted.NextRunAt = botRunNow

	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{aDueBot("")}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(restarted, nil).Maybe()
	// The message is composed before the round is booked in; booking is where a changed bot is caught.
	underTest.kCandleRepository.EXPECT().FindLatest(mock.Anything, "BTCUSDT", 1).
		Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil).Maybe()

	// 寫回會推遲剛啟動的第一輪並復活被清空的上次訊號，所以一個字都不寫：沒有 UpdateRunState 的預期。
	underTest.expectNoRoundMessage()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

func TestStrategyBotRoundUseCaseRunsARoundByHandDownTheSamePath(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(aDueBot(""), nil).Maybe()
	underTest.kCandleRepository.EXPECT().FindLatest(mock.Anything, "BTCUSDT", 1).
		Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil).Maybe()

	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "【買入】")
	})
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunRoundNow(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, runError)
}

func TestStrategyBotRoundUseCaseRunsAStoppedBotByHand(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	stoppedBot := aDueBot("")
	stoppedBot.RunState = string(strategybot.StrategyBotStopped)

	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(stoppedBot, nil).Maybe()
	underTest.kCandleRepository.EXPECT().FindLatest(mock.Anything, "BTCUSDT", 1).
		Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil).Maybe()
	underTest.expectQueuedMessage(func(string) {})

	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, updated strategybot.StrategyBot) error {
			// 手動跑一輪不會啟動它。
			assert.Equal(t, string(strategybot.StrategyBotStopped), updated.RunState)

			return nil
		}).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunRoundNow(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, runError)
}

func TestStrategyBotRoundUseCaseRefusesAHandPressedRoundWhileOneIsInFlight(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(aDueBot(""), nil).Maybe()
	*underTest.claimHeldElsewhere = true

	_, runError := underTest.strategyBotRoundUseCase.RunRoundNow(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.ErrorIs(t, runError, strategybot.ErrStrategyBotAlreadyRunningARound)
}

func TestStrategyBotRoundUseCaseRefusesToRunSomebodyElsesBotByHand(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(aDueBot(""), nil).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunRoundNow(
		context.Background(), strategyBotOwnerID+99, strategyBotID)

	require.ErrorIs(t, runError, strategybot.ErrStrategyBotNotFound)
}

// A bot whose rules are gone halts rather than skips, since waiting fixes nothing.
func TestStrategyBotRoundUseCaseHaltsABotWhoseRulesAreGone(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)

	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{aDueBot("")}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(aDueBot(""), nil).Once()
	*underTest.tradingStrategyFailure = tradingstrategy.TradingStrategyNotFound(botsTradingStrategyID)
	// The halt message names its reason.
	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "那一份交易策略找不到了")
	})
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, bot strategybot.StrategyBot) error {
			assert.Equal(t, string(strategybot.StrategyBotStopped), bot.RunState)
			assert.Equal(t, string(strategybot.StrategyBotHaltTradingStrategyUnavailable), bot.HaltReason)

			return nil
		}).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

// aPositionPlannedDueBot stakes 10% of 50000 with a 3% stop loss and 5% take profit.
func aPositionPlannedDueBot() strategybot.StrategyBot {
	bot := aDueBot("")
	bot.PositionPlanCapital = decimal.NewFromInt(50000)
	bot.PositionPlanSizingMode = string(position.PositionSizingModePercentage)
	bot.PositionPlanSizingValue = decimal.NewFromInt(10)
	bot.PositionPlanStopLossPercentage = decimal.NewFromInt(3)
	bot.PositionPlanTakeProfitPercentage = decimal.NewFromInt(5)

	return bot
}

// The planned figures reach both the message and the history, computed once so they cannot disagree.
func TestStrategyBotRoundUseCaseSuggestsAPositionAndRemembersIt(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	plannedBot := aPositionPlannedDueBot()
	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{plannedBot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(plannedBot, nil).Maybe()
	underTest.kCandleRepository.EXPECT().FindLatest(mock.Anything, "BTCUSDT", 1).
		Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil).Once()

	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "開倉金額 5000")
		assert.Contains(t, message, "止損 62255.085（往下，虧 150）")
		assert.Contains(t, message, "止盈 67389.525（往上，賺 250）")
		assert.Contains(t, message, "這個系統不下單")
		assert.Contains(t, message, "回測要算進止損止盈，重演時把這兩個距離填上")
	})

	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(t.Context())

	require.NoError(t, runError)
	require.Len(t, *underTest.appendedRunRecords, 1)
	recorded := (*underTest.appendedRunRecords)[0]
	require.True(t, recorded.HasPositionPlan)
	assert.Equal(t, "5000", recorded.PositionPlan.Stake.String())
	assert.Equal(t, "62255.085", recorded.PositionPlan.StopLossPrice.String())
	assert.Equal(t, "67389.525", recorded.PositionPlan.TakeProfitPrice.String())
}

// A spot bot's buy or exit carries a link to the spot journal, and the round remembers the price the link prefills.
func TestStrategyBotRoundUseCaseLinksASpotRoundToTheSpotJournal(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)
	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{aDueBot("")}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(aDueBot(""), nil).Maybe()
	underTest.kCandleRepository.EXPECT().FindLatest(mock.Anything, "BTCUSDT", 1).
		Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil).Once()
	underTest.expectQueuedMessage(func(message string) {
		assert.True(t, strings.HasSuffix(message,
			"\n\n📝 記到交易日誌：https://app.example.com/spot-trade-journal/new?journalLink=round-link-1"+
				"\n\n🔖 Run 52"), message)
		assert.Contains(t, message, "【買入】早盤突破 · BTCUSDT")
	})
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(t.Context())

	require.NoError(t, runError)
	require.Len(t, *underTest.appendedRunRecords, 1)
	recorded := (*underTest.appendedRunRecords)[0]
	assert.Equal(t, "round-link-1", recorded.JournalLinkIdentifier)
	assert.Equal(t, "64180.5", recorded.ReferencePrice.Decimal.String())
}

// A spot bot's auto-order switch has no effect yet: switched on, it still only speaks, exactly once, through Telegram.
func TestStrategyBotRoundUseCaseSpotBotStillOnlySpeaksWithAutoOrderSwitchedOn(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)
	switchedOnBot := aDueBot("")
	switchedOnBot.AutoOrderEnabled = true

	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{switchedOnBot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(switchedOnBot, nil).Maybe()
	underTest.kCandleRepository.EXPECT().FindLatest(mock.Anything, "BTCUSDT", 1).
		Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil).Once()
	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "【買入】早盤突破 · BTCUSDT")
	})
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, bot strategybot.StrategyBot) error {
			assert.Equal(t, string(position.SignalBuy), bot.WatchedSymbols[0].LastSentSignal)

			return nil
		}).Once()

	roundsRun, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
	assert.Equal(t, 1, roundsRun)
	assert.Empty(t, *underTest.queuedAutoOrders)
}

func TestStrategyBotRoundUseCaseFreesTheClaimOfEveryRoundItBooks(t *testing.T) {
	testCases := []struct {
		name          string
		storedNextRun time.Time
	}{
		{name: "a round that is written back", storedNextRun: aDueBot("").NextRunAt},
		{name: "a round the bot moved on from meanwhile", storedNextRun: botRunNow.Add(time.Hour)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotRunUnderTest(t)
			underTest.expectSources(position.SignalHold, position.SignalHold)
			storedBot := aDueBot("")
			storedBot.NextRunAt = testCase.storedNextRun
			underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
				Return([]strategybot.StrategyBot{aDueBot("")}, nil).Once()
			underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
				Return(storedBot, nil).Maybe()
			underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Maybe()

			_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

			require.NoError(t, runError)
			assert.Equal(t, []uint{strategyBotID}, *underTest.releasedClaims)
		})
	}
}

func TestStrategyBotRoundUseCaseQueuesAChangedConclusionWithTheRound(t *testing.T) {
	testCases := []struct {
		name              string
		triggerInterval   int
		expectedExpiresAt time.Time
	}{
		{name: "a one-minute bot's message still waits five minutes", triggerInterval: 1,
			expectedExpiresAt: at(9, 20)},
		{name: "a fifteen-minute bot's message waits its own interval", triggerInterval: 15,
			expectedExpiresAt: at(9, 30)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotRunUnderTest(t)
			underTest.expectSources(position.SignalBuy, position.SignalBuy)
			dueBot := aDueBot(string(position.SignalSell))
			dueBot.TriggerIntervalMinutes = testCase.triggerInterval
			underTest.strategyBotRepository.EXPECT().
				ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
				Return([]strategybot.StrategyBot{dueBot}, nil).Once()
			underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).Return(dueBot, nil).Maybe()
			underTest.kCandleRepository.EXPECT().FindLatest(mock.Anything, "BTCUSDT", 1).
				Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil).Once()
			underTest.expectQueuedMessage(func(message string) {
				assert.Contains(t, message, "【買入】早盤突破 · BTCUSDT")
				assert.True(t, strings.HasSuffix(message, "\n\n🔖 Run 52"), message)
			})
			underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).
				RunAndReturn(func(_ context.Context, bot strategybot.StrategyBot) error {
					assert.Equal(t, string(position.SignalBuy), bot.WatchedSymbols[0].LastSentSignal)

					return nil
				}).Once()

			_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(t.Context())

			require.NoError(t, runError)
			queued := underTest.queuedMessages()
			require.Len(t, queued, 1)
			assert.Equal(t, strategyBotID, queued[0].StrategyBotID)
			assert.Equal(t, strategyBotOwnerID, queued[0].RecipientUserID)
			assert.Equal(t, string(pendingmessage.PendingMessageRound), queued[0].Kind)
			assert.Equal(t, string(position.SignalBuy), queued[0].Signal)
			require.NotNil(t, queued[0].RoundDueAt)
			assert.Equal(t, dueBot.NextRunAt, *queued[0].RoundDueAt)
			assert.Equal(t, testCase.expectedExpiresAt, queued[0].ExpiresAt)
			assert.Len(t, *underTest.appendedRunRecords, 1)
		})
	}
}

func TestStrategyBotRoundUseCaseQueuesNothingWhenTheRoundCannotBeKept(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)
	underTest.strategyBotRepository.EXPECT().
		ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{aDueBot("")}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).Return(aDueBot(""), nil).Maybe()
	underTest.kCandleRepository.EXPECT().FindLatest(mock.Anything, "BTCUSDT", 1).
		Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil).Once()
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).
		Return(errors.New("the database went away")).Once()
	// No queued message is expected: the queue's check at the end of the test fails on any.

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(t.Context())

	require.NoError(t, runError)
	assert.Empty(t, *underTest.appendedRunRecords)
}

func TestStrategyBotRoundUseCaseQueuesTheHaltNoticeWithTheRoundThatHaltedIt(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.strategyBotRepository.EXPECT().
		ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{aDueBot("")}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).Return(aDueBot(""), nil).Once()
	*underTest.tradingStrategyFailure = tradingstrategy.TradingStrategyNotFound(botsTradingStrategyID)
	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "那一份交易策略找不到了")
	})
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(t.Context())

	require.NoError(t, runError)
	queued := underTest.queuedMessages()
	require.Len(t, queued, 1)
	assert.Equal(t, string(pendingmessage.PendingMessageLifecycle), queued[0].Kind)
	assert.Nil(t, queued[0].RoundDueAt)
}

func TestStrategyBotRoundUseCaseReportsARoundItCouldNotBookIn(t *testing.T) {
	testCases := []struct {
		name        string
		haltRules   bool
		failAppend  bool
		failEnqueue bool
	}{
		{name: "the history could not be written", failAppend: true},
		{name: "the round's message could not be queued", failEnqueue: true},
		{name: "the halt notice could not be queued", haltRules: true, failEnqueue: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotRunUnderTest(t)
			underTest.strategyBotRepository.EXPECT().
				ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
				Return([]strategybot.StrategyBot{aDueBot("")}, nil).Once()
			underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).Return(aDueBot(""), nil).Maybe()
			underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()
			if testCase.haltRules {
				*underTest.tradingStrategyFailure = tradingstrategy.TradingStrategyNotFound(botsTradingStrategyID)
			} else {
				underTest.expectSources(position.SignalBuy, position.SignalBuy)
				underTest.kCandleRepository.EXPECT().FindLatest(mock.Anything, "BTCUSDT", 1).
					Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil).Once()
			}
			if testCase.failAppend {
				*underTest.appendFailure = errors.New("history unavailable")
			}
			if testCase.failEnqueue {
				*underTest.enqueueFailure = errors.New("queue unavailable")
			}

			_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(t.Context())

			// The round counts as not booked: nothing it wanted to say is left queued, and its claim is freed on its own.
			require.NoError(t, runError)
			assert.Empty(t, underTest.queuedMessages())
			assert.Equal(t, []uint{strategyBotID}, *underTest.releasedClaims)
		})
	}
}

func TestStrategyBotRoundUseCaseReportsAHandPressedRoundItCouldNotClaim(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).Return(aDueBot(""), nil).Once()
	*underTest.claimFailure = errors.New("the database went away")

	_, runError := underTest.strategyBotRoundUseCase.RunRoundNow(t.Context(), strategyBotOwnerID, strategyBotID)

	require.Error(t, runError)
	assert.NotErrorIs(t, runError, strategybot.ErrStrategyBotAlreadyRunningARound)
}

func TestStrategyBotRoundUseCaseBooksAHandPressedRoundTheCallerGaveUpOn(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalHold, position.SignalHold)
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).Return(aDueBot(""), nil).Maybe()
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Maybe()
	requestContext, giveUp := context.WithCancel(t.Context())
	giveUp()

	_, _ = underTest.strategyBotRoundUseCase.RunRoundNow(requestContext, strategyBotOwnerID, strategyBotID)

	assert.False(t, *underTest.bookedOnACancelledContext,
		"the round must be booked on its own deadline, or its claim would be kept from every replica")
	assert.Equal(t, []uint{strategyBotID}, *underTest.releasedClaims)
}

// aDueBotWatching is the due spot bot watching each symbol, every one having last said what is given for it.
func aDueBotWatching(lastSentSignals ...[2]string) strategybot.StrategyBot {
	bot := aDueBot("")
	bot.WatchedSymbols = []strategybot.StrategyBotWatchedSymbol{}
	for _, symbolAndSignal := range lastSentSignals {
		bot.WatchedSymbols = append(bot.WatchedSymbols, strategybot.StrategyBotWatchedSymbol{
			StrategyBotID: strategyBotID, Symbol: symbolAndSignal[0], LastSentSignal: symbolAndSignal[1],
		})
	}

	return bot
}

// sourcesBySymbol is what sources A and B say on each symbol this round; a symbol given failsOn has its script fail.
type sourcesBySymbol map[string][2]position.SignalVo

// expectSourcesOn answers each symbol's candles with that symbol's own bars, so each symbol's sources speak for it alone.
func (underTest strategyBotRunUnderTest) expectSourcesOn(signals sourcesBySymbol, failingSymbols ...string) {
	underTest.strategyScriptRepository.EXPECT().FindOne(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			return strategyscript.StrategyScript{
				ID: id, OwnerID: strategyBotOwnerID,
				Script: scriptOfStrategyScript(id), ResultType: "signal",
			}, nil
		}).Maybe()

	for symbol := range signals {
		candle := kCandleAt(at(9, 10), "100")
		candle.Symbol = symbol
		finishedHourCandle := kCandleAt(at(8, 10), "100")
		finishedHourCandle.Symbol = symbol
		kcandletest.HoldingCandles(underTest.kCandleRepository, underTest.kCandleSummaryDayRepository, symbol,
			[]kcandle.KCandle{finishedHourCandle, candle})
		underTest.kCandleRepository.EXPECT().FindLatest(mock.Anything, symbol, 1).
			Return([]kcandle.KCandle{candle}, nil).Maybe()
	}

	underTest.indicatorScriptProxy.EXPECT().
		Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, script string, _ strategyscript.IndicatorResultTypeDomain,
			candles []kcandle.KCandleVo, _ strategyscript.StrategyScriptParametersDomain,
		) (map[string]indicator.IndicatorValueVo, error) {
			symbol := candles[len(candles)-1].Symbol
			for _, failingSymbol := range failingSymbols {
				if symbol == failingSymbol {
					return nil, strategyscript.ErrIndicatorScriptFailed
				}
			}
			sourceIndex := 0
			if script == scriptOfStrategyScript(10) {
				sourceIndex = 1
			}

			return map[string]indicator.IndicatorValueVo{
				position.SignalIndicatorKey: {Signal: signals[symbol][sourceIndex]},
			}, nil
		}).Maybe()
}

// runsTheBot runs one scheduled round of the bot and hands back what it stored.
func (underTest strategyBotRunUnderTest) runsTheBot(t *testing.T, bot strategybot.StrategyBot) strategybot.StrategyBot {
	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{bot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).Return(bot, nil).Maybe()
	storedBot := strategybot.StrategyBot{}
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, endedBot strategybot.StrategyBot) error {
			storedBot = endedBot

			return nil
		}).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())
	require.NoError(t, runError)

	return storedBot
}

func lastSentSignalOf(bot strategybot.StrategyBot, symbol string) string {
	watchedSymbol, _ := bot.WatchedSymbol(symbol)

	return watchedSymbol.LastSentSignal
}

func TestAMultiSymbolBotSpeaksOnlyForTheSymbolWhoseSignalChanged(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSourcesOn(sourcesBySymbol{
		"BTCUSDT": {position.SignalBuy, position.SignalBuy},
		"ETHUSDT": {position.SignalSell, position.SignalHold},
	})
	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "【出場】早盤突破 · ETHUSDT")
	})

	storedBot := underTest.runsTheBot(t, aDueBotWatching(
		[2]string{"BTCUSDT", string(position.SignalBuy)}, [2]string{"ETHUSDT", string(position.SignalBuy)}))

	assert.Equal(t, string(position.SignalBuy), lastSentSignalOf(storedBot, "BTCUSDT"))
	assert.Equal(t, string(position.SignalSell), lastSentSignalOf(storedBot, "ETHUSDT"))
	require.Len(t, *underTest.appendedRunRecords, 2)
	assert.Equal(t, "BTCUSDT", (*underTest.appendedRunRecords)[0].Symbol)
	assert.Equal(t, "buy", (*underTest.appendedRunRecords)[0].Result)
	assert.Equal(t, "ETHUSDT", (*underTest.appendedRunRecords)[1].Symbol)
	assert.Equal(t, "sell", (*underTest.appendedRunRecords)[1].Result)
	queued := underTest.queuedMessages()
	require.Len(t, queued, 1)
	assert.Equal(t, "ETHUSDT", queued[0].Symbol)
}

func TestAMultiSymbolBotSendsOneMessagePerSymbolThatConcludedAnew(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSourcesOn(sourcesBySymbol{
		"BTCUSDT": {position.SignalBuy, position.SignalBuy},
		"ETHUSDT": {position.SignalBuy, position.SignalBuy},
	})
	underTest.expectQueuedMessage(func(message string) { assert.Contains(t, message, "【買入】早盤突破 · BTCUSDT") })
	underTest.expectQueuedMessage(func(message string) { assert.Contains(t, message, "【買入】早盤突破 · ETHUSDT") })

	storedBot := underTest.runsTheBot(t, aDueBotWatching([2]string{"BTCUSDT", ""}, [2]string{"ETHUSDT", ""}))

	assert.Equal(t, string(position.SignalBuy), lastSentSignalOf(storedBot, "BTCUSDT"))
	assert.Equal(t, string(position.SignalBuy), lastSentSignalOf(storedBot, "ETHUSDT"))
}

func TestAMultiSymbolBotMarksAConflictOnThatSymbolAlone(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	// Buy on B and sell on A, so a symbol where both hold conflicts.
	underTest.tradingStrategy.ConditionNodes = []tradingstrategy.TradingStrategyConditionNode{
		{ID: 10, TradingStrategyID: botsTradingStrategyID, Side: "buy", SourceLabel: "B", ExpectedSignal: string(position.SignalBuy)},
		{ID: 13, TradingStrategyID: botsTradingStrategyID, Side: "sell", SourceLabel: "A", ExpectedSignal: string(position.SignalSell)},
	}
	underTest.expectSourcesOn(sourcesBySymbol{
		"BTCUSDT": {position.SignalSell, position.SignalBuy},
		"ETHUSDT": {position.SignalHold, position.SignalBuy},
	})
	underTest.expectQueuedMessage(func(message string) { assert.Contains(t, message, "【買入】早盤突破 · ETHUSDT") })

	storedBot := underTest.runsTheBot(t, aDueBotWatching([2]string{"BTCUSDT", ""}, [2]string{"ETHUSDT", ""}))

	bitcoin, _ := storedBot.WatchedSymbol("BTCUSDT")
	ethereum, _ := storedBot.WatchedSymbol("ETHUSDT")
	assert.True(t, bitcoin.Conflicting)
	assert.Empty(t, bitcoin.LastSentSignal)
	assert.False(t, ethereum.Conflicting)
	assert.Equal(t, string(position.SignalBuy), ethereum.LastSentSignal)
	assert.Equal(t, string(strategybot.StrategyBotRunning), storedBot.RunState)
}

func TestAMultiSymbolBotSizesEachSymbolWithinItsOwnShare(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSourcesOn(sourcesBySymbol{
		"BTCUSDT": {position.SignalBuy, position.SignalBuy},
		"ETHUSDT": {position.SignalBuy, position.SignalBuy},
	})
	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "資金分配 40%：總金額 1000 中的 400")
		assert.Contains(t, message, "開倉金額 40")
	})
	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "資金分配 60%：總金額 1000 中的 600")
		assert.Contains(t, message, "開倉金額 60")
	})
	bot := aDueBotWatching([2]string{"BTCUSDT", ""}, [2]string{"ETHUSDT", ""})
	bot.WatchedSymbols[0].AllocationPercentage = decimal.NewFromInt(40)
	bot.WatchedSymbols[1].AllocationPercentage = decimal.NewFromInt(60)
	bot.PositionPlanCapital = decimal.NewFromInt(1000)
	bot.PositionPlanSizingMode = string(position.PositionSizingModePercentage)
	bot.PositionPlanSizingValue = decimal.NewFromInt(10)

	underTest.runsTheBot(t, bot)

	stakes := map[string]string{}
	for _, appended := range *underTest.appendedRunRecords {
		stakes[appended.Symbol] = appended.PositionPlan.Stake.String()
	}
	assert.Equal(t, map[string]string{"BTCUSDT": "40", "ETHUSDT": "60"}, stakes)
}

func TestAMultiSymbolBotHaltsOnlyTheSymbolWhoseScriptWillNotRunOnIt(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSourcesOn(sourcesBySymbol{
		"BTCUSDT": {position.SignalBuy, position.SignalBuy},
		"ETHUSDT": {position.SignalBuy, position.SignalBuy},
	}, "ETHUSDT")
	underTest.expectQueuedMessage(func(message string) { assert.Contains(t, message, "【買入】早盤突破 · BTCUSDT") })
	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "【標的停擺】早盤突破 · ETHUSDT")
		assert.Contains(t, message, "原因：它用到的某一支策略腳本算不出來。")
		assert.Contains(t, message, "其他標的照常")
	})

	storedBot := underTest.runsTheBot(t, aDueBotWatching([2]string{"BTCUSDT", ""}, [2]string{"ETHUSDT", ""}))

	assert.Equal(t, string(strategybot.StrategyBotRunning), storedBot.RunState)
	assert.Empty(t, storedBot.HaltReason)
	ethereum, _ := storedBot.WatchedSymbol("ETHUSDT")
	assert.Equal(t, string(strategybot.StrategyBotHaltScriptFailed), ethereum.HaltReason)
	assert.Equal(t, botRunNow.Add(5*time.Minute), storedBot.NextRunAt)
	require.Len(t, *underTest.appendedRunRecords, 2)
	assert.Equal(t, "hold", (*underTest.appendedRunRecords)[1].Result)
}

func TestABotHaltsOnceItsLastWatchedSymbolHalts(t *testing.T) {
	testCases := []struct {
		name string
		bot  strategybot.StrategyBot
	}{
		{name: "a bot watching one symbol halts exactly as before",
			bot: aDueBotWatching([2]string{"BTCUSDT", ""})},
		{name: "a bot whose other symbol already halted", bot: func() strategybot.StrategyBot {
			bot := aDueBotWatching([2]string{"BTCUSDT", ""}, [2]string{"ETHUSDT", ""})
			bot.WatchedSymbols[1].HaltReason = string(strategybot.StrategyBotHaltOrderFlowRefused)

			return bot
		}()},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotRunUnderTest(t)
			// ETH's sources are deliberately absent: a halted symbol is never played.
			underTest.expectSourcesOn(sourcesBySymbol{"BTCUSDT": {position.SignalBuy, position.SignalBuy}}, "BTCUSDT")
			underTest.expectQueuedMessage(func(message string) {
				assert.Contains(t, message, "【已停擺】早盤突破")
				assert.Contains(t, message, "原因：它用到的某一支策略腳本算不出來。")
				assert.NotContains(t, message, "【標的停擺】")
			})

			storedBot := underTest.runsTheBot(t, testCase.bot)

			assert.Equal(t, string(strategybot.StrategyBotStopped), storedBot.RunState)
			assert.Equal(t, string(strategybot.StrategyBotHaltScriptFailed), storedBot.HaltReason)
			assert.Len(t, *underTest.appendedRunRecords, 1)
		})
	}
}

func TestAMultiSymbolBotHaltsWholeWhenItsTradingStrategyIsGone(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	*underTest.tradingStrategyFailure = tradingstrategy.TradingStrategyNotFound(botsTradingStrategyID)
	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "【已停擺】早盤突破 · BTCUSDT、ETHUSDT")
		assert.Contains(t, message, "原因：它用的那一份交易策略找不到了。")
	})

	storedBot := underTest.runsTheBot(t, aDueBotWatching([2]string{"BTCUSDT", ""}, [2]string{"ETHUSDT", ""}))

	assert.Equal(t, string(strategybot.StrategyBotStopped), storedBot.RunState)
	assert.Equal(t, string(strategybot.StrategyBotHaltTradingStrategyUnavailable), storedBot.HaltReason)
	for _, watchedSymbol := range storedBot.WatchedSymbols {
		assert.Empty(t, watchedSymbol.HaltReason, watchedSymbol.Symbol)
	}
	require.Len(t, *underTest.appendedRunRecords, 2)
	for _, appended := range *underTest.appendedRunRecords {
		assert.Equal(t, "hold", appended.Result)
	}
}

// expectContractSourcesOn answers each contract symbol with bars closing at its own price, which the sources read to speak for that symbol alone; a symbol whose newest candle is old is stale.
func (underTest strategyBotRunUnderTest) expectContractSourcesOn(
	closePrices map[string]string, signalsByClosePrice map[string]position.SignalVo, staleSymbols ...string,
) {
	underTest.strategyScriptRepository.EXPECT().FindOne(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			return strategyscript.StrategyScript{
				ID: id, OwnerID: strategyBotOwnerID, Script: scriptOfStrategyScript(id),
				ResultType: "signal", MarketDataKind: string(market.MarketDataKindContractKCandle),
			}, nil
		}).Maybe()

	for symbol, closePrice := range closePrices {
		bars := contractkcandletest.StoredAt(at(8, 10), at(9, 10))
		for index := range bars {
			bars[index].Symbol = symbol
			bars[index].Close = decimal.RequireFromString(closePrice)
		}
		contractkcandletest.HoldingCandles(underTest.kCandleContractRepository, underTest.kCandleContractSummaryDayRepository, symbol, bars)

		latestOpenTime := at(9, 14)
		for _, staleSymbol := range staleSymbols {
			if staleSymbol == symbol {
				latestOpenTime = at(8, 50)
			}
		}
		latestCandle := contractkcandletest.StoredAt(latestOpenTime)[0]
		latestCandle.Symbol = symbol
		latestCandle.Close = decimal.RequireFromString(closePrice)
		underTest.kCandleContractRepository.EXPECT().FindLatest(gomock.Any(), symbol, 1).
			Return([]contractkcandle.KCandleContract{latestCandle}, nil).AnyTimes()
	}

	underTest.contractIndicatorScriptProxy.EXPECT().
		Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
			bars []contractkcandle.ContractKCandleVo, _ strategyscript.StrategyScriptParametersDomain,
		) (map[string]indicator.IndicatorValueVo, error) {
			closePrice := decimal.NewFromFloat(bars[len(bars)-1].Close).String()

			return map[string]indicator.IndicatorValueVo{
				position.SignalIndicatorKey: {Signal: signalsByClosePrice[closePrice]},
			}, nil
		}).Maybe()
	underTest.contractTradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error) {
			specification := aContractSpecification()
			specification.Symbol = symbol

			return specification, true, nil
		}).Maybe()
	underTest.contractMaintenanceMarginTierRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return(nil, nil).AnyTimes()
	underTest.contractFundingRateSettlementRepository.EXPECT().FindLatest(gomock.Any(), gomock.Any()).
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil).AnyTimes()
}

func TestAMultiSymbolContractBotQueuesOneAutoOrderPerSymbol(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.makeTheRulesContract()
	underTest.expectContractSourcesOn(
		map[string]string{"BTCUSDT": "85000", "ETHUSDT": "4000"},
		map[string]position.SignalVo{"85000": position.SignalBuy, "4000": position.SignalBuy})
	underTest.expectQueuedMessage(func(message string) { assert.Contains(t, message, "合約突破 · BTCUSDT 永續合約") })
	underTest.expectQueuedMessage(func(message string) { assert.Contains(t, message, "合約突破 · ETHUSDT 永續合約") })
	bot := anAutoOrderingContractBot("")
	bot.ContractTradingMode = string(position.ContractTradingModeLongOnly)
	bot.WatchedSymbols = append(bot.WatchedSymbols,
		strategybot.StrategyBotWatchedSymbol{StrategyBotID: strategyBotID, Symbol: "ETHUSDT"})

	underTest.runsTheBot(t, bot)

	require.Len(t, *underTest.queuedAutoOrders, 2)
	assert.Equal(t, "BTCUSDT", (*underTest.queuedAutoOrders)[0].Symbol)
	assertFigure(t, "85000", (*underTest.queuedAutoOrders)[0].ReferencePrice)
	assert.Equal(t, "ETHUSDT", (*underTest.queuedAutoOrders)[1].Symbol)
	assertFigure(t, "4000", (*underTest.queuedAutoOrders)[1].ReferencePrice)
}

func TestAMultiSymbolContractBotSkipsOnlyTheSymbolWhoseMarketStopped(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.makeTheRulesContract()
	underTest.expectContractSourcesOn(
		map[string]string{"BTCUSDT": "85000", "ETHUSDT": "4000"},
		map[string]position.SignalVo{"85000": position.SignalBuy, "4000": position.SignalBuy}, "ETHUSDT")
	underTest.expectQueuedMessage(func(message string) { assert.Contains(t, message, "合約突破 · BTCUSDT 永續合約") })
	bot := aDueContractBot("")
	bot.ContractTradingMode = string(position.ContractTradingModeLongOnly)
	bot.WatchedSymbols = append(bot.WatchedSymbols,
		strategybot.StrategyBotWatchedSymbol{StrategyBotID: strategyBotID, Symbol: "ETHUSDT"})

	storedBot := underTest.runsTheBot(t, bot)

	assert.Equal(t, string(position.SignalBuy), lastSentSignalOf(storedBot, "BTCUSDT"))
	assert.Empty(t, lastSentSignalOf(storedBot, "ETHUSDT"))
	require.Len(t, *underTest.appendedRunRecords, 2)
	assert.Equal(t, "ETHUSDT", (*underTest.appendedRunRecords)[1].Symbol)
	assert.Equal(t, "hold", (*underTest.appendedRunRecords)[1].Result)
}

// A symbol dropped while its round ran has nowhere to land, so only the symbols still watched are booked in.
func TestAMultiSymbolBotBooksOnlyTheSymbolsItStillWatches(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSourcesOn(sourcesBySymbol{
		"BTCUSDT": {position.SignalBuy, position.SignalBuy},
		"ETHUSDT": {position.SignalBuy, position.SignalBuy},
	})
	underTest.expectQueuedMessage(func(message string) { assert.Contains(t, message, "【買入】早盤突破 · BTCUSDT") })
	claimedBot := aDueBotWatching([2]string{"BTCUSDT", ""}, [2]string{"ETHUSDT", ""})
	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{claimedBot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(aDueBotWatching([2]string{"BTCUSDT", ""}), nil).Maybe()
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
	require.Len(t, *underTest.appendedRunRecords, 1)
	assert.Equal(t, "BTCUSDT", (*underTest.appendedRunRecords)[0].Symbol)
}

// The notice of a symbol halting is part of the round: if it cannot be queued, nothing of the round is kept.
func TestAMultiSymbolBotKeepsNothingOfARoundWhoseHaltNoticeCannotBeQueued(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSourcesOn(sourcesBySymbol{
		"BTCUSDT": {position.SignalHold, position.SignalHold},
		"ETHUSDT": {position.SignalBuy, position.SignalBuy},
	}, "ETHUSDT")
	*underTest.enqueueFailure = errors.New("the database went away")
	bot := aDueBotWatching([2]string{"BTCUSDT", ""}, [2]string{"ETHUSDT", ""})
	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{bot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).Return(bot, nil).Maybe()
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
	assert.Empty(t, underTest.queuedMessages())
	// Freed on its own so the bot is not kept from every replica until the claim runs out.
	assert.Contains(t, *underTest.releasedClaims, strategyBotID)
}

// A round pressed by hand on a stopped bot tries every symbol, halted ones too, so the owner can see whether a fix worked; nothing claims the other symbols carry on.
func TestARoundByHandOnAStoppedBotTriesEverySymbolAndTellsOfNoSymbolHalt(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSourcesOn(sourcesBySymbol{
		"BTCUSDT": {position.SignalBuy, position.SignalBuy},
		"ETHUSDT": {position.SignalBuy, position.SignalBuy},
	}, "BTCUSDT")
	underTest.expectQueuedMessage(func(message string) { assert.Contains(t, message, "【買入】早盤突破 · ETHUSDT") })
	stoppedBot := aDueBotWatching([2]string{"BTCUSDT", ""}, [2]string{"ETHUSDT", ""})
	stoppedBot.RunState = string(strategybot.StrategyBotStopped)
	stoppedBot.WatchedSymbols[1].HaltReason = string(strategybot.StrategyBotHaltScriptFailed)
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).Return(stoppedBot, nil).Maybe()
	storedBot := strategybot.StrategyBot{}
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, endedBot strategybot.StrategyBot) error {
			storedBot = endedBot

			return nil
		}).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunRoundNow(t.Context(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, runError)
	require.Len(t, *underTest.appendedRunRecords, 2)
	assert.Equal(t, string(position.SignalBuy), lastSentSignalOf(storedBot, "ETHUSDT"))
	ethereum, _ := storedBot.WatchedSymbol("ETHUSDT")
	assert.Empty(t, ethereum.HaltReason, "a symbol that concluded again is no longer halted")
	bitcoin, _ := storedBot.WatchedSymbol("BTCUSDT")
	assert.Equal(t, string(strategybot.StrategyBotHaltScriptFailed), bitcoin.HaltReason)
	assert.Equal(t, string(strategybot.StrategyBotStopped), storedBot.RunState)
	assert.Empty(t, storedBot.HaltReason)
	for _, queued := range underTest.queuedMessages() {
		assert.NotContains(t, queued.Text, "【標的停擺】")
	}
}

// The rules are read once a round, so every symbol runs the same version of each script.
func TestAMultiSymbolBotReadsEachScriptOnceARound(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	scriptReads := 0
	scriptReadsMutex := sync.Mutex{}
	underTest.strategyScriptRepository.EXPECT().FindOne(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			scriptReadsMutex.Lock()
			defer scriptReadsMutex.Unlock()
			scriptReads++

			return strategyscript.StrategyScript{
				ID: id, OwnerID: strategyBotOwnerID, Script: scriptOfStrategyScript(id), ResultType: "signal",
			}, nil
		}).Maybe()
	underTest.expectSourcesOn(sourcesBySymbol{
		"BTCUSDT": {position.SignalHold, position.SignalHold},
		"ETHUSDT": {position.SignalHold, position.SignalHold},
		"SOLUSDT": {position.SignalHold, position.SignalHold},
	})

	underTest.runsTheBot(t, aDueBotWatching([2]string{"BTCUSDT", ""}, [2]string{"ETHUSDT", ""}, [2]string{"SOLUSDT", ""}))

	assert.Equal(t, 2, scriptReads)
}

// runsTheContractRoundOf runs one scheduled round of this bot at 85000 with its two sources saying these, and hands back the bot as the round left it.
func (underTest strategyBotRunUnderTest) runsTheContractRoundOf(
	t *testing.T, bot strategybot.StrategyBot, firstSourceSignal position.SignalVo, secondSourceSignal position.SignalVo,
) strategybot.StrategyBot {
	underTest.makeTheRulesContract()
	underTest.expectContractSources(firstSourceSignal, secondSourceSignal)
	underTest.expectTheContractsLatestCandle("85000")
	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{bot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).Return(bot, nil).Maybe()
	leftBot := strategybot.StrategyBot{}
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, updated strategybot.StrategyBot) error {
			leftBot = updated
			return nil
		}).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)

	return leftBot
}

func TestASilencedBuyIsStillDecidedAndTraded(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectTheVenue(aContractSpecification(), nil, "")
	underTest.expectNoRoundMessage()
	bot := anAutoOrderingContractBot("")
	bot.ContractTradingMode = string(position.ContractTradingModeLongOnly)
	bot.MutesBuyNotification = true

	leftBot := underTest.runsTheContractRoundOf(t, bot, position.SignalBuy, position.SignalBuy)

	require.Len(t, *underTest.queuedAutoOrders, 1)
	assert.Equal(t, "long", (*underTest.queuedAutoOrders)[0].TargetPosition)
	require.Len(t, leftBot.WatchedSymbols, 1)
	assert.Equal(t, "buy", leftBot.WatchedSymbols[0].LastSentSignal)
	assert.Equal(t, "buy", leftBot.WatchedSymbols[0].LastOpinion)
}

func TestASilencedSignalStillHoldsBackItsRepeat(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectNoRoundMessage()
	bot := anAutoOrderingContractBot(string(position.SignalBuy))
	bot.ContractTradingMode = string(position.ContractTradingModeLongOnly)
	bot.MutesBuyNotification = true

	underTest.runsTheContractRoundOf(t, bot, position.SignalBuy, position.SignalBuy)

	assert.Empty(t, *underTest.queuedAutoOrders)
}

func TestReturningToHoldIsSaidOnce(t *testing.T) {
	testCases := []struct {
		name          string
		sendsHold     bool
		lastOpinion   string
		expectMessage bool
	}{
		{name: "back to holding after a buy", sendsHold: true, lastOpinion: "buy", expectMessage: true},
		{name: "first conclusion after a start", sendsHold: true, lastOpinion: "", expectMessage: true},
		{name: "still holding", sendsHold: true, lastOpinion: "hold", expectMessage: false},
		{name: "hold notification off", sendsHold: false, lastOpinion: "buy", expectMessage: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotRunUnderTest(t)
			if testCase.expectMessage {
				underTest.expectQueuedMessage(func(message string) {
					assert.Contains(t, message, "【回到持有】合約突破 · BTCUSDT 永續合約")
				})
			} else {
				underTest.expectNoRoundMessage()
			}
			bot := anAutoOrderingContractBot(string(position.SignalBuy))
			bot.SendsHoldNotification = testCase.sendsHold
			bot.WatchedSymbols[0].LastOpinion = testCase.lastOpinion

			leftBot := underTest.runsTheContractRoundOf(t, bot, position.SignalHold, position.SignalHold)

			assert.Empty(t, *underTest.queuedAutoOrders, "holding never trades")
			require.Len(t, leftBot.WatchedSymbols, 1)
			assert.Equal(t, "hold", leftBot.WatchedSymbols[0].LastOpinion)
			assert.Equal(t, "buy", leftBot.WatchedSymbols[0].LastSentSignal, "holding never moves the last sent signal")
			if testCase.expectMessage {
				require.Len(t, underTest.queuedMessages(), 1)
				assert.Equal(t, "hold", underTest.queuedMessages()[0].Signal)
			}
		})
	}
}

func TestABotAnnouncingNoConclusionStillTrades(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectTheVenue(aContractSpecification(), nil, "")
	underTest.expectNoRoundMessage()
	bot := anAutoOrderingContractBot(string(position.SignalSell))
	bot.ContractTradingMode = string(position.ContractTradingModeLongShort)
	bot.MutesBuyNotification = true
	bot.MutesSellNotification = true

	underTest.runsTheContractRoundOf(t, bot, position.SignalBuy, position.SignalBuy)

	require.Len(t, *underTest.queuedAutoOrders, 1)
}

// Facing both directions, a buy while short reverses: the message says go long and the order targets a long.
func TestABotFacingBothDirectionsReversesOnABuy(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectTheVenue(aContractSpecification(), nil, "")
	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "🟢【做多】合約突破 · BTCUSDT 永續合約")
	})
	bot := anAutoOrderingContractBot(string(position.SignalSell))
	bot.ContractTradingMode = string(position.ContractTradingModeLongShort)
	bot.WatchedSymbols[0].AutoOrderPositionDirection = "short"

	underTest.runsTheContractRoundOf(t, bot, position.SignalBuy, position.SignalBuy)

	require.Len(t, *underTest.queuedAutoOrders, 1)
	assert.Equal(t, "long", (*underTest.queuedAutoOrders)[0].TargetPosition)
}
