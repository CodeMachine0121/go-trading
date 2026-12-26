package application_test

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
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/kcandletest"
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
	strategyBotRunApplication               *application.StrategyBotRunApplication
	strategyBotRepository                   *mocks.MockIStrategyBotRepository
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
	appendedRunRecords *[]dto.StrategyBotRunRecordWriteDto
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

	strategyBotRepository := mocks.NewMockIStrategyBotRepository(controller)
	// 歷史寫入與這些測試無關，一律放行。
	strategyBotRunRecordRepository := mocks.NewMockIStrategyBotRunRecordRepository(controller)
	appendedRunRecords := []dto.StrategyBotRunRecordWriteDto{}
	appendFailure := error(nil)
	enqueueFailure := error(nil)
	strategyBotRunRecordRepository.EXPECT().
		Append(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, writeDto dto.StrategyBotRunRecordWriteDto) (int, error) {
			assert.True(t, isInsideTransaction(executionContext), "a round's history is written outside its transaction")
			if appendFailure != nil {
				return 0, appendFailure
			}
			appendedRunRecords = append(appendedRunRecords, writeDto)

			return bookedRunNumber, nil
		}).AnyTimes()
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	kCandleSummaryDayRepository := kcandle.NewMockKCandleSummaryDayRepository(controller)
	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(controller)
	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(controller)
	queue := newRoundMessageQueue(t)
	pendingMessageRepository := pendingmessage.NewMockPendingMessageRepository(controller)
	pendingMessageRepository.EXPECT().Enqueue(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, pendingMessage pendingmessage.PendingMessage) error {
			assert.True(t, isInsideTransaction(executionContext), "a round's message is queued outside its transaction")
			if enqueueFailure != nil {
				return enqueueFailure
			}
			queue.add(pendingMessage)

			return nil
		}).AnyTimes()
	// Booking a round in is one transaction; the mock runs it inline, so the real rollback is a storage test.
	transactionRepository := mocks.NewMockITransactionRepository(controller)
	bookedOnACancelledContext := false
	transactionRepository.EXPECT().Atomically(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
			if executionContext.Err() != nil {
				bookedOnACancelledContext = true
			}

			return work(context.WithValue(executionContext, insideTransaction{}, true))
		}).AnyTimes()
	// The locked read answers whatever the plain read is set up to answer in each test.
	strategyBotRepository.EXPECT().FindOneLocked(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, id uint) (entities.StrategyBot, error) {
			assert.True(t, isInsideTransaction(executionContext), "the bot is locked outside the round's transaction")

			return strategyBotRepository.FindOne(executionContext, id)
		}).AnyTimes()

	clockProxy := mocks.NewMockIClockProxy(controller)
	clockProxy.EXPECT().Now().Return(botRunNow).AnyTimes()

	// 讓測試能模擬「別的分身正在跑的時候按下去」。
	claimHeldElsewhere := false
	claimFailure := error(nil)
	strategyBotRepository.EXPECT().
		ClaimOne(gomock.Any(), strategyBotID, thisReplicaName, botRunNow, botRoundClaimedUntil).
		DoAndReturn(func(context.Context, uint, string, time.Time, time.Time) (bool, error) {
			if claimFailure != nil {
				return false, claimFailure
			}

			return !claimHeldElsewhere, nil
		}).AnyTimes()
	// Every round frees its claim when it is booked in, applied or not.
	releasedClaims := []uint{}
	strategyBotRepository.EXPECT().
		ReleaseRoundClaim(gomock.Any(), gomock.Any(), thisReplicaName).
		DoAndReturn(func(_ context.Context, id uint, _ string) error {
			releasedClaims = append(releasedClaims, id)

			return nil
		}).AnyTimes()

	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(controller)
	tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).AnyTimes()

	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(controller)
	publishedStrategyScriptIDs := map[uint]bool{}
	publishedStrategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, id uint) (strategyscript.PublishedStrategyScript, error) {
			if publishedStrategyScriptIDs[id] {
				return strategyscript.PublishedStrategyScript{StrategyScriptID: id}, nil
			}

			return strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished
		}).AnyTimes()

	tradingStrategy := aDueTradingStrategy()
	tradingStrategyFailure := error(nil)
	tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(controller)
	tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), botsTradingStrategyID).
		DoAndReturn(func(_ context.Context, _ uint) (tradingstrategy.TradingStrategy, error) {
			if tradingStrategyFailure != nil {
				return tradingstrategy.TradingStrategy{}, tradingStrategyFailure
			}

			return tradingStrategy, nil
		}).AnyTimes()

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
	contractIndicatorScriptProxy := indicator.NewMockContractIndicatorScriptProxy(controller)
	tradeHistoryProxy := contractorderflow.NewMockContractTradeHistoryProxy(controller)
	contractTradingSymbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(controller)
	contractMaintenanceMarginTierRepository := contractmarketdata.NewMockContractMaintenanceMarginTierRepository(controller)
	marketCatalog := market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}})
	queuedAutoOrders := []autoorder.ContractAutoOrder{}
	autoOrderEnqueueFailure := error(nil)
	contractAutoOrderRepository := autoorder.NewMockContractAutoOrderRepository(controller)
	contractAutoOrderRepository.EXPECT().Enqueue(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, contractAutoOrder autoorder.ContractAutoOrder) error {
			assert.True(t, isInsideTransaction(executionContext), "an auto order is queued outside its round's transaction")
			if autoOrderEnqueueFailure != nil {
				return autoOrderEnqueueFailure
			}
			queuedAutoOrders = append(queuedAutoOrders, contractAutoOrder)

			return nil
		}).AnyTimes()
	opaqueIdentifierProxy := user.NewMockOpaqueIdentifierProxy(controller)
	opaqueIdentifierProxy.EXPECT().Mint().Return(user.OpaqueIdentifierVo{Value: "round-link-1"}, nil).AnyTimes()

	return strategyBotRunUnderTest{
		strategyBotRunApplication: application.NewStrategyBotRunApplication(
			service.NewStrategyBotService(
				strategyBotRepository, strategyBotRunRecordRepository,
				contractTradingSymbolRepository, contractMaintenanceMarginTierRepository,
				contractFundingRateSettlementRepository, pendingMessageRepository, contractAutoOrderRepository, transactionRepository, clockProxy),
			tradingstrategy.NewTradingStrategyService(tradingStrategyRepository),
			strategyscript.NewStrategyScriptService(strategyScriptRepository, publishedStrategyScriptRepository),
			indicator.NewIndicatorCalculationService(
				kCandleRepository, kCandleSummaryDayRepository, tradingSymbolRepository, indicatorScriptProxy, clockProxy.Now,
				marketCatalog, queryMaxResults, nil),
			indicator.NewContractIndicatorCalculationService(
				kCandleContractRepository, kCandleContractSummaryDayRepository, contractFundingRateSettlementRepository,
				contractPositionStatisticRepository, contractIndicatorScriptProxy,
				contractorderflow.NewContractOrderFlowService(tradeHistoryProxy, clockProxy.Now, contractorderflow.NewContractOrderFlowMemory(1<<20)),
				clockProxy.Now,
				marketCatalog, queryMaxResults, nil),
			kcandle.NewKCandleService(
				kCandleRepository, kCandleSummaryDayRepository, tradingSymbolRepository, tradingSymbolRepository, clockProxy.Now, marketCatalog, queryMaxResults, nil),
			contractkcandle.NewKCandleContractService(
				kCandleContractRepository, kCandleContractSummaryDayRepository, contractTradingSymbolRepository, clockProxy.Now, marketCatalog, queryMaxResults, nil),
			service.NewTradeJournalLinkService(
				opaqueIdentifierProxy, nil, nil, "https://app.example.com"),
			clockProxy,
			thisReplicaName,
			4,
			time.Minute,
			botOrderFlowPreparationAllowance,
		),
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

func aDueBot(lastSentSignal string) entities.StrategyBot {
	return entities.StrategyBot{
		ID: strategyBotID, OwnerID: strategyBotOwnerID, Name: "早盤突破",
		WatchedSymbols: []entities.StrategyBotWatchedSymbol{
			{StrategyBotID: strategyBotID, Symbol: "BTCUSDT", LastSentSignal: lastSentSignal},
		},
		TradingStrategyID:      botsTradingStrategyID,
		TradingStrategy:        tradingstrategy.TradingStrategy{ID: botsTradingStrategyID, Name: "黃金交叉"},
		TriggerIntervalMinutes: 5,
		RunState:               string(vo.StrategyBotRunning),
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

	underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			return strategyscript.StrategyScript{
				ID: id, OwnerID: strategyBotOwnerID,
				Script: scriptOfStrategyScript(id), ResultType: "signal",
			}, nil
		}).AnyTimes()

	kcandletest.HoldingCandles(underTest.kCandleRepository, underTest.kCandleSummaryDayRepository, "BTCUSDT",
		[]kcandle.KCandle{kCandleAt(at(8, 10), "100"), kCandleAt(at(9, 10), "100")})

	underTest.indicatorScriptProxy.EXPECT().
		Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, script string, _ strategyscript.IndicatorResultTypeDomain,
			_ []kcandle.KCandleVo, _ strategyscript.StrategyScriptParametersDomain,
		) (map[string]indicator.IndicatorValueVo, error) {
			return map[string]indicator.IndicatorValueVo{
				position.SignalIndicatorKey: {Signal: signalsByScript[script]},
			}, nil
		}).AnyTimes()
}

