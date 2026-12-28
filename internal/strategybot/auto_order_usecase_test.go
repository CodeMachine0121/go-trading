package strategybot_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
)

var autoOrderKeyConfiguredAt = time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)

func storedBotOfKind(runState strategybot.StrategyBotRunStateVo, marketDataKind market.MarketDataKindVo) strategybot.StrategyBot {
	bot := storedBot(runState)
	bot.MarketDataKind = string(marketDataKind)

	return bot
}

func (underTest strategyBotUseCaseUnderTest) theOwnerHasATradingKeyFor(spot bool, contract bool) {
	underTest.binanceTradingKeyRepository.EXPECT().FindByUser(mock.Anything, strategyBotOwnerID).
		Return(binancetradingkey.BinanceTradingKey{
			UserID: strategyBotOwnerID, ApiKeyTail: "a1b2",
			SpotTradingEnabled: spot, ContractTradingEnabled: contract,
			UpdatedAt: autoOrderKeyConfiguredAt,
		}, nil).Maybe()
}

func (underTest strategyBotUseCaseUnderTest) theOwnerHasNoTradingKey() {
	underTest.binanceTradingKeyRepository.EXPECT().FindByUser(mock.Anything, mock.Anything).
		Return(binancetradingkey.BinanceTradingKey{}, binancetradingkey.ErrBinanceTradingKeyNotConfigured).Maybe()
}

