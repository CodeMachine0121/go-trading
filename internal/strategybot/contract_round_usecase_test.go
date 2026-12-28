package strategybot_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/contractkcandletest"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// aDueContractBot is a running contract bot, due now, following the rules the fixture
// holds — turned into a contract trading strategy by makeTheRulesContract.
func aDueContractBot(lastSentSignal string) strategybot.StrategyBot {
	bot := aDueBot(lastSentSignal)
	bot.Name = "合約突破"
	bot.MarketDataKind = string(market.MarketDataKindContractKCandle)
	bot.PositionPlanLeverage = decimal.NewFromInt(1)

	return bot
}

// makeTheRulesContract turns the fixture's rules into a contract trading strategy, keeping its
// two sources and both conditions; what buy and sell mean is the bot's trading direction.
func (underTest strategyBotRunUnderTest) makeTheRulesContract() {
	underTest.tradingStrategy.MarketDataKind = string(market.MarketDataKindContractKCandle)
}

// expectContractSources makes both scripts resolvable as contract scripts signalling over contract
// bars; the spot runner has no expectation, so reaching it fails the test.
func (underTest strategyBotRunUnderTest) expectContractSources(
	firstSourceSignal position.SignalVo, secondSourceSignal position.SignalVo,
) {
	signalsByScript := map[string]position.SignalVo{
		scriptOfStrategyScript(9):  firstSourceSignal,
		scriptOfStrategyScript(10): secondSourceSignal,
	}

	underTest.strategyScriptRepository.EXPECT().FindByID(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			return strategyscript.StrategyScript{
				ID: id, OwnerID: strategyBotOwnerID, Script: scriptOfStrategyScript(id),
				ResultType: "signal", MarketDataKind: string(market.MarketDataKindContractKCandle),
			}, nil
		}).Maybe()

	contractkcandletest.HoldingCandles(underTest.contractKCandleRepository, underTest.contractKCandleSummaryDayRepository, "BTCUSDT",
		contractkcandletest.StoredAt(at(8, 10), at(9, 10)))

	underTest.contractIndicatorScriptProxy.EXPECT().
		Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, script string, _ strategyscript.IndicatorResultTypeDomain,
			_ []contractkcandle.ContractKCandleVo, _ strategyscript.StrategyScriptParametersDomain,
		) (map[string]indicator.IndicatorValueVo, error) {
			return map[string]indicator.IndicatorValueVo{
				position.SignalIndicatorKey: {Signal: signalsByScript[script]},
			}, nil
		}).Maybe()
}

// expectContractScriptsResolvable makes both scripts resolvable as the owner's contract scripts, for rounds that never get as far as running them.
func (underTest strategyBotRunUnderTest) expectContractScriptsResolvable() {
	underTest.strategyScriptRepository.EXPECT().FindByID(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			return strategyscript.StrategyScript{
				ID: id, OwnerID: strategyBotOwnerID, Script: scriptOfStrategyScript(id),
				ResultType: "signal", MarketDataKind: string(market.MarketDataKindContractKCandle),
			}, nil
		}).Maybe()
}

// expectTheContractsLatestCandle is the newest one-minute contract candle, closing at
// this price.
func (underTest strategyBotRunUnderTest) expectTheContractsLatestCandle(closePrice string) {
	latestCandle := contractkcandletest.StoredAt(at(9, 14))[0]
	latestCandle.Close = decimal.RequireFromString(closePrice)

	underTest.contractKCandleRepository.EXPECT().ListLatest(mock.Anything, "BTCUSDT", 1).
		Return([]contractkcandle.ContractKCandle{latestCandle}, nil).Once()
}

func TestStrategyBotRoundUseCaseRunsAContractBotOverContractBars(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.makeTheRulesContract()
	underTest.expectContractSources(position.SignalBuy, position.SignalBuy)
	underTest.expectTheContractsLatestCandle("64000.5")

	dueBot := aDueContractBot(string(position.SignalSell))
	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{dueBot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(dueBot, nil).Maybe()

	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "🟢【做多】合約突破 · BTCUSDT 永續合約")
		assert.Contains(t, message, "⚙️ 交易模式 多空反手")
		assert.Contains(t, message, "💰 參考價 64000.5")
		assert.Contains(t, message, "那一根一分鐘合約 K 線的收盤價")
	})

	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, bot strategybot.StrategyBot) error {
			assert.Equal(t, string(position.SignalBuy), bot.WatchedSymbols[0].LastSentSignal)
			assert.Equal(t, botRunNow.Add(5*time.Minute), bot.NextRunAt)

			return nil
		}).Once()

	roundsRun, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
	assert.Equal(t, 1, roundsRun)
}