func scriptOfStrategyScript(id uint) string {
	return fmt.Sprintf("the script of %d", id)
}

func TestStrategyBotRunApplicationSendsAConclusionThatChanged(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]entities.StrategyBot{aDueBot("")}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(aDueBot(""), nil).AnyTimes()
	underTest.kCandleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
		Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil)

	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "【買入】早盤突破 · BTCUSDT")
		assert.Contains(t, message, "64180.5")
	})

	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, bot entities.StrategyBot) error {
			assert.Equal(t, string(position.SignalBuy), bot.WatchedSymbols[0].LastSentSignal)
			assert.False(t, bot.WatchedSymbols[0].Conflicting)
			assert.Equal(t, botRunNow.Add(5*time.Minute), bot.NextRunAt)

			return nil
		})

	roundsRun, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())

	require.NoError(t, runError)
	assert.Equal(t, 1, roundsRun)
}

func TestStrategyBotRunApplicationSaysNothingWhenTheConclusionHasNotChanged(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]entities.StrategyBot{aDueBot(string(position.SignalBuy))}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(aDueBot(string(position.SignalBuy)), nil)
	underTest.strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).Return(nil)

	// A repeated conclusion is not resent, or a long-held condition would spam the owner.
	underTest.expectNoRoundMessage()

	_, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())

	require.NoError(t, runError)
	// The round is still booked in; only the message is left out.
	assert.Len(t, *underTest.appendedRunRecords, 1)
}