func TestStrategyBotUseCaseEnableAutoOrder(t *testing.T) {
	t.Run("a stopped or running spot bot with a spot key is switched on and keeps its run state", func(t *testing.T) {
		for _, runState := range []strategybot.StrategyBotRunStateVo{strategybot.StrategyBotStopped, strategybot.StrategyBotRunning} {
			t.Run(string(runState), func(t *testing.T) {
				underTest := newStrategyBotUseCaseUnderTest(t)
				underTest.theOwnerHasATradingKeyFor(true, false)
				underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
					Return(storedBotOfKind(runState, market.MarketDataKindKCandle), nil).Once()
				underTest.strategyBotRepository.EXPECT().
					EnableAutoOrder(mock.Anything, strategyBotID, strategyBotOwnerID, autoOrderKeyConfiguredAt).
					Return(nil).Once()

				botDto, err := underTest.strategyBotUseCase.EnableAutoOrder(
					context.Background(), strategyBotOwnerID, strategyBotID)

				require.NoError(t, err)
				assert.True(t, botDto.AutoOrderEnabled)
				assert.Equal(t, string(runState), botDto.RunState)
			})
		}
	})

	t.Run("a contract bot with a contract key is switched on", func(t *testing.T) {
		underTest := newStrategyBotUseCaseUnderTest(t)
		underTest.theOwnerHasATradingKeyFor(false, true)
		underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
			Return(storedBotOfKind(strategybot.StrategyBotStopped, market.MarketDataKindContractKCandle), nil).Once()
		underTest.strategyBotRepository.EXPECT().
			EnableAutoOrder(mock.Anything, strategyBotID, strategyBotOwnerID, autoOrderKeyConfiguredAt).
			Return(nil).Once()

		botDto, err := underTest.strategyBotUseCase.EnableAutoOrder(
			context.Background(), strategyBotOwnerID, strategyBotID)

		require.NoError(t, err)
		assert.True(t, botDto.AutoOrderEnabled)
	})

	// The repository is not set up to write, so any write fails the test: the bot stays off.
	t.Run("without a trading key it is refused", func(t *testing.T) {
		underTest := newStrategyBotUseCaseUnderTest(t)
		underTest.theOwnerHasNoTradingKey()
		underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
			Return(storedBot(strategybot.StrategyBotStopped), nil).Once()

		_, err := underTest.strategyBotUseCase.EnableAutoOrder(
			context.Background(), strategyBotOwnerID, strategyBotID)

		require.ErrorIs(t, err, strategybot.ErrStrategyBotAutoOrderKeyNotConfigured)
		assert.Contains(t, err.Error(), "請先完成幣安交易金鑰設定")
	})

	t.Run("a contract bot with a spot-only key is refused", func(t *testing.T) {
		underTest := newStrategyBotUseCaseUnderTest(t)
		underTest.theOwnerHasATradingKeyFor(true, false)
		underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
			Return(storedBotOfKind(strategybot.StrategyBotStopped, market.MarketDataKindContractKCandle), nil).Once()

		_, err := underTest.strategyBotUseCase.EnableAutoOrder(
			context.Background(), strategyBotOwnerID, strategyBotID)

		require.ErrorIs(t, err, strategybot.ErrStrategyBotAutoOrderMarketNotCovered)
		assert.Contains(t, err.Error(), "這組幣安交易金鑰沒有合約交易權限")
	})

	t.Run("an already-on bot is not a failure and is not written again", func(t *testing.T) {
		underTest := newStrategyBotUseCaseUnderTest(t)
		underTest.theOwnerHasATradingKeyFor(true, false)
		alreadyOn := storedBot(strategybot.StrategyBotStopped)
		alreadyOn.AutoOrderEnabled = true
		underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).Return(alreadyOn, nil).Once()

		botDto, err := underTest.strategyBotUseCase.EnableAutoOrder(
			context.Background(), strategyBotOwnerID, strategyBotID)

		require.NoError(t, err)
		assert.True(t, botDto.AutoOrderEnabled)
	})

	t.Run("a stranger's bot is not found", func(t *testing.T) {
		underTest := newStrategyBotUseCaseUnderTest(t)
		underTest.binanceTradingKeyRepository.EXPECT().FindByUser(mock.Anything, strategyBotStrangerID).
			Return(binancetradingkey.BinanceTradingKey{
				UserID: strategyBotStrangerID, SpotTradingEnabled: true, UpdatedAt: autoOrderKeyConfiguredAt,
			}, nil).Once()
		underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
			Return(storedBot(strategybot.StrategyBotStopped), nil).Once()

		_, err := underTest.strategyBotUseCase.EnableAutoOrder(
			context.Background(), strategyBotStrangerID, strategyBotID)

		require.ErrorIs(t, err, strategybot.ErrStrategyBotNotFound)
	})

	t.Run("a key changed meanwhile is reported as such", func(t *testing.T) {
		underTest := newStrategyBotUseCaseUnderTest(t)
		underTest.theOwnerHasATradingKeyFor(true, true)
		underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
			Return(storedBot(strategybot.StrategyBotStopped), nil).Once()
		underTest.strategyBotRepository.EXPECT().
			EnableAutoOrder(mock.Anything, strategyBotID, strategyBotOwnerID, autoOrderKeyConfiguredAt).
			Return(strategybot.ErrStrategyBotAutoOrderKeyChanged).Once()

		_, err := underTest.strategyBotUseCase.EnableAutoOrder(
			context.Background(), strategyBotOwnerID, strategyBotID)

		require.ErrorIs(t, err, strategybot.ErrStrategyBotAutoOrderKeyChanged)
	})

	t.Run("a key that cannot be read is reported, not read as missing", func(t *testing.T) {
		underTest := newStrategyBotUseCaseUnderTest(t)
		storageFailure := errors.New("the database went away")
		underTest.binanceTradingKeyRepository.EXPECT().FindByUser(mock.Anything, strategyBotOwnerID).
			Return(binancetradingkey.BinanceTradingKey{}, storageFailure).Once()

		_, err := underTest.strategyBotUseCase.EnableAutoOrder(
			context.Background(), strategyBotOwnerID, strategyBotID)

		require.ErrorIs(t, err, storageFailure)
		assert.NotErrorIs(t, err, strategybot.ErrStrategyBotAutoOrderKeyNotConfigured)
	})

	t.Run("a bot that cannot be read is reported", func(t *testing.T) {
		underTest := newStrategyBotUseCaseUnderTest(t)
		underTest.theOwnerHasATradingKeyFor(true, true)
		storageFailure := errors.New("the database went away")
		underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
			Return(strategybot.StrategyBot{}, storageFailure).Once()

		_, err := underTest.strategyBotUseCase.EnableAutoOrder(
			context.Background(), strategyBotOwnerID, strategyBotID)

		require.ErrorIs(t, err, storageFailure)
	})
}