func TestStrategyBotRoundUseCaseDoesNotRepeatAContractConclusion(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.makeTheRulesContract()
	underTest.expectTheContractsLatestCandle("100")
	underTest.expectContractSources(position.SignalBuy, position.SignalBuy)

	dueBot := aDueContractBot(string(position.SignalBuy))
	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{dueBot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(dueBot, nil).Once()
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()
	underTest.expectNoRoundMessage()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

// A contract bot halts for the same reasons a spot bot does, in the same words.
func TestStrategyBotRoundUseCaseHaltsAContractBotWhoseScriptIsGone(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.makeTheRulesContract()
	// The rules are read before any market is, so a script gone halts the bot without asking for a candle.
	underTest.strategyScriptRepository.EXPECT().FindByID(mock.Anything, mock.Anything).
		Return(strategyscript.StrategyScript{}, strategyscript.StrategyScriptNotFound(9)).Maybe()

	dueBot := aDueContractBot("")
	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{dueBot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(dueBot, nil).Maybe()
	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "【已停擺】合約突破 · BTCUSDT 永續合約")
	})
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, bot strategybot.StrategyBot) error {
			assert.Equal(t, string(strategybot.StrategyBotStopped), bot.RunState)
			assert.Equal(t, string(strategybot.StrategyBotHaltStrategyScriptUnavailable), bot.HaltReason)

			return nil
		}).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

// The figures a contract round suggests reach the message and the history alike: a
// thousand staked whole at five times, a two percent stop, from a price of a hundred.
func TestStrategyBotRoundUseCaseSuggestsAContractPositionAndRemembersIt(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.makeTheRulesContract()
	underTest.expectContractSources(position.SignalBuy, position.SignalBuy)
	underTest.expectTheContractsLatestCandle("100")

	dueBot := aDueContractBot("")
	dueBot.PositionPlanCapital = decimal.NewFromInt(1000)
	dueBot.PositionPlanStopLossPercentage = decimal.NewFromInt(2)
	dueBot.PositionPlanLeverage = decimal.NewFromInt(5)
	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{dueBot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(dueBot, nil).Maybe()
	underTest.expectTheVenue(aContractSpecification(), nil, "0.0001")
	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "保證金 1000（5 倍槓桿，名目 5000）")
		assert.Contains(t, message, "　・數量 50")
		assert.Contains(t, message, "止損 98（往下，虧 100）")
		assert.Contains(t, message, "　・預估強平價 80.4（往下，用最小那一級估算）")
		assert.Contains(t, message, "　・資金費率 0.01%（最近一次結算）：每 8 小時約付 0.5（估算）")
		assert.Contains(t, message,
			"📝 記到交易日誌：https://app.example.com/contract-trade-journal/new?journalLink=round-link-1")
	})
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(t.Context())

	require.NoError(t, runError)
	require.Len(t, *underTest.appendedRunRecords, 1)
	recorded := (*underTest.appendedRunRecords)[0]
	require.True(t, recorded.HasPositionPlan)
	assert.Equal(t, "1000", recorded.PositionPlan.Stake.String())
	assert.Equal(t, "98", recorded.PositionPlan.StopLossPrice.String())
	assert.True(t, recorded.PositionPlan.ForContract)
	assert.Equal(t, "long", recorded.PositionPlan.Direction)
	assert.Equal(t, "5", recorded.PositionPlan.Leverage.String())
	assert.Equal(t, "5000", recorded.PositionPlan.Notional.String())
	assert.Equal(t, "round-link-1", recorded.JournalLinkIdentifier)
	assert.Equal(t, "100", recorded.ReferencePrice.Decimal.String())
}