func TestStrategyBotRunApplicationMarksAConflictAndSaysNothing(t *testing.T) {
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

	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]entities.StrategyBot{conflictingBot}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(conflictingBot, nil)
	underTest.expectNoRoundMessage()

	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, bot entities.StrategyBot) error {
			assert.True(t, bot.WatchedSymbols[0].Conflicting)
			// No side is picked, and what it last said stands.
			assert.Equal(t, string(position.SignalBuy), bot.WatchedSymbols[0].LastSentSignal)
			assert.Equal(t, string(vo.StrategyBotRunning), bot.RunState)

			return nil
		})

	_, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

func TestStrategyBotRunApplicationHaltsForFailuresThatWillNeverFixThemselves(t *testing.T) {
	testCases := []struct {
		name                    string
		strategyScriptFound     strategyscript.StrategyScript
		strategyScriptFindError error
		expectedHaltReason      vo.StrategyBotHaltReasonVo
	}{
		{
			name:                    "a strategy script that can no longer be seen",
			strategyScriptFindError: strategyscript.StrategyScriptNotFound(9),
			expectedHaltReason:      vo.StrategyBotHaltStrategyScriptUnavailable,
		},
		{
			// A bot never runs someone else's rules, even ones they still publish.
			name: "a strategy script that belongs to someone else",
			strategyScriptFound: strategyscript.StrategyScript{
				ID: 9, OwnerID: strategyBotOwnerID + 1, Script: "the script", ResultType: "signal",
				Publication: &strategyscript.PublishedStrategyScript{StrategyScriptID: 9},
			},
			expectedHaltReason: vo.StrategyBotHaltStrategyScriptUnavailable,
		},
		{
			// Switched after the strategy was saved: the rules can no longer compute with it.
			name: "a strategy script switched to the chart",
			strategyScriptFound: strategyscript.StrategyScript{
				ID: 9, OwnerID: strategyBotOwnerID, Script: "the script", ResultType: "signal", Usage: "chart",
			},
			expectedHaltReason: vo.StrategyBotHaltStrategyScriptUnavailable,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotRunUnderTest(t)
			if testCase.strategyScriptFound.Publication != nil {
				underTest.publishedStrategyScriptIDs[testCase.strategyScriptFound.ID] = true
			}

			underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
				Return(testCase.strategyScriptFound, testCase.strategyScriptFindError).AnyTimes()
			underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
				Return([]entities.StrategyBot{aDueBot("")}, nil)
			underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
				Return(aDueBot(""), nil).AnyTimes()
			underTest.expectNoRoundMessage()

			underTest.strategyBotRepository.EXPECT().
				UpdateRunState(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, bot entities.StrategyBot) error {
					assert.Equal(t, string(vo.StrategyBotStopped), bot.RunState)
					assert.Equal(t, string(testCase.expectedHaltReason), bot.HaltReason)

					return nil
				})

			_, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())

			require.NoError(t, runError)
		})
	}
}

