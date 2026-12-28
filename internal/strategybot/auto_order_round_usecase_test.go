package strategybot_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// anAutoOrderingContractBot is a running contract bot with auto order on and a plan whose
// suggestion at 85000 is 0.002: 60 of margin at 3 times leverage is 180 of notional,
// stepped down to the contract's 0.001.
func anAutoOrderingContractBot(lastSentSignal string) strategybot.StrategyBot {
	bot := aDueContractBot(lastSentSignal)
	bot.AutoOrderEnabled = true
	bot.PositionPlanCapital = decimal.NewFromInt(60)
	bot.PositionPlanLeverage = decimal.NewFromInt(3)
	bot.PositionPlanStopLossPercentage = decimal.RequireFromString("1.5")
	bot.PositionPlanTakeProfitPercentage = decimal.NewFromInt(3)

	return bot
}

// runsAContractRound runs one scheduled round of this bot at 85000, its conclusion set by the
// two sources, and expects it to say something.
func (s strategyBotRunUnderTest) runsAContractRound(
	t *testing.T, bot strategybot.StrategyBot, tradingMode position.ContractTradingModeVo,
	firstSourceSignal position.SignalVo, secondSourceSignal position.SignalVo,
) {
	s.makeTheRulesContract()
	bot.ContractTradingMode = string(tradingMode)
	s.expectContractSources(firstSourceSignal, secondSourceSignal)
	s.expectTheContractsLatestCandle("85000")
	s.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{bot}, nil).Once()
	s.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).Return(bot, nil).Maybe()
	s.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()
	s.expectQueuedMessage(func(string) {})

	_, err := s.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, err)
}

func TestStrategyBotRoundUseCase_ARoundThatChangesItsConclusionQueuesAnAutoOrderFromItsOwnPlan(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectTheVenue(aContractSpecification(), nil, "")

	bot := anAutoOrderingContractBot(string(position.SignalSell))
	bot.AutoOrderEntrySlippageTolerancePercentage = decimal.RequireFromString("0.2")

	underTest.runsAContractRound(t, bot, position.ContractTradingModeLongOnly, position.SignalBuy, position.SignalBuy)

	require.Len(t, *underTest.queuedAutoOrders, 1)
	queued := (*underTest.queuedAutoOrders)[0]
	assertFigure(t, "85000", queued.ReferencePrice)
	assert.True(t, queued.EntrySlippageTolerancePercentage.Equal(decimal.RequireFromString("0.2")))
	require.NotNil(t, queued.EntryFillDeadline)
	assert.Equal(t, botRunNow.Add(time.Duration(bot.TriggerIntervalMinutes)*time.Minute), *queued.EntryFillDeadline)
	assert.Equal(t, strategyBotID, queued.StrategyBotID)
	assert.Equal(t, strategyBotOwnerID, queued.OwnerUserID)
	assert.Equal(t, "BTCUSDT", queued.Symbol)
	assert.Equal(t, "long", queued.TargetPosition)
	require.True(t, queued.OpenQuantity.Valid)
	assert.True(t, queued.OpenQuantity.Decimal.Equal(decimal.RequireFromString("0.002")), "開倉數量 %s", queued.OpenQuantity.Decimal)
	assert.True(t, queued.Leverage.Equal(decimal.NewFromInt(3)))
	assert.True(t, queued.StopLossPercentage.Equal(decimal.RequireFromString("1.5")))
	assert.True(t, queued.TakeProfitPercentage.Equal(decimal.NewFromInt(3)))
	assert.Equal(t, botRunNow.Add(2*time.Minute), queued.ExpiresAt)
	assert.Equal(t, string(autoorder.ContractAutoOrderReady), queued.Status)
	assert.Equal(t, bookedRunNumber, queued.RunNumber)
}

func TestStrategyBotRoundUseCase_ARoundThatRepeatsItsConclusionQueuesNoAutoOrder(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.makeTheRulesContract()
	underTest.expectContractSources(position.SignalBuy, position.SignalBuy)
	underTest.expectTheContractsLatestCandle("85000")
	bot := anAutoOrderingContractBot(string(position.SignalBuy))
	bot.ContractTradingMode = string(position.ContractTradingModeLongOnly)
	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{bot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).Return(bot, nil).Maybe()
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()
	underTest.expectNoRoundMessage()

	_, err := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, err)
	assert.Empty(t, *underTest.queuedAutoOrders)
}