// aContractSpecification is BTCUSDT's trading specification: prices step by 0.01,
// quantities by 0.001, the smallest order is 0.001 units and 5 of notional, the
// smallest tier keeps 0.5% and funding settles every eight hours.
func aContractSpecification() tradingsymbol.ContractTradingSymbol {
	specifiedAt := at(0, 0)
	fundingIntervalHours := 8

	return tradingsymbol.ContractTradingSymbol{
		Symbol: "BTCUSDT", IsWatched: true,
		TickSize:               decimal.NewNullDecimal(decimal.RequireFromString("0.01")),
		QuantityStep:           decimal.NewNullDecimal(decimal.RequireFromString("0.001")),
		MinimumQuantity:        decimal.NewNullDecimal(decimal.RequireFromString("0.001")),
		MinimumNotional:        decimal.NewNullDecimal(decimal.NewFromInt(5)),
		MaintenanceMarginRate:  decimal.NewNullDecimal(decimal.RequireFromString("0.005")),
		LiquidationFeeRate:     decimal.NewNullDecimal(decimal.RequireFromString("0.005")),
		FundingIntervalHours:   &fundingIntervalHours,
		SpecificationUpdatedAt: &specifiedAt,
	}
}

// expectTheVenue is what the contract's venue looks like when a suggestion is worked
// out: its entry, its ladder, and the rate last settled — none at all when blank.
func (underTest strategyBotRunUnderTest) expectTheVenue(
	specification tradingsymbol.ContractTradingSymbol,
	tiers []contractmarketdata.ContractMaintenanceMarginTier,
	latestFundingRate string,
) {
	underTest.contractTradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").
		Return(specification, specification.Symbol != "", nil).Once()
	underTest.contractMaintenanceMarginTierRepository.EXPECT().ListBySymbol(mock.Anything, "BTCUSDT").
		Return(tiers, nil).Once()

	if latestFundingRate == "" {
		underTest.contractFundingRateSettlementRepository.EXPECT().FindLatest(mock.Anything, "BTCUSDT").
			Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil).Once()

		return
	}

	underTest.contractFundingRateSettlementRepository.EXPECT().FindLatest(mock.Anything, "BTCUSDT").
		Return(contractmarketdata.ContractFundingRateSettlement{
			Symbol: "BTCUSDT", FundingRate: decimal.RequireFromString(latestFundingRate),
		}, true, nil).Once()
}

// A contract whose newest candle cannot be read gives no proof its market is still
// arriving, so the round is skipped and the bot keeps running — the next round asks again.
func TestStrategyBotRoundUseCaseSkipsAContractRoundWithNoCandleToGoBy(t *testing.T) {
	testCases := []struct {
		name          string
		storedCandles []contractkcandle.ContractKCandle
		readError     error
	}{
		{name: "nothing stored", storedCandles: nil},
		{name: "the read failed", readError: errors.New("the database went away")},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotRunUnderTest(t)
			underTest.makeTheRulesContract()
			underTest.expectContractScriptsResolvable()
			underTest.contractKCandleRepository.EXPECT().ListLatest(mock.Anything, "BTCUSDT", 1).
				Return(testCase.storedCandles, testCase.readError).Once()
			underTest.expectNoRoundMessage()

			dueBot := aDueContractBot(string(position.SignalSell))
			underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
				Return([]strategybot.StrategyBot{dueBot}, nil).Once()
			underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
				Return(dueBot, nil).Maybe()
			underTest.strategyBotRepository.EXPECT().
				UpdateRunState(mock.Anything, mock.Anything).
				RunAndReturn(func(_ context.Context, bot strategybot.StrategyBot) error {
					assert.Equal(t, string(strategybot.StrategyBotRunning), bot.RunState)
					assert.Equal(t, string(position.SignalSell), bot.WatchedSymbols[0].LastSentSignal)

					return nil
				}).Once()

			_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

			require.NoError(t, runError)
		})
	}
}