func TestStrategyBotRunApplicationHaltsWhenAScriptWillNotRun(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)

	underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			return strategyscript.StrategyScript{
				ID: id, OwnerID: strategyBotOwnerID,
				Script: scriptOfStrategyScript(id), ResultType: "signal",
			}, nil
		}).AnyTimes()
	kcandletest.HoldingCandles(underTest.kCandleRepository, underTest.kCandleSummaryDayRepository, "BTCUSDT",
		[]kcandle.KCandle{kCandleAt(at(8, 10), "100"), kCandleAt(at(9, 10), "100")})
	underTest.indicatorScriptProxy.EXPECT().
		Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, strategyscript.ErrIndicatorScriptFailed).AnyTimes()
	underTest.expectNoRoundMessage()

	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]entities.StrategyBot{aDueBot("")}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(aDueBot(""), nil).AnyTimes()
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, bot entities.StrategyBot) error {
			assert.Equal(t, string(vo.StrategyBotStopped), bot.RunState)
			assert.Equal(t, string(vo.StrategyBotHaltScriptFailed), bot.HaltReason)

			return nil
		})

	_, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

func TestStrategyBotRunApplicationKeepsRunningWhenTheCandlesAreNotThereYet(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)

	underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			return strategyscript.StrategyScript{
				ID: id, OwnerID: strategyBotOwnerID,
				Script: scriptOfStrategyScript(id), ResultType: "signal",
			}, nil
		}).AnyTimes()
	// No candles yet is a failure that fixes itself, so the bot waits.
	kcandletest.HoldingCandles(underTest.kCandleRepository, underTest.kCandleSummaryDayRepository, "BTCUSDT", nil)

	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]entities.StrategyBot{aDueBot(string(position.SignalBuy))}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(aDueBot(string(position.SignalBuy)), nil)
	underTest.expectNoRoundMessage()

	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, bot entities.StrategyBot) error {
			// Halting here would switch off every bot in the system each weekend.
			assert.Equal(t, string(vo.StrategyBotRunning), bot.RunState)
			assert.Empty(t, bot.HaltReason)
			assert.Equal(t, string(position.SignalBuy), bot.WatchedSymbols[0].LastSentSignal)

			return nil
		})

	_, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

func TestStrategyBotRunApplicationStillSendsWhenThereIsNoPriceToQuote(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]entities.StrategyBot{aDueBot("")}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(aDueBot(""), nil).AnyTimes()
	underTest.kCandleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
		Return(nil, errors.New("the database went away"))

	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "【買入】")
		assert.Contains(t, message, "讀不到這個交易標的的最新 K 線")
	})
	underTest.strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).Return(nil)

	_, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

func TestStrategyBotRunApplicationRunsNothingWhenNothingIsDue(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)

	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]entities.StrategyBot{}, nil)

	roundsRun, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())

	require.NoError(t, runError)
	assert.Equal(t, 0, roundsRun)
}

func TestStrategyBotRunApplicationReportsAFailedScan(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)

	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return(nil, errors.New("the database went away"))

	_, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())

	assert.Error(t, runError)
}

func TestStrategyBotRunApplicationSkipsARoundWhoseStoredConditionNoLongerReads(t *testing.T) {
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

	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]entities.StrategyBot{brokenBot}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(brokenBot, nil)
	underTest.expectNoRoundMessage()
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, bot entities.StrategyBot) error {
			assert.Equal(t, string(vo.StrategyBotRunning), bot.RunState)
			assert.Empty(t, bot.HaltReason)

			return nil
		})

	_, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