func TestStrategyBotUseCaseDisableAutoOrder(t *testing.T) {
	// No trading key is ever read: the key store is not set up, so reading it fails the test.
	t.Run("switching off needs no key and works whether it was on or off", func(t *testing.T) {
		for _, wasOn := range []bool{true, false} {
			underTest := newStrategyBotUseCaseUnderTest(t)
			bot := storedBot(strategybot.StrategyBotRunning)
			bot.AutoOrderEnabled = wasOn
			underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).Return(bot, nil).Once()
			underTest.strategyBotRepository.EXPECT().DisableAutoOrder(mock.Anything, strategyBotID).Return(nil).Once()

			botDto, err := underTest.strategyBotUseCase.DisableAutoOrder(
				context.Background(), strategyBotOwnerID, strategyBotID)

			require.NoError(t, err)
			assert.False(t, botDto.AutoOrderEnabled)
			assert.Equal(t, string(strategybot.StrategyBotRunning), botDto.RunState)
		}
	})

	t.Run("a stranger's bot is not found and is left alone", func(t *testing.T) {
		underTest := newStrategyBotUseCaseUnderTest(t)
		underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
			Return(storedBot(strategybot.StrategyBotStopped), nil).Once()

		_, err := underTest.strategyBotUseCase.DisableAutoOrder(
			context.Background(), strategyBotStrangerID, strategyBotID)

		require.ErrorIs(t, err, strategybot.ErrStrategyBotNotFound)
	})

	t.Run("a write that fails is reported", func(t *testing.T) {
		underTest := newStrategyBotUseCaseUnderTest(t)
		storageFailure := errors.New("the database went away")
		underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
			Return(storedBot(strategybot.StrategyBotStopped), nil).Once()
		underTest.strategyBotRepository.EXPECT().DisableAutoOrder(mock.Anything, strategyBotID).
			Return(storageFailure).Once()

		_, err := underTest.strategyBotUseCase.DisableAutoOrder(
			context.Background(), strategyBotOwnerID, strategyBotID)

		require.ErrorIs(t, err, storageFailure)
	})
}

func TestAContractBotShowsWhatItOpenedItself(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	contractBot := storedBot(strategybot.StrategyBotRunning)
	contractBot.MarketDataKind = string(market.MarketDataKindContractKCandle)
	contractBot.WatchedSymbols[0].AutoOrderPositionDirection = "long"
	contractBot.WatchedSymbols[0].AutoOrderPositionQuantity = decimal.RequireFromString("0.002")
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).Return(contractBot, nil).Once()

	botDto, getError := underTest.strategyBotUseCase.GetStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, getError)
	require.NotNil(t, botDto.WatchedSymbols[0].AutoOrderPosition)
	assert.Equal(t, "long", botDto.WatchedSymbols[0].AutoOrderPosition.Direction)
	assert.True(t, botDto.WatchedSymbols[0].AutoOrderPosition.Quantity.Equal(decimal.RequireFromString("0.002")))
}

func TestASpotBotShowsNoPositionOfItsOwn(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()

	botDto, getError := underTest.strategyBotUseCase.GetStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, getError)
	assert.Nil(t, botDto.WatchedSymbols[0].AutoOrderPosition)
}

