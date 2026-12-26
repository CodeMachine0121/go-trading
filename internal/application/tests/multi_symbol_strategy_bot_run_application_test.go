package application_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/contractkcandletest"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/kcandletest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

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
	underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			return strategyscript.StrategyScript{
				ID: id, OwnerID: strategyBotOwnerID,
				Script: scriptOfStrategyScript(id), ResultType: "signal",
			}, nil
		}).AnyTimes()

	for symbol := range signals {
		candle := kCandleAt(at(9, 10), "100")
		candle.Symbol = symbol
		finishedHourCandle := kCandleAt(at(8, 10), "100")
		finishedHourCandle.Symbol = symbol
		kcandletest.HoldingCandles(underTest.kCandleRepository, underTest.kCandleSummaryDayRepository, symbol,
			[]kcandle.KCandle{finishedHourCandle, candle})
		underTest.kCandleRepository.EXPECT().FindLatest(gomock.Any(), symbol, 1).
			Return([]kcandle.KCandle{candle}, nil).AnyTimes()
	}

	underTest.indicatorScriptProxy.EXPECT().
		Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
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
		}).AnyTimes()
}

// runsTheBot runs one scheduled round of the bot and hands back what it stored.
func (underTest strategyBotRunUnderTest) runsTheBot(t *testing.T, bot strategybot.StrategyBot) strategybot.StrategyBot {
	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{bot}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).Return(bot, nil).AnyTimes()
	storedBot := strategybot.StrategyBot{}
	underTest.strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, endedBot strategybot.StrategyBot) error {
			storedBot = endedBot

			return nil
		})

	_, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())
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
	underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			return strategyscript.StrategyScript{
				ID: id, OwnerID: strategyBotOwnerID, Script: scriptOfStrategyScript(id),
				ResultType: "signal", MarketDataKind: string(market.MarketDataKindContractKCandle),
			}, nil
		}).AnyTimes()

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
		Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
			bars []contractkcandle.ContractKCandleVo, _ strategyscript.StrategyScriptParametersDomain,
		) (map[string]indicator.IndicatorValueVo, error) {
			closePrice := decimal.NewFromFloat(bars[len(bars)-1].Close).String()

			return map[string]indicator.IndicatorValueVo{
				position.SignalIndicatorKey: {Signal: signalsByClosePrice[closePrice]},
			}, nil
		}).AnyTimes()
	underTest.contractTradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error) {
			specification := aContractSpecification()
			specification.Symbol = symbol

			return specification, true, nil
		}).AnyTimes()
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
	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{claimedBot}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(aDueBotWatching([2]string{"BTCUSDT", ""}), nil).AnyTimes()
	underTest.strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).Return(nil)

	_, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())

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
	underTest.strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), botRunNow, 4, thisReplicaName, botRoundClaimedUntil).
		Return([]strategybot.StrategyBot{bot}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).Return(bot, nil).AnyTimes()
	underTest.strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).Return(nil)

	_, runError := underTest.strategyBotRunApplication.RunDueRounds(context.Background())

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
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).Return(stoppedBot, nil).AnyTimes()
	storedBot := strategybot.StrategyBot{}
	underTest.strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, endedBot strategybot.StrategyBot) error {
			storedBot = endedBot

			return nil
		})

	_, runError := underTest.strategyBotRunApplication.RunRoundNow(t.Context(), strategyBotOwnerID, strategyBotID)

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
	underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			scriptReadsMutex.Lock()
			defer scriptReadsMutex.Unlock()
			scriptReads++

			return strategyscript.StrategyScript{
				ID: id, OwnerID: strategyBotOwnerID, Script: scriptOfStrategyScript(id), ResultType: "signal",
			}, nil
		}).AnyTimes()
	underTest.expectSourcesOn(sourcesBySymbol{
		"BTCUSDT": {position.SignalHold, position.SignalHold},
		"ETHUSDT": {position.SignalHold, position.SignalHold},
		"SOLUSDT": {position.SignalHold, position.SignalHold},
	})

	underTest.runsTheBot(t, aDueBotWatching([2]string{"BTCUSDT", ""}, [2]string{"ETHUSDT", ""}, [2]string{"SOLUSDT", ""}))

	assert.Equal(t, 2, scriptReads)
}