func TestStrategyBotRunApplicationCarriesOnWhenARoundCannotBeBookedIn(t *testing.T) {
	testCases := []struct {
		name    string
		arrange func(underTest strategyBotRunUnderTest)
	}{
		{
			name: "the bot cannot be read back to record the round",
			arrange: func(underTest strategyBotRunUnderTest) {
				underTest.expectSources(position.SignalHold, position.SignalHold)
				underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
					Return(entities.StrategyBot{}, errors.New("the database went away"))
			},
		},
		{
			name: "the round cannot be written back",
			arrange: func(underTest strategyBotRunUnderTest) {
				underTest.expectSources(position.SignalHold, position.SignalHold)
				underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
					Return(aDueBot(""), nil).AnyTimes()
				underTest.strategyBotRepository.EXPECT().
					UpdateRunState(gomock.Any(), gomock.Any()).
					Return(errors.New("the database went away"))
			},
		},
		{
			name: "a halt cannot be written back",
			arrange: func(underTest strategyBotRunUnderTest) {
				underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
					Return(strategyscript.StrategyScript{}, strategyscript.StrategyScriptNotFound(9)).AnyTimes()
				underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
					Return(aDueBot(""), nil).AnyTimes()
				underTest.strategyBotRepository.EXPECT().
					UpdateRunState(gomock.Any(), gomock.Any()).
					Return(errors.New("the database went away"))
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotRunUnderTest(t)
			underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
				Return([]entities.StrategyBot{aDueBot("")}, nil)
			testCase.arrange(underTest)

			// A failed record is that bot's problem; the scan must not give up on the others.
			roundsRun, runError := underTest.strategyBotRunApplication.RunDueRounds(
				context.Background())

			require.NoError(t, runError)
			assert.Equal(t, 1, roundsRun)
		})
	}
}

func TestStrategyBotRunApplicationSkipsARoundWhoseStoredSellConditionNoLongerReads(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	brokenBot := aDueBot("")
	underTest.tradingStrategy.ConditionNodes = []tradingstrategy.TradingStrategyConditionNode{
		{ID: 10, TradingStrategyID: botsTradingStrategyID, Side: "buy",
			SourceLabel: "A", ExpectedSignal: string(position.SignalBuy)},
		{ID: 13, TradingStrategyID: botsTradingStrategyID, Side: "sell",
			SourceLabel: "Z", ExpectedSignal: string(position.SignalSell)},
	}

	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]entities.StrategyBot{brokenBot}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(brokenBot, nil)
	underTest.expectNoRoundMessage()
	underTest.strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).Return(nil)

	_, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

func TestStrategyBotRunApplicationStillSendsWhenNoCandleIsStoredAtAll(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]entities.StrategyBot{aDueBot("")}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(aDueBot(""), nil).AnyTimes()
	underTest.kCandleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
		Return([]kcandle.KCandle{}, nil)

	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "【買入】")
		assert.Contains(t, message, "讀不到這個交易標的的最新 K 線")
	})
	underTest.strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).Return(nil)

	_, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

func TestStrategyBotRunApplicationReadsEachSourceAtItsOwnCoarseness(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)

	underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			return strategyscript.StrategyScript{
				ID: id, OwnerID: strategyBotOwnerID,
				Script: scriptOfStrategyScript(id), ResultType: "signal",
			}, nil
		}).AnyTimes()
	underTest.indicatorScriptProxy.EXPECT().
		Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(map[string]indicator.IndicatorValueVo{
			position.SignalIndicatorKey: {Signal: position.SignalHold},
		}, nil).AnyTimes()

	// Each source stops at the start of its current interval: hourly at 09:00, five-minute at 09:15.
	cutoffs := make(chan time.Time, 8)
	underTest.kCandleRepository.EXPECT().
		FindLatestBefore(gomock.Any(), "BTCUSDT", gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, _ string, cutoffTime time.Time, _ int,
		) ([]kcandle.KCandle, error) {
			cutoffs <- cutoffTime

			return []kcandle.KCandle{kCandleAt(at(9, 10), "100")}, nil
		}).AnyTimes()
	underTest.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, _ int) ([]kcandle.KCandle, error) {
			cutoffs <- query.EndTime().Add(time.Microsecond)

			return []kcandle.KCandle{kCandleAt(at(8, 10), "100")}, nil
		}).AnyTimes()

	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]entities.StrategyBot{aDueBot("")}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(aDueBot(""), nil).AnyTimes()
	underTest.strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).Return(nil)

	_, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())
	require.NoError(t, runError)

	close(cutoffs)
	readCutoffs := map[time.Time]bool{}
	for cutoff := range cutoffs {
		readCutoffs[cutoff.UTC()] = true
	}

	assert.True(t, readCutoffs[at(9, 0)], "the hourly source should stop at the top of the hour")
	assert.True(t, readCutoffs[at(9, 15)], "the five-minute source should stop at 09:15")
}