func TestStrategyBotRoundUseCase_ABotWithAutoOrderOffOnlySpeaks(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectTheVenue(aContractSpecification(), nil, "")
	bot := anAutoOrderingContractBot(string(position.SignalSell))
	bot.AutoOrderEnabled = false

	underTest.runsAContractRound(t, bot, position.ContractTradingModeLongOnly, position.SignalBuy, position.SignalBuy)

	assert.Len(t, underTest.queuedMessages(), 1)
	assert.Empty(t, *underTest.queuedAutoOrders)
}

func TestStrategyBotRoundUseCase_AStoppedBotRunByHandNeverOrders(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.makeTheRulesContract()
	underTest.expectContractSources(position.SignalBuy, position.SignalBuy)
	underTest.expectTheContractsLatestCandle("85000")
	underTest.expectTheVenue(aContractSpecification(), nil, "")
	stoppedBot := anAutoOrderingContractBot(string(position.SignalSell))
	stoppedBot.ContractTradingMode = string(position.ContractTradingModeLongOnly)
	stoppedBot.RunState = string(strategybot.StrategyBotStopped)
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).Return(stoppedBot, nil).Maybe()
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()
	underTest.expectQueuedMessage(func(string) {})

	_, err := underTest.strategyBotRoundUseCase.RunRoundNow(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, err)
	assert.Empty(t, *underTest.queuedAutoOrders)
}

func TestStrategyBotRoundUseCase_ARunningBotRunByHandOrdersLikeAScheduledRound(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.makeTheRulesContract()
	underTest.expectContractSources(position.SignalBuy, position.SignalBuy)
	underTest.expectTheContractsLatestCandle("85000")
	underTest.expectTheVenue(aContractSpecification(), nil, "")
	runningBot := anAutoOrderingContractBot(string(position.SignalSell))
	runningBot.ContractTradingMode = string(position.ContractTradingModeLongOnly)
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).Return(runningBot, nil).Maybe()
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()
	underTest.expectQueuedMessage(func(string) {})

	_, err := underTest.strategyBotRoundUseCase.RunRoundNow(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, err)
	require.Len(t, *underTest.queuedAutoOrders, 1)
	queued := (*underTest.queuedAutoOrders)[0]
	assert.Equal(t, "long", queued.TargetPosition)
	assert.True(t, queued.OpenQuantity.Decimal.Equal(decimal.RequireFromString("0.002")))
}

func TestStrategyBotRoundUseCase_ABotWithoutAPositionPlanQueuesAnOrderThatOpensNothing(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	bot := anAutoOrderingContractBot(string(position.SignalSell))
	bot.PositionPlanCapital = decimal.Zero

	underTest.runsAContractRound(t, bot, position.ContractTradingModeLongOnly, position.SignalBuy, position.SignalBuy)

	require.Len(t, *underTest.queuedAutoOrders, 1)
	queued := (*underTest.queuedAutoOrders)[0]
	assert.Equal(t, "long", queued.TargetPosition)
	assert.False(t, queued.OpenQuantity.Valid)
	assert.Equal(t, "沒有部位規劃，不下單", queued.NoOpenReason)
}

func TestStrategyBotRoundUseCase_ARoundTheVenueWouldRefuseQueuesAnOrderThatOpensNothing(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectTheVenue(aContractSpecification(), nil, "")
	bot := anAutoOrderingContractBot(string(position.SignalSell))
	bot.PositionPlanCapital = decimal.NewFromInt(1)
	bot.PositionPlanLeverage = decimal.NewFromInt(1)

	underTest.runsAContractRound(t, bot, position.ContractTradingModeLongOnly, position.SignalBuy, position.SignalBuy)

	require.Len(t, *underTest.queuedAutoOrders, 1)
	queued := (*underTest.queuedAutoOrders)[0]
	assert.False(t, queued.OpenQuantity.Valid)
	assert.True(t, strings.HasPrefix(queued.NoOpenReason, "交易所不收這一筆"), queued.NoOpenReason)
}

