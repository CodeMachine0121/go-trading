package strategybot_test

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

func TestStrategyBotRoundUseCase_ASymbolNeverBorrowsTheCapitalAnotherLeavesUnused(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSourcesOn(sourcesBySymbol{
		"BTCUSDT": {position.SignalHold, position.SignalHold},
		"ETHUSDT": {position.SignalBuy, position.SignalBuy},
	})
	underTest.expectQueuedMessage(func(message string) { assert.Contains(t, message, "開倉金額 30") })
	bot := aDueBotWatching([2]string{"BTCUSDT", ""}, [2]string{"ETHUSDT", ""})
	bot.WatchedSymbols[0].AllocationPercentage = decimal.NewFromInt(30)
	bot.WatchedSymbols[1].AllocationPercentage = decimal.NewFromInt(30)
	bot.PositionPlanCapital = decimal.NewFromInt(100)

	underTest.runsTheBot(t, bot)

	require.Len(t, underTest.queuedMessages(), 1)
}

func TestStrategyBotRoundUseCase_ASymbolHoldingTheWholeCapitalReadsAsItAlwaysDid(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSourcesOn(sourcesBySymbol{"BTCUSDT": {position.SignalBuy, position.SignalBuy}})
	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "開倉金額 50")
		assert.NotContains(t, message, "資金分配")
		assert.NotContains(t, message, "分到")
	})
	bot := aDueBotWatching([2]string{"BTCUSDT", ""})
	bot.WatchedSymbols[0].AllocationPercentage = decimal.NewFromInt(100)
	bot.PositionPlanCapital = decimal.NewFromInt(50)
	bot.PositionPlanSizingMode = string(position.PositionSizingModeFixedAmount)
	bot.PositionPlanSizingValue = decimal.NewFromInt(50)

	underTest.runsTheBot(t, bot)
}

// aContractBotHoldingHalf has 120 of margin in all, half of it BTCUSDT's, at three times leverage.
func aContractBotHoldingHalf() strategybot.StrategyBot {
	bot := anAutoOrderingContractBot(string(position.SignalSell))
	bot.PositionPlanCapital = decimal.NewFromInt(120)
	bot.WatchedSymbols[0].AllocationPercentage = decimal.NewFromInt(50)

	return bot
}

func TestStrategyBotRoundUseCase_AContractSymbolOrdersExactlyWhatItsShareSuggests(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectTheVenue(aContractSpecification(), nil, "")

	underTest.runsAContractRound(t, aContractBotHoldingHalf(), position.ContractTradingModeLongOnly, position.SignalBuy, position.SignalBuy)

	require.Len(t, underTest.queuedMessages(), 1)
	message := underTest.queuedMessages()[0].Text
	assert.Contains(t, message, "資金分配 50%：總金額 120 中的 60")
	assert.Contains(t, message, "數量 0.002")
	require.Len(t, *underTest.queuedAutoOrders, 1)
	queued := (*underTest.queuedAutoOrders)[0]
	require.True(t, queued.OpenQuantity.Valid)
	assertFigure(t, "0.002", queued.OpenQuantity)
}

func TestStrategyBotRoundUseCase_AContractSymbolsShareIsMarginNotNotional(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectTheVenue(tradingsymbol.ContractTradingSymbol{}, nil, "")
	bot := aContractBotHoldingHalf()
	bot.PositionPlanCapital = decimal.NewFromInt(100)
	bot.PositionPlanLeverage = decimal.NewFromInt(5)

	underTest.runsAContractRound(t, bot, position.ContractTradingModeLongOnly, position.SignalBuy, position.SignalBuy)

	require.Len(t, underTest.queuedMessages(), 1)
	assert.Contains(t, underTest.queuedMessages()[0].Text, "保證金 50（5 倍槓桿，名目 250）")
}

func TestStrategyBotRoundUseCase_ASymbolWhoseShareCannotCoverTheFixedAmountNeitherSuggestsNorOrders(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	bot := aContractBotHoldingHalf()
	bot.PositionPlanCapital = decimal.NewFromInt(150)
	bot.PositionPlanSizingMode = string(position.PositionSizingModeFixedAmount)
	bot.PositionPlanSizingValue = decimal.NewFromInt(50)
	bot.WatchedSymbols[0].AllocationPercentage = decimal.RequireFromString("33.33")

	underTest.runsAContractRound(t, bot, position.ContractTradingModeLongOnly, position.SignalBuy, position.SignalBuy)

	require.Len(t, underTest.queuedMessages(), 1)
	message := underTest.queuedMessages()[0].Text
	assert.Contains(t, message, "資金分配 33.33%：總金額 150 中的 49.995")
	assert.Contains(t, message, "這個標的分到的資金不足，押不下 50")
	assert.NotContains(t, message, "保證金 50")
	require.Len(t, *underTest.queuedAutoOrders, 1)
	queued := (*underTest.queuedAutoOrders)[0]
	assert.False(t, queued.OpenQuantity.Valid)
	assert.Equal(t, "這個標的分到的資金不足，押不下 50，不下單", queued.NoOpenReason)
}

func TestStrategyBotRoundUseCase_AContractSymbolRefusedByTheVenueStillNamesItsShare(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	smallestNotional := aContractSpecification()
	smallestNotional.MinimumNotional = decimal.NewNullDecimal(decimal.NewFromInt(200))
	underTest.expectTheVenue(smallestNotional, nil, "")

	underTest.runsAContractRound(t, aContractBotHoldingHalf(), position.ContractTradingModeLongOnly, position.SignalBuy, position.SignalBuy)

	require.Len(t, underTest.queuedMessages(), 1)
	assert.Contains(t, underTest.queuedMessages()[0].Text, "資金分配 50%：總金額 120 中的 60")
	require.Len(t, *underTest.queuedAutoOrders, 1)
	assert.Equal(t, "交易所不收這一筆：名目 170 低於最小名目 200", (*underTest.queuedAutoOrders)[0].NoOpenReason)
}

func TestStrategyBotRoundUseCase_ASymbolHoldingAThirdNamesItsShareInTheMessage(t *testing.T) {
	underTest := newStrategyBotRunUnderTest(t)
	underTest.expectSourcesOn(sourcesBySymbol{"BTCUSDT": {position.SignalBuy, position.SignalBuy}})
	underTest.expectQueuedMessage(func(message string) {
		assert.Contains(t, message, "　・資金分配 33.33%：總金額 1000 中的 333.3")
		assert.Contains(t, message, "開倉金額 333.3")
	})
	bot := aDueBotWatching([2]string{"BTCUSDT", ""})
	bot.WatchedSymbols[0].AllocationPercentage = decimal.RequireFromString("33.33")
	bot.PositionPlanCapital = decimal.NewFromInt(1000)

	underTest.runsTheBot(t, bot)
}