func TestStrategyBotRunApplicationSaysNothingForABotDeletedMidRound(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]entities.StrategyBot{aDueBot("")}, nil)
	// 這一輪算完之後機器人已被刪除。
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(entities.StrategyBot{}, domains.StrategyBotNotFound(strategyBotID)).AnyTimes()
	// The message is composed before the round is booked in; booking is where a changed bot is caught.
	underTest.kCandleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
		Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil).AnyTimes()

	underTest.expectNoRoundMessage()

	_, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

func TestStrategyBotRunApplicationDoesNotUndoARestartThatHappenedMidRound(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	// 這一輪開始後擁有者停了又啟動，NextRunAt 被設成現在、上次訊號被清空。
	restarted := aDueBot("")
	restarted.NextRunAt = botRunNow

	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]entities.StrategyBot{aDueBot("")}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(restarted, nil).AnyTimes()
	// The message is composed before the round is booked in; booking is where a changed bot is caught.
	underTest.kCandleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
		Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil).AnyTimes()

	// 寫回會推遲剛啟動的第一輪並復活被清空的上次訊號，所以一個字都不寫。
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(gomock.Any(), gomock.Any()).Times(0)
	underTest.expectNoRoundMessage()

	_, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

func TestStrategyBotRunApplicationRunsARoundByHandDownTheSamePath(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(aDueBot(""), nil).AnyTimes()
	underTest.kCandleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
		Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil).AnyTimes()

	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "【買入】")
	})
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(gomock.Any(), gomock.Any()).Return(nil)

	_, runError := underTest.strategyBotRunApplication.RunRoundNow(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, runError)
}

func TestStrategyBotRunApplicationRunsAStoppedBotByHand(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	stoppedBot := aDueBot("")
	stoppedBot.RunState = string(vo.StrategyBotStopped)

	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(stoppedBot, nil).AnyTimes()
	underTest.kCandleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
		Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil).AnyTimes()
	underTest.expectQueuedMessage(func(string) {})

	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, updated entities.StrategyBot) error {
			// 手動跑一輪不會啟動它。
			assert.Equal(t, string(vo.StrategyBotStopped), updated.RunState)

			return nil
		})

	_, runError := underTest.strategyBotRunApplication.RunRoundNow(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, runError)
}

func TestStrategyBotRunApplicationRefusesAHandPressedRoundWhileOneIsInFlight(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(aDueBot(""), nil).AnyTimes()
	*underTest.claimHeldElsewhere = true

	_, runError := underTest.strategyBotRunApplication.RunRoundNow(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.ErrorIs(t, runError, domains.ErrStrategyBotAlreadyRunningARound)
}

func TestStrategyBotRunApplicationRefusesToRunSomebodyElsesBotByHand(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(aDueBot(""), nil)

	_, runError := underTest.strategyBotRunApplication.RunRoundNow(
		context.Background(), strategyBotOwnerID+99, strategyBotID)

	require.ErrorIs(t, runError, domains.ErrStrategyBotNotFound)
}

// A bot whose rules are gone halts rather than skips, since waiting fixes nothing.
func TestStrategyBotRunApplicationHaltsABotWhoseRulesAreGone(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)

	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]entities.StrategyBot{aDueBot("")}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(aDueBot(""), nil)
	*underTest.tradingStrategyFailure = tradingstrategy.TradingStrategyNotFound(botsTradingStrategyID)
	// The halt message names its reason.
	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "那一份交易策略找不到了")
	})
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, bot entities.StrategyBot) error {
			assert.Equal(t, string(vo.StrategyBotStopped), bot.RunState)
			assert.Equal(t, string(vo.StrategyBotHaltTradingStrategyUnavailable), bot.HaltReason)

			return nil
		})

	_, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

// aPositionPlannedDueBot stakes 10% of 50000 with a 3% stop loss and 5% take profit.
func aPositionPlannedDueBot() entities.StrategyBot {
	bot := aDueBot("")
	bot.PositionPlanCapital = decimal.NewFromInt(50000)
	bot.PositionPlanSizingMode = string(position.PositionSizingModePercentage)
	bot.PositionPlanSizingValue = decimal.NewFromInt(10)
	bot.PositionPlanStopLossPercentage = decimal.NewFromInt(3)
	bot.PositionPlanTakeProfitPercentage = decimal.NewFromInt(5)

	return bot
}