func TestStrategyBotRoundUseCase_TheTargetOfAQueuedOrderFollowsTheTradingMode(t *testing.T) {
	testCases := []struct {
		name           string
		tradingMode    position.ContractTradingModeVo
		lastSent       position.SignalVo
		expectedTarget string
		opensSomething bool
	}{
		{name: "只做多時賣出是平多", tradingMode: position.ContractTradingModeLongOnly, lastSent: position.SignalBuy,
			expectedTarget: "flat"},
		{name: "只做空時賣出是做空", tradingMode: position.ContractTradingModeShortOnly, lastSent: position.SignalBuy,
			expectedTarget: "short", opensSomething: true},
		{name: "多空反手時賣出是做空", tradingMode: position.ContractTradingModeLongShort, lastSent: position.SignalBuy,
			expectedTarget: "short", opensSomething: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotRunUnderTest(t)
			if testCase.opensSomething {
				underTest.expectTheVenue(aContractSpecification(), nil, "")
			}

			underTest.runsAContractRound(t, anAutoOrderingContractBot(string(testCase.lastSent)),
				testCase.tradingMode, position.SignalSell, position.SignalSell)

			require.Len(t, *underTest.queuedAutoOrders, 1)
			queued := (*underTest.queuedAutoOrders)[0]
			assert.Equal(t, testCase.expectedTarget, queued.TargetPosition)
			assert.Equal(t, testCase.opensSomething, queued.OpenQuantity.Valid)
			if !testCase.opensSomething {
				assert.Empty(t, queued.NoOpenReason)
			}
		})
	}
}

func TestStrategyBotRoundUseCase_ARoundWhoseTradingModeCannotBeReadQueuesNoAutoOrder(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)

	underTest.runsAContractRound(t, anAutoOrderingContractBot(string(position.SignalSell)),
		position.ContractTradingModeVo("sideways"), position.SignalBuy, position.SignalBuy)

	assert.Empty(t, *underTest.queuedAutoOrders)
}

func TestStrategyBotRoundUseCase_ABotLeftAtNoLeverageQueuesOrdersAtOneTimes(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	bot := anAutoOrderingContractBot(string(position.SignalSell))
	bot.PositionPlanCapital = decimal.Zero
	bot.PositionPlanLeverage = decimal.Zero

	underTest.runsAContractRound(t, bot, position.ContractTradingModeLongOnly, position.SignalBuy, position.SignalBuy)

	require.Len(t, *underTest.queuedAutoOrders, 1)
	assert.True(t, (*underTest.queuedAutoOrders)[0].Leverage.Equal(decimal.NewFromInt(1)))
}

func TestStrategyBotRoundUseCase_ARoundThatCannotOpenSaysWhyInTheMessagesWords(t *testing.T) {
	smallestNotional := aContractSpecification()
	smallestNotional.MinimumNotional = decimal.NewNullDecimal(decimal.NewFromInt(200))
	twoTimesAtMost := []contractmarketdata.ContractMaintenanceMarginTier{{
		Symbol: "BTCUSDT", Tier: 1, NotionalCap: decimal.NewFromInt(1000000),
		MaintenanceMarginRate: decimal.RequireFromString("0.004"), MaximumLeverage: 2,
	}}

	testCases := []struct {
		name           string
		venue          func(underTest strategyBotRunUnderTest)
		shapeTheBot    func(bot *strategybot.StrategyBot)
		expectedReason string
		reasonPrefix   bool
	}{
		{name: "部位資金不足",
			venue: func(strategyBotRunUnderTest) {},
			shapeTheBot: func(bot *strategybot.StrategyBot) {
				bot.PositionPlanCapital = decimal.NewFromInt(1000)
				bot.PositionPlanSizingMode = string(position.PositionSizingModeFixedAmount)
				bot.PositionPlanSizingValue = decimal.NewFromInt(2000)
			},
			expectedReason: "部位資金不足，押不下 2000，不下單"},
		{name: "讀不到交易規格",
			venue: func(underTest strategyBotRunUnderTest) {
				underTest.expectTheVenue(tradingsymbol.ContractTradingSymbol{}, nil, "")
			},
			shapeTheBot:    func(*strategybot.StrategyBot) {},
			expectedReason: "這個合約標的還沒有交易規格，算不出下單數量，不下單"},
		{name: "名目低於最小名目",
			venue: func(underTest strategyBotRunUnderTest) {
				underTest.expectTheVenue(smallestNotional, nil, "")
			},
			shapeTheBot:    func(*strategybot.StrategyBot) {},
			expectedReason: "交易所不收這一筆：名目 170 低於最小名目 200"},
		{name: "那一級最高槓桿",
			venue: func(underTest strategyBotRunUnderTest) {
				underTest.expectTheVenue(aContractSpecification(), twoTimesAtMost, "")
			},
			shapeTheBot:    func(*strategybot.StrategyBot) {},
			expectedReason: "交易所不收這一筆：名目 170 那一級最高只能開 2 倍"},
		{name: "倉位大小模式讀不懂",
			venue: func(strategyBotRunUnderTest) {},
			shapeTheBot: func(bot *strategybot.StrategyBot) {
				bot.PositionPlanSizingMode = "everything"
			},
			expectedReason: "這一輪算不出建議部位，不下單"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotRunUnderTest(t)
			testCase.venue(underTest)
			bot := anAutoOrderingContractBot(string(position.SignalSell))
			testCase.shapeTheBot(&bot)

			underTest.runsAContractRound(t, bot, position.ContractTradingModeLongOnly, position.SignalBuy, position.SignalBuy)

			require.Len(t, *underTest.queuedAutoOrders, 1)
			queued := (*underTest.queuedAutoOrders)[0]
			assert.False(t, queued.OpenQuantity.Valid)
			assert.Equal(t, testCase.expectedReason, queued.NoOpenReason)
		})
	}
}