func TestTheHistoryShowsEachRoundsAutoOrderBesideIt(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()
	ranAt := time.Date(2026, 10, 4, 6, 30, 0, 0, time.UTC)
	underTest.strategyBotRunRecordRepository.EXPECT().ListLatestByBot(mock.Anything, strategyBotID, "").
		Return([]strategybot.StrategyBotRunRecord{
			{RunNumber: 54, RanAt: ranAt, Result: "sell"},
			{RunNumber: 53, RanAt: ranAt, Result: "buy"},
			{RunNumber: 52, RanAt: ranAt, Result: "buy"},
			{RunNumber: 51, RanAt: ranAt, Result: "hold"},
		}, nil).Once()
	*underTest.storedAutoOrders = []autoorder.ContractAutoOrder{
		{RunNumber: 52, TargetPosition: "long", Status: string(autoorder.ContractAutoOrderSettled),
			Outcome: string(autoorder.ContractAutoOrderFilled), OpenDone: true,
			OpenedQuantity:   decimal.NewNullDecimal(decimal.RequireFromString("0.002")),
			OpenAveragePrice: decimal.NewNullDecimal(decimal.NewFromInt(85000)),
			StopLossPrice:    decimal.NewNullDecimal(decimal.NewFromInt(83725)),
			TakeProfitPrice:  decimal.NewNullDecimal(decimal.NewFromInt(87550))},
		{RunNumber: 53, TargetPosition: "long", Status: string(autoorder.ContractAutoOrderSettled),
			Outcome: string(autoorder.ContractAutoOrderNotPlaced), Reason: "餘額不足"},
		{RunNumber: 54, TargetPosition: "flat", Status: string(autoorder.ContractAutoOrderReady)},
	}

	runRecords, listError := underTest.strategyBotUseCase.ListRunRecords(
		context.Background(), strategyBotOwnerID, strategyBotID, "")

	require.NoError(t, listError)
	require.Len(t, runRecords, 4)

	pending := runRecords[0].AutoOrder
	require.NotNil(t, pending)
	assert.Equal(t, "pending", pending.Status)

	refused := runRecords[1].AutoOrder
	require.NotNil(t, refused)
	assert.Equal(t, "notPlaced", refused.Status)
	assert.Equal(t, "餘額不足", refused.Reason)

	filled := runRecords[2].AutoOrder
	require.NotNil(t, filled)
	assert.Equal(t, "filled", filled.Status)
	assert.Equal(t, "做多", filled.Action)
	assert.Equal(t, "long", filled.OpenedDirection)
	assert.True(t, filled.OpenedQuantity.Equal(decimal.RequireFromString("0.002")))
	assert.True(t, filled.OpenAveragePrice.Equal(decimal.NewFromInt(85000)))
	assert.True(t, filled.StopLossPrice.Equal(decimal.NewFromInt(83725)))
	assert.True(t, filled.TakeProfitPrice.Equal(decimal.NewFromInt(87550)))
	// Opened at market before entries were limit orders, so it has no entry to describe.
	assert.Nil(t, filled.EntrySlippageTolerancePercentage)
	assert.Nil(t, filled.ReferencePrice)

	assert.Nil(t, runRecords[3].AutoOrder)
}

func TestTheHistoryIsNotShownWithoutItsAutoOrders(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()
	underTest.strategyBotRunRecordRepository.EXPECT().ListLatestByBot(mock.Anything, strategyBotID, "").
		Return([]strategybot.StrategyBotRunRecord{{RunNumber: 52, Result: "buy"}}, nil).Once()
	readFailure := errors.New("the database went away")
	*underTest.autoOrderReadFailure = readFailure

	_, listError := underTest.strategyBotUseCase.ListRunRecords(
		context.Background(), strategyBotOwnerID, strategyBotID, "")

	require.ErrorIs(t, listError, readFailure)
}