// What a sell means is read from the bot's own trading direction: facing long only, it
// closes the long, and there is nothing to suggest opening.
func TestStrategyBotRoundUseCaseReadsAContractConclusionByTheBotsTradingDirection(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.makeTheRulesContract()
	underTest.expectContractSources(position.SignalSell, position.SignalHold)
	underTest.expectTheContractsLatestCandle("100")

	dueBot := aDueContractBot(string(position.SignalBuy))
	dueBot.ContractTradingMode = string(position.ContractTradingModeLongOnly)
	dueBot.PositionPlanCapital = decimal.NewFromInt(1000)
	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{dueBot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(dueBot, nil).Maybe()
	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "⚪【平多】合約突破 · BTCUSDT 永續合約")
		assert.Contains(t, message, "⚙️ 交易模式 只做多")
		assert.NotContains(t, message, "建議部位")
		assert.NotContains(t, message, "記到交易日誌")
	})
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
	require.Len(t, *underTest.appendedRunRecords, 1)
	assert.False(t, (*underTest.appendedRunRecords)[0].HasPositionPlan)
	assert.Empty(t, (*underTest.appendedRunRecords)[0].JournalLinkIdentifier)
	assert.False(t, (*underTest.appendedRunRecords)[0].ReferencePrice.Valid)
}

// A round finding the newest candle hours old (e.g. after leaving the watchlist) is skipped: it
// sends nothing, asks no source, and the bot keeps running.
func TestStrategyBotRoundUseCaseSkipsAContractRoundWhoseCandlesStoppedArriving(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.makeTheRulesContract()
	underTest.expectContractScriptsResolvable()
	// Three hours before the round, and nothing since.
	underTest.contractKCandleRepository.EXPECT().ListLatest(mock.Anything, "BTCUSDT", 1).
		Return(contractkcandletest.StoredAt(at(6, 0)), nil).Once()
	underTest.expectNoRoundMessage()

	dueBot := aDueContractBot(string(position.SignalSell))
	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{dueBot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(dueBot, nil).Maybe()
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, bot strategybot.StrategyBot) error {
			assert.Equal(t, string(strategybot.StrategyBotRunning), bot.RunState)
			assert.Empty(t, bot.HaltReason)
			assert.Equal(t, string(position.SignalSell), bot.WatchedSymbols[0].LastSentSignal)

			return nil
		}).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
	require.Len(t, *underTest.appendedRunRecords, 1)
	assert.Equal(t, string(strategybot.StrategyBotRoundResultHold), (*underTest.appendedRunRecords)[0].Result)
}

// A contract round reads no more than a contract calculation does: the bars once per
// source, and the newest candle once for the reference price.
func TestStrategyBotRoundUseCaseReadsTheContractMarketOncePerSource(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.makeTheRulesContract()
	underTest.strategyScriptRepository.EXPECT().FindByID(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			return strategyscript.StrategyScript{
				ID: id, OwnerID: strategyBotOwnerID, Script: scriptOfStrategyScript(id), ResultType: "signal",
				MarketDataKind: string(market.MarketDataKindContractKCandle),
			}, nil
		}).Times(2)
	contractkcandletest.HoldingCandles(underTest.contractKCandleRepository, underTest.contractKCandleSummaryDayRepository, "BTCUSDT",
		contractkcandletest.StoredAt(at(8, 10), at(9, 10)))
	underTest.contractIndicatorScriptProxy.EXPECT().
		Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(map[string]indicator.IndicatorValueVo{position.SignalIndicatorKey: {Signal: position.SignalBuy}}, nil).Times(2)
	underTest.expectTheContractsLatestCandle("100")
	underTest.expectQueuedMessage(func(string) {})

	dueBot := aDueContractBot("")
	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{dueBot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(dueBot, nil).Maybe()
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

// expectOrderFlowSources makes both scripts contract scripts declaring an order flow price step, read over the given stored bars at the given coarseness.
func (underTest strategyBotRunUnderTest) expectOrderFlowSources(
	interval string, storedOpenTimes []time.Time, extraParameters ...strategyscript.StrategyScriptParameter,
) {
	for index := range underTest.tradingStrategy.SignalSources {
		underTest.tradingStrategy.SignalSources[index].AggregationInterval = interval
	}
	underTest.strategyScriptRepository.EXPECT().FindByID(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			return strategyscript.StrategyScript{
				ID: id, OwnerID: strategyBotOwnerID, Script: scriptOfStrategyScript(id),
				ResultType: "signal", MarketDataKind: string(market.MarketDataKindContractKCandle),
				Parameters: append([]strategyscript.StrategyScriptParameter{
					{Name: "寬", Kind: "orderFlowPriceStep", DefaultValue: 10},
				}, extraParameters...),
			}, nil
		}).Maybe()
	newestFirst := []contractkcandle.ContractKCandle{}
	for index := len(storedOpenTimes) - 1; index >= 0; index-- {
		newestFirst = append(newestFirst, contractkcandletest.StoredAt(storedOpenTimes[index])...)
	}
	contractkcandletest.HoldingCandles(underTest.contractKCandleRepository, underTest.contractKCandleSummaryDayRepository, "BTCUSDT", newestFirst)
}