// The planned figures reach both the message and the history, computed once so they cannot disagree.
func TestStrategyBotRunApplicationSuggestsAPositionAndRemembersIt(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)

	plannedBot := aPositionPlannedDueBot()
	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]entities.StrategyBot{plannedBot}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(plannedBot, nil).AnyTimes()
	underTest.kCandleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
		Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil)

	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "開倉金額 5000")
		assert.Contains(t, message, "止損 62255.085（往下，虧 150）")
		assert.Contains(t, message, "止盈 67389.525（往上，賺 250）")
		assert.Contains(t, message, "這個系統不下單")
		assert.Contains(t, message, "回測要算進止損止盈，重演時把這兩個距離填上")
	})

	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(gomock.Any(), gomock.Any()).Return(nil)

	_, runError := underTest.strategyBotRunApplication.RunDueRounds(t.Context())

	require.NoError(t, runError)
	require.Len(t, *underTest.appendedRunRecords, 1)
	recorded := (*underTest.appendedRunRecords)[0]
	require.True(t, recorded.HasPositionPlan)
	assert.Equal(t, "5000", recorded.PositionPlan.Stake.String())
	assert.Equal(t, "62255.085", recorded.PositionPlan.StopLossPrice.String())
	assert.Equal(t, "67389.525", recorded.PositionPlan.TakeProfitPrice.String())
}

// A spot bot's buy or exit carries a link to the spot journal, and the round remembers the price the link prefills.
func TestStrategyBotRunApplicationLinksASpotRoundToTheSpotJournal(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)
	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]entities.StrategyBot{aDueBot("")}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(aDueBot(""), nil).AnyTimes()
	underTest.kCandleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
		Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil)
	underTest.expectQueuedMessage(func(message string) {
		assert.True(t, strings.HasSuffix(message,
			"\n\n📝 記到交易日誌：https://app.example.com/spot-trade-journal/new?journalLink=round-link-1"+
				"\n\n🔖 Run 52"), message)
		assert.Contains(t, message, "【買入】早盤突破 · BTCUSDT")
	})
	underTest.strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).Return(nil)

	_, runError := underTest.strategyBotRunApplication.RunDueRounds(t.Context())

	require.NoError(t, runError)
	require.Len(t, *underTest.appendedRunRecords, 1)
	recorded := (*underTest.appendedRunRecords)[0]
	assert.Equal(t, "round-link-1", recorded.JournalLinkIdentifier)
	assert.Equal(t, "64180.5", recorded.ReferencePrice.Decimal.String())
}

// A spot bot's auto-order switch has no effect yet: switched on, it still only speaks, exactly once, through Telegram.
func TestStrategyBotRunApplicationSpotBotStillOnlySpeaksWithAutoOrderSwitchedOn(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)
	switchedOnBot := aDueBot("")
	switchedOnBot.AutoOrderEnabled = true

	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]entities.StrategyBot{switchedOnBot}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(switchedOnBot, nil).AnyTimes()
	underTest.kCandleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
		Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil)
	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "【買入】早盤突破 · BTCUSDT")
	})
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, bot entities.StrategyBot) error {
			assert.Equal(t, string(position.SignalBuy), bot.WatchedSymbols[0].LastSentSignal)

			return nil
		})

	roundsRun, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())

	require.NoError(t, runError)
	assert.Equal(t, 1, roundsRun)
	assert.Empty(t, *underTest.queuedAutoOrders)
}

func TestStrategyBotRunApplicationFreesTheClaimOfEveryRoundItBooks(t *testing.T) {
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
			underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
				Return([]entities.StrategyBot{aDueBot("")}, nil)
			underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
				Return(storedBot, nil).AnyTimes()
			underTest.strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()

			_, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())

			require.NoError(t, runError)
			assert.Equal(t, []uint{strategyBotID}, *underTest.releasedClaims)
		})
	}
}