func TestTheHistoryShowsHowEachEntryOrderWent(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()
	ranAt := time.Date(2026, 10, 12, 6, 30, 0, 0, time.UTC)
	underTest.strategyBotRunRecordRepository.EXPECT().ListLatestByBot(mock.Anything, strategyBotID, "").
		Return([]strategybot.StrategyBotRunRecord{
			{RunNumber: 62, RanAt: ranAt, Result: "sell"},
			{RunNumber: 61, RanAt: ranAt, Result: "buy"},
			{RunNumber: 60, RanAt: ranAt, Result: "sell"},
		}, nil).Once()
	reference := decimal.NewNullDecimal(decimal.NewFromInt(84154))
	*underTest.storedAutoOrders = []autoorder.ContractAutoOrder{
		{RunNumber: 60, TargetPosition: "short", Status: string(autoorder.ContractAutoOrderSettled),
			Outcome: string(autoorder.ContractAutoOrderFilled), OpenDone: true, ReferencePrice: reference,
			EntrySlippageTolerancePercentage: decimal.RequireFromString("0.1"),
			OpenQuantity:                     decimal.NewNullDecimal(decimal.RequireFromString("0.002")),
			EntryLimitPrice:                  decimal.NewNullDecimal(decimal.RequireFromString("84069.9")),
			EntryStatus:                      string(autoorder.ContractEntryFilled),
			OpenedQuantity:                   decimal.NewNullDecimal(decimal.RequireFromString("0.002")),
			OpenAveragePrice:                 decimal.NewNullDecimal(decimal.NewFromInt(84100))},
		{RunNumber: 61, TargetPosition: "long", Status: string(autoorder.ContractAutoOrderSettled),
			Outcome: string(autoorder.ContractAutoOrderUnfilled), Reason: "進場單沒有成交，已撤單", ReferencePrice: reference,
			EntryLimitPrice: decimal.NewNullDecimal(decimal.RequireFromString("84238.1")),
			EntryStatus:     string(autoorder.ContractEntryUnfilled)},
		{RunNumber: 62, TargetPosition: "long", Status: string(autoorder.ContractAutoOrderReady), ReferencePrice: reference,
			EntryLimitPrice:       decimal.NewNullDecimal(decimal.RequireFromString("84238.1")),
			EntryExecutedQuantity: decimal.NewNullDecimal(decimal.RequireFromString("0.001")),
			EntryStatus:           string(autoorder.ContractEntryWorking)},
	}

	runRecords, listError := underTest.strategyBotUseCase.ListRunRecords(
		context.Background(), strategyBotOwnerID, strategyBotID, "")

	require.NoError(t, listError)
	require.Len(t, runRecords, 3)

	working := runRecords[0].AutoOrder
	require.NotNil(t, working)
	assert.Equal(t, "pending", working.Status)
	assert.Equal(t, "working", working.EntryStatus)
	assert.True(t, working.EntryExecutedQuantity.Equal(decimal.RequireFromString("0.001")))
	assert.Nil(t, working.EntrySlippagePercentage)

	unfilled := runRecords[1].AutoOrder
	require.NotNil(t, unfilled)
	assert.Equal(t, "unfilled", unfilled.Status)
	assert.Equal(t, "unfilled", unfilled.EntryStatus)
	assert.True(t, unfilled.EntryLimitPrice.Equal(decimal.RequireFromString("84238.1")))

	filled := runRecords[2].AutoOrder
	require.NotNil(t, filled)
	assert.Equal(t, "filled", filled.EntryStatus)
	assert.True(t, filled.ReferencePrice.Equal(decimal.NewFromInt(84154)))
	assert.True(t, filled.EntrySlippageTolerancePercentage.Equal(decimal.RequireFromString("0.1")))
	assert.True(t, filled.RequestedQuantity.Equal(decimal.RequireFromString("0.002")))
	require.NotNil(t, filled.EntrySlippagePercentage)
	// Selling 54 below the reference cost the owner 0.064%.
	assert.True(t, filled.EntrySlippagePercentage.Equal(decimal.RequireFromString("0.064")), "滑價 %s", filled.EntrySlippagePercentage)
}