func (underTest strategyBotRunUnderTest) expectOneDueContractBotRound(t *testing.T, check func(strategybot.StrategyBot)) {
	dueBot := aDueContractBot(string(position.SignalBuy))
	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{dueBot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).Return(dueBot, nil).Maybe()
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, bot strategybot.StrategyBot) error {
			check(bot)

			return nil
		}).Once()
}

func TestAContractBotWhoseOrderFlowIsNotGatheredInTimeSkipsTheRound(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.makeTheRulesContract()
	underTest.expectTheContractsLatestCandle("100")
	underTest.expectOrderFlowSources("5m", []time.Time{at(9, 5)})
	// Today's trades come live, and this venue never finishes answering.
	underTest.tradeHistoryProxy.EXPECT().VisitTradesBetween(mock.Anything, "BTCUSDT", mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(executionContext context.Context, _ string, _ time.Time, _ time.Time, _ func(contractorderflow.ContractAggregatedTradeVo)) error {
			<-executionContext.Done()

			return executionContext.Err()
		}).Maybe()
	underTest.expectNoRoundMessage()
	underTest.expectOneDueContractBotRound(t, func(bot strategybot.StrategyBot) {
		assert.Equal(t, string(strategybot.StrategyBotRunning), bot.RunState)
		assert.Empty(t, bot.HaltReason)
		assert.Equal(t, string(position.SignalBuy), bot.WatchedSymbols[0].LastSentSignal)
	})

	startedAt := time.Now()
	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
	assert.Less(t, time.Since(startedAt), 10*time.Second, "這一輪在備齊時間到時就放棄，不等到整輪逾時")
}

func TestAContractBotAskingForOrderFlowPastThirtyOneDaysIsHalted(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.makeTheRulesContract()
	underTest.expectTheContractsLatestCandle("100")
	dailyBars := []time.Time{}
	for daysBack := 40; daysBack >= 1; daysBack-- {
		dailyBars = append(dailyBars, at(0, 0).AddDate(0, 0, -daysBack))
	}
	underTest.expectOrderFlowSources("1d", dailyBars,
		strategyscript.StrategyScriptParameter{Name: "期數", Kind: "lookbackCount", DefaultValue: 40})
	underTest.expectNoRoundMessage()
	underTest.expectOneDueContractBotRound(t, func(bot strategybot.StrategyBot) {
		assert.Equal(t, string(strategybot.StrategyBotStopped), bot.RunState)
		assert.Equal(t, string(strategybot.StrategyBotHaltOrderFlowRefused), bot.HaltReason)
	})

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

func TestAContractBotWhoseOrderFlowIsReadyConcludesAsUsual(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.makeTheRulesContract()
	underTest.expectTheContractsLatestCandle("100")
	underTest.expectOrderFlowSources("5m", []time.Time{at(9, 5)})
	underTest.tradeHistoryProxy.EXPECT().VisitTradesBetween(mock.Anything, "BTCUSDT", mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, _ time.Time, _ time.Time, visit func(contractorderflow.ContractAggregatedTradeVo)) error {
			visit(contractorderflow.ContractAggregatedTradeVo{Price: decimal.NewFromInt(100), Quantity: 1, TradeCount: 1,
				TradeTime: at(9, 6), BuyerIsTaker: true})

			return nil
		}).Once()
	// The two sources run at once, so what they saw is collected under a lock.
	footprintsSeen := []contractkcandle.OrderFlowFootprintVo{}
	footprintsLock := sync.Mutex{}
	underTest.contractIndicatorScriptProxy.EXPECT().
		Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain, bars []contractkcandle.ContractKCandleVo,
			_ strategyscript.StrategyScriptParametersDomain) (map[string]indicator.IndicatorValueVo, error) {
			footprintsLock.Lock()
			defer footprintsLock.Unlock()
			footprintsSeen = append(footprintsSeen, bars[len(bars)-1].Footprint)

			return map[string]indicator.IndicatorValueVo{position.SignalIndicatorKey: {Signal: position.SignalSell}}, nil
		}).Times(2)
	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "合約突破 · BTCUSDT 永續合約")
	})
	underTest.expectOneDueContractBotRound(t, func(bot strategybot.StrategyBot) {
		assert.Equal(t, string(strategybot.StrategyBotRunning), bot.RunState)
		assert.Equal(t, string(position.SignalSell), bot.WatchedSymbols[0].LastSentSignal)
	})

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
	require.Len(t, footprintsSeen, 2)
	for _, footprint := range footprintsSeen {
		assert.Equal(t, 100.0, footprint.PointOfControl, "兩個信號來源都讀到同一份備齊的足跡")
	}
}