func TestStrategyBotRunApplicationQueuesAChangedConclusionWithTheRound(t *testing.T) {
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
				ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
				Return([]entities.StrategyBot{dueBot}, nil)
			underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).Return(dueBot, nil).AnyTimes()
			underTest.kCandleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
				Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil)
			underTest.expectQueuedMessage(func(message string) {
				assert.Contains(t, message, "【買入】早盤突破 · BTCUSDT")
				assert.True(t, strings.HasSuffix(message, "\n\n🔖 Run 52"), message)
			})
			underTest.strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, bot entities.StrategyBot) error {
					assert.Equal(t, string(position.SignalBuy), bot.WatchedSymbols[0].LastSentSignal)

					return nil
				})

			_, runError := underTest.strategyBotRunApplication.RunDueRounds(t.Context())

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

func TestStrategyBotRunApplicationQueuesNothingWhenTheRoundCannotBeKept(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalBuy, position.SignalBuy)
	underTest.strategyBotRepository.EXPECT().
		ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]entities.StrategyBot{aDueBot("")}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).Return(aDueBot(""), nil).AnyTimes()
	underTest.kCandleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
		Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil)
	underTest.strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).
		Return(errors.New("the database went away"))
	// No queued message is expected: the queue's check at the end of the test fails on any.

	_, runError := underTest.strategyBotRunApplication.RunDueRounds(t.Context())

	require.NoError(t, runError)
	assert.Empty(t, *underTest.appendedRunRecords)
}

func TestStrategyBotRunApplicationQueuesTheHaltNoticeWithTheRoundThatHaltedIt(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.strategyBotRepository.EXPECT().
		ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]entities.StrategyBot{aDueBot("")}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).Return(aDueBot(""), nil)
	*underTest.tradingStrategyFailure = tradingstrategy.TradingStrategyNotFound(botsTradingStrategyID)
	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "那一份交易策略找不到了")
	})
	underTest.strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).Return(nil)

	_, runError := underTest.strategyBotRunApplication.RunDueRounds(t.Context())

	require.NoError(t, runError)
	queued := underTest.queuedMessages()
	require.Len(t, queued, 1)
	assert.Equal(t, string(pendingmessage.PendingMessageLifecycle), queued[0].Kind)
	assert.Nil(t, queued[0].RoundDueAt)
}

func TestStrategyBotRunApplicationReportsARoundItCouldNotBookIn(t *testing.T) {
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
				ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
				Return([]entities.StrategyBot{aDueBot("")}, nil)
			underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).Return(aDueBot(""), nil).AnyTimes()
			underTest.strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).Return(nil)
			if testCase.haltRules {
				*underTest.tradingStrategyFailure = tradingstrategy.TradingStrategyNotFound(botsTradingStrategyID)
			} else {
				underTest.expectSources(position.SignalBuy, position.SignalBuy)
				underTest.kCandleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
					Return([]kcandle.KCandle{kCandleAt(at(9, 10), "64180.5")}, nil)
			}
			if testCase.failAppend {
				*underTest.appendFailure = errors.New("history unavailable")
			}
			if testCase.failEnqueue {
				*underTest.enqueueFailure = errors.New("queue unavailable")
			}

			_, runError := underTest.strategyBotRunApplication.RunDueRounds(t.Context())

			// The round counts as not booked: nothing it wanted to say is left queued, and its claim is freed on its own.
			require.NoError(t, runError)
			assert.Empty(t, underTest.queuedMessages())
			assert.Equal(t, []uint{strategyBotID}, *underTest.releasedClaims)
		})
	}
}

func TestStrategyBotRunApplicationReportsAHandPressedRoundItCouldNotClaim(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).Return(aDueBot(""), nil)
	*underTest.claimFailure = errors.New("the database went away")

	_, runError := underTest.strategyBotRunApplication.RunRoundNow(t.Context(), strategyBotOwnerID, strategyBotID)

	require.Error(t, runError)
	assert.NotErrorIs(t, runError, domains.ErrStrategyBotAlreadyRunningARound)
}

func TestStrategyBotRunApplicationBooksAHandPressedRoundTheCallerGaveUpOn(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSources(position.SignalHold, position.SignalHold)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).Return(aDueBot(""), nil).AnyTimes()
	underTest.strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
	requestContext, giveUp := context.WithCancel(t.Context())
	giveUp()

	_, _ = underTest.strategyBotRunApplication.RunRoundNow(requestContext, strategyBotOwnerID, strategyBotID)

	assert.False(t, *underTest.bookedOnACancelledContext,
		"the round must be booked on its own deadline, or its claim would be kept from every replica")
	assert.Equal(t, []uint{strategyBotID}, *underTest.releasedClaims)
}