func assertFigure(t *testing.T, expected string, figure decimal.NullDecimal) {
	t.Helper()
	require.True(t, figure.Valid, "expected %s, got nothing", expected)
	assert.True(t, figure.Decimal.Equal(decimal.RequireFromString(expected)), "expected %s, got %s", expected, figure.Decimal)
}

// A round whose auto order cannot be queued is not booked at all, so the order is never silently lost while the round
// looks done.
func TestStrategyBotRoundBookingUseCase_RecordRoundFailsWhenItsAutoOrderCannotBeQueued(t *testing.T) {
	dueAt := time.Date(2026, 10, 4, 6, 30, 0, 0, time.UTC)
	runningBot := strategybot.StrategyBot{
		ID: 3, OwnerID: 7, Name: "合約突破", RunState: string(strategybot.StrategyBotRunning),
		WatchedSymbols: []strategybot.StrategyBotWatchedSymbol{{StrategyBotID: 3, Symbol: "BTCUSDT"}},
		MarketDataKind: string(market.MarketDataKindContractKCandle), AutoOrderEnabled: true,
		TriggerIntervalMinutes: 5, NextRunAt: dueAt,
	}

	strategyBotRepository := strategybot.NewMockStrategyBotRepository(t)
	strategyBotRepository.EXPECT().FindByIDLocked(mock.Anything, uint(3)).Return(runningBot, nil).Once()
	strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()
	strategyBotRunRecordRepository := strategybot.NewMockStrategyBotRunRecordRepository(t)
	strategyBotRunRecordRepository.EXPECT().Append(mock.Anything, mock.Anything).Return(52, nil).Once()
	pendingMessageRepository := pendingmessage.NewMockPendingMessageRepository(t)
	pendingMessageRepository.EXPECT().Enqueue(mock.Anything, mock.Anything).Return(nil).Once()
	queueFailure := errors.New("the database went away")
	contractAutoOrderRepository := autoorder.NewMockContractAutoOrderRepository(t)
	contractAutoOrderRepository.EXPECT().Enqueue(mock.Anything, mock.Anything).Return(queueFailure).Once()
	transactionRepository := strategybot.NewMockTransactionRepository(t)
	transactionRepository.EXPECT().Atomically(mock.Anything, mock.Anything).
		RunAndReturn(func(ctx context.Context, work func(context.Context) error) error {
			return work(ctx)
		}).Once()
	now := func() time.Time { return dueAt.Add(time.Second) }

	bookingUseCase := strategybot.NewStrategyBotRoundBookingUseCase(
		strategyBotRepository, strategyBotRunRecordRepository, pendingMessageRepository, contractAutoOrderRepository, transactionRepository, now)

	applied, err := bookingUseCase.RecordRound(t.Context(), 3, dueAt, "replica-a",
		strategybot.StrategyBotRoundOutcomeDto{WatchedSymbolOutcomes: []strategybot.StrategyBotWatchedSymbolRoundOutcomeDto{{
			Symbol: "BTCUSDT", Kind: "concluded", Verdict: string(position.SignalBuy), SentSignal: string(position.SignalBuy),
			HasMessage: true, HasAutoOrderIntent: true,
			Round: strategybot.StrategyBotRoundDto{
				BotName: "合約突破", Symbol: "BTCUSDT", MarketDataKind: string(market.MarketDataKindContractKCandle),
				Verdict: string(position.SignalBuy),
			},
			AutoOrderIntent: autoorder.ContractAutoOrderIntentDto{
				TargetPosition: "long", OpenQuantity: decimal.RequireFromString("0.002"), HasOpenQuantity: true,
				Leverage: decimal.NewFromInt(3),
			},
		}}})

	require.ErrorIs(t, err, queueFailure)
	require.False(t, applied)
}