// The history records the stop as sent: rounded to the venue's tick, not the raw distance.
func TestStrategyBotRoundUseCaseRemembersTheRoundedContractStop(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.makeTheRulesContract()
	underTest.expectContractSources(position.SignalBuy, position.SignalBuy)
	underTest.expectTheContractsLatestCandle("100")
	coarseTicks := aContractSpecification()
	coarseTicks.TickSize = decimal.NewNullDecimal(decimal.RequireFromString("0.1"))
	underTest.expectTheVenue(coarseTicks, nil, "")

	dueBot := aDueContractBot("")
	dueBot.PositionPlanCapital = decimal.NewFromInt(1000)
	dueBot.PositionPlanStopLossPercentage = decimal.RequireFromString("2.03")
	dueBot.PositionPlanLeverage = decimal.NewFromInt(5)
	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{dueBot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(dueBot, nil).Maybe()
	underTest.expectQueuedMessage(func(string) {})
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
	require.Len(t, *underTest.appendedRunRecords, 1)
	recorded := (*underTest.appendedRunRecords)[0].PositionPlan
	assert.True(t, recorded.StopLossPrice.Equal(decimal.NewFromInt(98)), "止損價 %s", recorded.StopLossPrice)
}

// A stake the capital cannot cover places nothing, so the venue readers carry no expectations and
// reaching any fails this.
func TestStrategyBotRoundUseCaseReadsNoVenueForAStakeItCannotPutDown(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.makeTheRulesContract()
	underTest.expectContractSources(position.SignalBuy, position.SignalBuy)
	underTest.expectTheContractsLatestCandle("100")

	dueBot := aDueContractBot("")
	dueBot.PositionPlanCapital = decimal.NewFromInt(1000)
	dueBot.PositionPlanSizingMode = string(position.PositionSizingModeFixedAmount)
	dueBot.PositionPlanSizingValue = decimal.NewFromInt(2000)
	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{dueBot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(dueBot, nil).Maybe()
	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "部位資金不足，押不下 2000")
	})
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
}

// When the venue cannot be read, the round still suggests — as a contract with no
// specification and no funding record — rather than going without a suggestion.
func TestStrategyBotRoundUseCaseStillSuggestsWhenTheVenueCannotBeRead(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.makeTheRulesContract()
	underTest.expectContractSources(position.SignalBuy, position.SignalBuy)
	underTest.expectTheContractsLatestCandle("100")
	storageFailure := errors.New("the database went away")
	underTest.contractTradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").
		Return(tradingsymbol.ContractTradingSymbol{}, false, storageFailure).Once()
	underTest.contractMaintenanceMarginTierRepository.EXPECT().ListBySymbol(mock.Anything, "BTCUSDT").
		Return(nil, storageFailure).Once()
	underTest.contractFundingRateSettlementRepository.EXPECT().FindLatest(mock.Anything, "BTCUSDT").
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, storageFailure).Once()

	dueBot := aDueContractBot("")
	dueBot.PositionPlanCapital = decimal.NewFromInt(1000)
	dueBot.PositionPlanLeverage = decimal.NewFromInt(5)
	underTest.strategyBotRepository.EXPECT().ClaimDue(mock.Anything, botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{dueBot}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(dueBot, nil).Maybe()
	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "保證金 1000（5 倍槓桿，名目 5000）")
		assert.Contains(t, message, "這個合約標的還沒有交易規格")
		assert.Contains(t, message, "還沒有資金費率紀錄")
	})
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	_, runError := underTest.strategyBotRoundUseCase.RunDueRounds(context.Background())

	require.NoError(t, runError)
}
