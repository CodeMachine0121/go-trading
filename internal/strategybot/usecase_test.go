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
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const (
	strategyBotOwnerID    = uint(1)
	strategyBotStrangerID = uint(2)
	strategyBotID         = uint(3)
	botsTradingStrategyID = uint(9)
)

type strategyBotUseCaseUnderTest struct {
	strategyBotUseCase             *strategybot.StrategyBotUseCase
	strategyBotRepository          *strategybot.MockStrategyBotRepository
	strategyBotRunRecordRepository *strategybot.MockStrategyBotRunRecordRepository
	messageDeliveryProxy           *telegramdelivery.MockMessageDeliveryProxy
	// announcements are the texts of what the bot queued to say about itself.
	announcements *[]string
	// queuedAnnouncements are those messages exactly as queued.
	queuedAnnouncements         *[]pendingmessage.PendingMessage
	enqueueFailure              *error
	tradingStrategyRepository   *tradingstrategy.MockTradingStrategyRepository
	telegramDeliveryRepository  *telegramdelivery.MockTelegramDeliveryRepository
	binanceTradingKeyRepository *binancetradingkey.MockBinanceTradingKeyRepository
	// Consulted when saving a contract bot: is the contract followed, and how much leverage may it carry.
	contractTradingSymbolRepository         *tradingsymbol.MockContractTradingSymbolRepository
	contractMaintenanceMarginTierRepository *contractmarketdata.MockContractMaintenanceMarginTierRepository
	// storedAutoOrders are what the rounds' auto orders read back as; autoOrderReadFailure makes reading them fail.
	storedAutoOrders     *[]autoorder.ContractAutoOrder
	autoOrderReadFailure *error
	// outstandingEntry is whether one of the bot's orders still has its entry order resting at the venue.
	outstandingEntry *bool
	// unsettledAutoOrderSymbols are the watched symbols with an auto order not yet done.
	unsettledAutoOrderSymbols map[string]bool
}

// newStrategyBotUseCaseUnderTest wires real domain services, mocking only storage, the seal, the carrier and the clock.
func newStrategyBotUseCaseUnderTest(t *testing.T) strategyBotUseCaseUnderTest {
	strategyBotRepository := strategybot.NewMockStrategyBotRepository(t)
	// Writing history is not what these tests are about, so any is let through.
	strategyBotRunRecordRepository := strategybot.NewMockStrategyBotRunRecordRepository(t)
	strategyBotRunRecordRepository.EXPECT().Append(mock.Anything, mock.Anything).Return(1, nil).Maybe()
	tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(t)
	telegramDeliveryRepository := telegramdelivery.NewMockTelegramDeliveryRepository(t)
	binanceTradingKeyRepository := binancetradingkey.NewMockBinanceTradingKeyRepository(t)
	now := func() time.Time { return time.Date(2026, 9, 16, 13, 0, 0, 0, time.UTC) }

	// Starting and stopping queue a notice. Sending is the dispatcher's work, so nothing may be sent from here.
	secretSealProxy := binancetradingkey.NewMockSecretSealProxy(t)
	secretSealProxy.EXPECT().Unseal(mock.Anything).Return("the-token", nil).Maybe()
	announcements := &[]string{}
	queuedAnnouncements := &[]pendingmessage.PendingMessage{}
	enqueueFailure := error(nil)
	pendingMessageRepository := pendingmessage.NewMockPendingMessageRepository(t)
	pendingMessageRepository.EXPECT().Enqueue(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, pendingMessage pendingmessage.PendingMessage) error {
			if enqueueFailure != nil {
				return enqueueFailure
			}
			*announcements = append(*announcements, pendingMessage.Text)
			*queuedAnnouncements = append(*queuedAnnouncements, pendingMessage)

			return nil
		}).Maybe()
	messageDeliveryProxy := telegramdelivery.NewMockMessageDeliveryProxy(t)

	contractTradingSymbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(t)
	contractMaintenanceMarginTierRepository := contractmarketdata.NewMockContractMaintenanceMarginTierRepository(t)
	// The rounds' auto orders, read back beside the history; none unless a test stores some.
	storedAutoOrders := []autoorder.ContractAutoOrder{}
	autoOrderReadFailure := error(nil)
	contractAutoOrderRepository := autoorder.NewMockContractAutoOrderRepository(t)
	contractAutoOrderRepository.EXPECT().ListByBotRunNumbers(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(context.Context, uint, []int) ([]autoorder.ContractAutoOrder, error) {
			return storedAutoOrders, autoOrderReadFailure
		}).Maybe()

	outstandingEntry := false
	contractAutoOrderRepository.EXPECT().ExistsOutstandingEntry(mock.Anything, mock.Anything).
		RunAndReturn(func(context.Context, uint) (bool, error) { return outstandingEntry, autoOrderReadFailure }).Maybe()

	unsettledAutoOrderSymbols := map[string]bool{}
	contractAutoOrderRepository.EXPECT().ExistsUnsettled(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ uint, symbol string) (bool, error) {
			return unsettledAutoOrderSymbols[symbol], autoOrderReadFailure
		}).Maybe()

	// A rewrite is one transaction; the mock runs it inline, so no test proves the real rollback.
	transactionRepository := strategybot.NewMockTransactionRepository(t)
	transactionRepository.EXPECT().Atomically(mock.Anything, mock.Anything).
		RunAndReturn(func(ctx context.Context, work func(context.Context) error) error {
			return work(ctx)
		}).Maybe()
	// The locked read answers whatever the plain read is set up to answer in each test.
	strategyBotRepository.EXPECT().FindByIDLocked(mock.Anything, mock.Anything).
		RunAndReturn(func(ctx context.Context, id uint) (strategybot.StrategyBot, error) {
			return strategyBotRepository.FindByID(ctx, id)
		}).Maybe()

	telegramDeliveryUseCase := telegramdelivery.NewTelegramDeliveryUseCase(
		telegramDeliveryRepository, secretSealProxy, messageDeliveryProxy)

	return strategyBotUseCaseUnderTest{
		strategyBotUseCase: strategybot.NewStrategyBotUseCase(
			strategybot.NewStrategyBotAccessUseCase(strategyBotRepository, transactionRepository),
			strategyBotRepository,
			strategyBotRunRecordRepository,
			contractTradingSymbolRepository,
			contractMaintenanceMarginTierRepository,
			contractAutoOrderRepository,
			transactionRepository,
			tradingstrategy.NewTradingStrategyUseCase(tradingStrategyRepository, nil, nil),
			telegramDeliveryUseCase,
			binancetradingkey.NewBinanceTradingKeyUseCase(
				binanceTradingKeyRepository, secretSealProxy,
				binancetradingkey.NewMockTradingKeyVerificationProxy(t)),
			pendingmessage.NewPendingMessageUseCase(
				pendingMessageRepository, nil, nil, telegramDeliveryUseCase, now,
				"replica-under-test", 2*time.Minute, 8),
			now),
		strategyBotRepository:          strategyBotRepository,
		strategyBotRunRecordRepository: strategyBotRunRecordRepository,
		messageDeliveryProxy:           messageDeliveryProxy,
		announcements:                  announcements,
		queuedAnnouncements:            queuedAnnouncements,
		enqueueFailure:                 &enqueueFailure,
		tradingStrategyRepository:      tradingStrategyRepository,
		telegramDeliveryRepository:     telegramDeliveryRepository,
		binanceTradingKeyRepository:    binanceTradingKeyRepository,

		contractTradingSymbolRepository:         contractTradingSymbolRepository,
		contractMaintenanceMarginTierRepository: contractMaintenanceMarginTierRepository,
		storedAutoOrders:                        &storedAutoOrders,
		autoOrderReadFailure:                    &autoOrderReadFailure,
		outstandingEntry:                        &outstandingEntry,
		unsettledAutoOrderSymbols:               unsettledAutoOrderSymbols,
	}
}

func (s strategyBotUseCaseUnderTest) expectTheNamedTradingStrategyIsThisPersons() {
	s.tradingStrategyRepository.EXPECT().
		FindByID(mock.Anything, botsTradingStrategyID).
		Return(tradingstrategy.TradingStrategy{
			ID: botsTradingStrategyID, OwnerID: strategyBotOwnerID, Name: "黃金交叉",
		}, nil).Once()
}

func (s strategyBotUseCaseUnderTest) announced() []string {
	return *s.announcements
}

func aBotWrite() strategybot.StrategyBotWriteDto {
	return strategybot.StrategyBotWriteDto{
		Name:                   "早盤突破",
		Symbols:                []string{"BTCUSDT"},
		TradingStrategyID:      botsTradingStrategyID,
		TriggerIntervalMinutes: 5,
	}
}

func storedBot(runState strategybot.StrategyBotRunStateVo) strategybot.StrategyBot {
	return strategybot.StrategyBot{
		ID: strategyBotID, OwnerID: strategyBotOwnerID, Name: "早盤突破", WatchedSymbols: []strategybot.StrategyBotWatchedSymbol{{Symbol: "BTCUSDT"}},
		TradingStrategyID:      botsTradingStrategyID,
		TradingStrategy:        tradingstrategy.TradingStrategy{ID: botsTradingStrategyID, Name: "黃金交叉"},
		TriggerIntervalMinutes: 5,
		RunState:               string(runState),
	}
}

func TestStrategyBotUseCase_CreateChecksTheNamedTradingStrategyIsThisPersons(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.expectTheNamedTradingStrategyIsThisPersons()
	underTest.strategyBotRepository.EXPECT().
		Save(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, bot strategybot.StrategyBot) (strategybot.StrategyBot, error) {
			// The owner comes from the signed-in caller, never the body.
			assert.Equal(t, strategyBotOwnerID, bot.OwnerID)
			assert.Equal(t, string(strategybot.StrategyBotStopped), bot.RunState)
			assert.Equal(t, botsTradingStrategyID, bot.TradingStrategyID)

			return storedBot(strategybot.StrategyBotStopped), nil
		}).Once()

	botDto, err := underTest.strategyBotUseCase.Create(
		context.Background(), strategyBotOwnerID, aBotWrite())

	require.NoError(t, err)
	assert.Equal(t, strategyBotID, botDto.ID)
	assert.Equal(t, string(strategybot.StrategyBotStopped), botDto.RunState)
}

func TestStrategyBotUseCase_CreateRefusesATradingStrategyThisPersonCannotSee(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.tradingStrategyRepository.EXPECT().
		FindByID(mock.Anything, botsTradingStrategyID).
		Return(tradingstrategy.TradingStrategy{
			ID: botsTradingStrategyID, OwnerID: strategyBotStrangerID, Name: "別人的",
		}, nil).Once()

	_, err := underTest.strategyBotUseCase.Create(
		context.Background(), strategyBotOwnerID, aBotWrite())

	// Same error as a missing one, so the field cannot probe for other people's strategies.
	require.ErrorIs(t, err, tradingstrategy.ErrTradingStrategyNotFound)
}

func TestStrategyBotUseCase_ReadsAndListsOnlyThisPersonsBots(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotStopped), nil).Times(2)

	botDto, err := underTest.strategyBotUseCase.Get(
		context.Background(), strategyBotOwnerID, strategyBotID)
	require.NoError(t, err)
	assert.Equal(t, "早盤突破", botDto.Name)

	_, err = underTest.strategyBotUseCase.Get(
		context.Background(), strategyBotStrangerID, strategyBotID)

	require.ErrorIs(t, err, strategybot.ErrStrategyBotNotFound)
}

func TestStrategyBotUseCase_ListHandsBackAnEmptyListRatherThanARefusal(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.strategyBotRepository.EXPECT().
		ListByOwner(mock.Anything, strategyBotOwnerID).
		Return([]strategybot.StrategyBot{}, nil).Once()

	botDtos, err := underTest.strategyBotUseCase.List(
		context.Background(), strategyBotOwnerID, "")

	require.NoError(t, err)
	assert.Empty(t, botDtos)
}

func TestStrategyBotUseCase_UpdateRefusesWhileTheBotIsRunning(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.expectTheNamedTradingStrategyIsThisPersons()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Maybe()

	writeDto := aBotWrite()
	writeDto.ID = strategyBotID

	_, err := underTest.strategyBotUseCase.Update(
		context.Background(), strategyBotOwnerID, writeDto)

	// A round in flight could not say which version it used, so a running bot must be stopped first.
	require.ErrorIs(t, err, strategybot.ErrStrategyBotRunning)
}

func TestStrategyBotUseCase_DeleteDoesNotAskForAStopFirst(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()
	underTest.strategyBotRepository.EXPECT().Delete(mock.Anything, strategyBotID).Return(nil).Once()

	assert.NoError(t, underTest.strategyBotUseCase.Delete(
		context.Background(), strategyBotOwnerID, strategyBotID))
}

func TestStrategyBotUseCase_DeleteKeepsABotWhoseEntryOrderStillRests(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	*underTest.outstandingEntry = true
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()
	// No Delete expectation: deleting fails the test.

	err := underTest.strategyBotUseCase.Delete(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.ErrorIs(t, err, strategybot.ErrStrategyBotAutoOrderEntryOutstanding)
	assert.Contains(t, err.Error(), "這台機器人還有一張進場單掛在幣安上，請先關掉自動下單，等它撤單後再刪除")
}

func TestStrategyBotUseCase_DeleteReportsEntryOrdersThatCannotBeRead(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	*underTest.autoOrderReadFailure = errors.New("the database went away")
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotStopped), nil).Once()

	err := underTest.strategyBotUseCase.Delete(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.Error(t, err)
	assert.NotErrorIs(t, err, strategybot.ErrStrategyBotAutoOrderEntryOutstanding)
}

func TestStrategyBotUseCase_StartRefusesWithNowhereToBeSpokenTo(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.telegramDeliveryRepository.EXPECT().
		FindByUser(mock.Anything, strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{}, telegramdelivery.ErrTelegramDeliveryNotConfigured).Once()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotStopped), nil).Once()
	underTest.strategyBotRepository.EXPECT().
		CountRunningByOwner(mock.Anything, strategyBotOwnerID).Return(0, nil).Once()

	_, err := underTest.strategyBotUseCase.Start(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.ErrorIs(t, err, strategybot.ErrStrategyBotDeliveryNotConfigured)
}

func TestStrategyBotUseCase_StartRefusesAtTheRunningLimitWithoutStoppingAnything(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.telegramDeliveryRepository.EXPECT().
		FindByUser(mock.Anything, strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).Maybe()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotStopped), nil).Once()
	underTest.strategyBotRepository.EXPECT().
		CountRunningByOwner(mock.Anything, strategyBotOwnerID).Return(10, nil).Once()

	_, err := underTest.strategyBotUseCase.Start(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.ErrorIs(t, err, strategybot.ErrStrategyBotRunningLimitReached)
}

func TestStrategyBotUseCase_StartPutsTheBotToWorkDueImmediately(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	stopped := storedBot(strategybot.StrategyBotStopped)
	stopped.WatchedSymbols[0].LastSentSignal = string(position.SignalBuy)
	stopped.HaltReason = string(strategybot.StrategyBotHaltScriptFailed)

	underTest.telegramDeliveryRepository.EXPECT().
		FindByUser(mock.Anything, strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).Maybe()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).Return(stopped, nil).Maybe()
	underTest.strategyBotRepository.EXPECT().
		CountRunningByOwner(mock.Anything, strategyBotOwnerID).Return(0, nil).Once()
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, bot strategybot.StrategyBot) error {
			assert.Equal(t, string(strategybot.StrategyBotRunning), bot.RunState)
			assert.Equal(t, time.Date(2026, 9, 16, 13, 0, 0, 0, time.UTC), bot.NextRunAt)
			assert.Empty(t, bot.WatchedSymbols[0].LastSentSignal)
			assert.Empty(t, bot.HaltReason)

			return nil
		}).Once()

	botDto, err := underTest.strategyBotUseCase.Start(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, err)
	assert.Equal(t, string(strategybot.StrategyBotRunning), botDto.RunState)
}

func TestStrategyBotUseCase_StartingAlreadyRunningChangesNothing(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	running := storedBot(strategybot.StrategyBotRunning)
	running.WatchedSymbols[0].LastSentSignal = string(position.SignalBuy)

	underTest.telegramDeliveryRepository.EXPECT().
		FindByUser(mock.Anything, strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).Return(running, nil).Maybe()

	botDto, err := underTest.strategyBotUseCase.Start(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, err)
	assert.Equal(t, string(strategybot.StrategyBotRunning), botDto.RunState)
	// Starting again must not reset the last sent signal into a repeat message.
	assert.Equal(t, string(position.SignalBuy), botDto.WatchedSymbols[0].LastSentSignal)
}

func TestStrategyBotUseCase_StoppingAnAlreadyStoppedBotIsNotAFailure(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotStopped), nil).Once()
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	botDto, err := underTest.strategyBotUseCase.Stop(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, err)
	assert.Equal(t, string(strategybot.StrategyBotStopped), botDto.RunState)
}

func TestStrategyBotUseCase_StopRefusesToTouchSomebodyElsesBot(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()

	_, err := underTest.strategyBotUseCase.Stop(
		context.Background(), strategyBotStrangerID, strategyBotID)

	require.ErrorIs(t, err, strategybot.ErrStrategyBotNotFound)
}

func TestStrategyBotUseCase_ReportsStorageThatCouldNotAnswer(t *testing.T) {
	testCases := []struct {
		name    string
		arrange func(underTest strategyBotUseCaseUnderTest)
		act     func(underTest strategyBotUseCaseUnderTest) error
	}{
		{
			name: "deleting one that cannot be read",
			arrange: func(underTest strategyBotUseCaseUnderTest) {
				underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
					Return(strategybot.StrategyBot{}, errors.New("the database went away")).Once()
			},
			act: func(underTest strategyBotUseCaseUnderTest) error {
				return underTest.strategyBotUseCase.Delete(
					context.Background(), strategyBotOwnerID, strategyBotID)
			},
		},
		{
			name: "listing when the read fails",
			arrange: func(underTest strategyBotUseCaseUnderTest) {
				underTest.strategyBotRepository.EXPECT().
					ListByOwner(mock.Anything, strategyBotOwnerID).
					Return(nil, errors.New("the database went away")).Once()
			},
			act: func(underTest strategyBotUseCaseUnderTest) error {
				_, err := underTest.strategyBotUseCase.List(
					context.Background(), strategyBotOwnerID, "")

				return err
			},
		},
		{
			name: "starting when the delivery setting cannot be read",
			arrange: func(underTest strategyBotUseCaseUnderTest) {
				underTest.telegramDeliveryRepository.EXPECT().
					FindByUser(mock.Anything, strategyBotOwnerID).
					Return(telegramdelivery.TelegramDelivery{}, errors.New("the database went away")).Once()
			},
			act: func(underTest strategyBotUseCaseUnderTest) error {
				_, err := underTest.strategyBotUseCase.Start(
					context.Background(), strategyBotOwnerID, strategyBotID)

				return err
			},
		},
		{
			name: "starting when the running bots cannot be counted",
			arrange: func(underTest strategyBotUseCaseUnderTest) {
				underTest.telegramDeliveryRepository.EXPECT().
					FindByUser(mock.Anything, strategyBotOwnerID).
					Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).Once()
				underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
					Return(storedBot(strategybot.StrategyBotStopped), nil).Maybe()
				underTest.strategyBotRepository.EXPECT().
					CountRunningByOwner(mock.Anything, strategyBotOwnerID).
					Return(0, errors.New("the database went away")).Once()
			},
			act: func(underTest strategyBotUseCaseUnderTest) error {
				_, err := underTest.strategyBotUseCase.Start(
					context.Background(), strategyBotOwnerID, strategyBotID)

				return err
			},
		},
		{
			name: "starting when the new state cannot be written",
			arrange: func(underTest strategyBotUseCaseUnderTest) {
				underTest.telegramDeliveryRepository.EXPECT().
					FindByUser(mock.Anything, strategyBotOwnerID).
					Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).Once()
				underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
					Return(storedBot(strategybot.StrategyBotStopped), nil).Maybe()
				underTest.strategyBotRepository.EXPECT().
					CountRunningByOwner(mock.Anything, strategyBotOwnerID).Return(0, nil).Once()
				underTest.strategyBotRepository.EXPECT().
					UpdateRunState(mock.Anything, mock.Anything).
					Return(errors.New("the database went away")).Once()
			},
			act: func(underTest strategyBotUseCaseUnderTest) error {
				_, err := underTest.strategyBotUseCase.Start(
					context.Background(), strategyBotOwnerID, strategyBotID)

				return err
			},
		},
		{
			name: "stopping when the new state cannot be written",
			arrange: func(underTest strategyBotUseCaseUnderTest) {
				underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
					Return(storedBot(strategybot.StrategyBotRunning), nil).Maybe()
				underTest.strategyBotRepository.EXPECT().
					UpdateRunState(mock.Anything, mock.Anything).
					Return(errors.New("the database went away")).Once()
			},
			act: func(underTest strategyBotUseCaseUnderTest) error {
				_, err := underTest.strategyBotUseCase.Stop(
					context.Background(), strategyBotOwnerID, strategyBotID)

				return err
			},
		},
		{
			name: "creating when the write fails",
			arrange: func(underTest strategyBotUseCaseUnderTest) {
				underTest.expectTheNamedTradingStrategyIsThisPersons()
				underTest.strategyBotRepository.EXPECT().Save(mock.Anything, mock.Anything).
					Return(strategybot.StrategyBot{}, errors.New("the database went away")).Once()
			},
			act: func(underTest strategyBotUseCaseUnderTest) error {
				_, err := underTest.strategyBotUseCase.Create(
					context.Background(), strategyBotOwnerID, aBotWrite())

				return err
			},
		},
		{
			name: "rewriting when the bot cannot be read",
			arrange: func(underTest strategyBotUseCaseUnderTest) {
				underTest.expectTheNamedTradingStrategyIsThisPersons()
				underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
					Return(strategybot.StrategyBot{}, errors.New("the database went away")).Once()
			},
			act: func(underTest strategyBotUseCaseUnderTest) error {
				writeDto := aBotWrite()
				writeDto.ID = strategyBotID
				_, err := underTest.strategyBotUseCase.Update(
					context.Background(), strategyBotOwnerID, writeDto)

				return err
			},
		},
		{
			name: "rewriting when the write fails",
			arrange: func(underTest strategyBotUseCaseUnderTest) {
				underTest.expectTheNamedTradingStrategyIsThisPersons()
				underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
					Return(storedBot(strategybot.StrategyBotStopped), nil).Maybe()
				underTest.strategyBotRepository.EXPECT().Save(mock.Anything, mock.Anything).
					Return(strategybot.StrategyBot{}, errors.New("the database went away")).Once()
			},
			act: func(underTest strategyBotUseCaseUnderTest) error {
				writeDto := aBotWrite()
				writeDto.ID = strategyBotID
				_, err := underTest.strategyBotUseCase.Update(
					context.Background(), strategyBotOwnerID, writeDto)

				return err
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotUseCaseUnderTest(t)
			testCase.arrange(underTest)

			assert.Error(t, testCase.act(underTest))
		})
	}
}

func TestStrategyBotUseCase_RewriteRefusesATradingStrategyThisPersonCannotSee(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.tradingStrategyRepository.EXPECT().
		FindByID(mock.Anything, botsTradingStrategyID).
		Return(tradingstrategy.TradingStrategy{
			ID: botsTradingStrategyID, OwnerID: strategyBotStrangerID, Name: "別人的",
		}, nil).Once()

	writeDto := aBotWrite()
	writeDto.ID = strategyBotID

	_, err := underTest.strategyBotUseCase.Update(
		context.Background(), strategyBotOwnerID, writeDto)

	require.ErrorIs(t, err, tradingstrategy.ErrTradingStrategyNotFound)
}

func TestStrategyBotUseCase_TellsItsOwnerWhenABotStartsAndStops(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.telegramDeliveryRepository.EXPECT().
		FindByUser(mock.Anything, strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).Maybe()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotStopped), nil).Once()
	underTest.strategyBotRepository.EXPECT().
		CountRunningByOwner(mock.Anything, strategyBotOwnerID).Return(0, nil).Once()
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	_, err := underTest.strategyBotUseCase.Start(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, err)
	require.Len(t, underTest.announced(), 1)
	assert.Contains(t, underTest.announced()[0], "【已啟動】早盤突破")
}

func TestStrategyBotUseCase_SaysNothingWhenTheButtonChangedNothing(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.telegramDeliveryRepository.EXPECT().
		FindByUser(mock.Anything, strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).Maybe()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()
	_, err := underTest.strategyBotUseCase.Start(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, err)
	assert.Empty(t, underTest.announced())
}

func TestStrategyBotUseCase_StopsEvenWhenItCannotSaySo(t *testing.T) {
	// A notice that cannot be queued does not make the stop fail: the bot has stopped, and reporting a failure would
	// only make its owner press again.
	underTest := newStrategyBotUseCaseUnderTest(t)
	*underTest.enqueueFailure = errors.New("the database went away")

	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	stoppedBot, err := underTest.strategyBotUseCase.Stop(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, err)
	assert.Equal(t, string(strategybot.StrategyBotStopped), stoppedBot.RunState)
}

func TestStrategyBotUseCase_QueuesWhatABotSaysAboutItselfForAnHour(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	_, err := underTest.strategyBotUseCase.Stop(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, err)
	require.Len(t, *underTest.queuedAnnouncements, 1)
	queued := (*underTest.queuedAnnouncements)[0]
	assert.Equal(t, strategyBotID, queued.StrategyBotID)
	assert.Equal(t, strategyBotOwnerID, queued.RecipientUserID)
	assert.Equal(t, string(pendingmessage.PendingMessageLifecycle), queued.Kind)
	assert.Nil(t, queued.RoundDueAt)
	assert.Equal(t, time.Date(2026, 9, 16, 14, 0, 0, 0, time.UTC), queued.ExpiresAt)
}

func TestStrategyBotUseCase_ListsWhatABotHasBeenDoing(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()
	underTest.strategyBotRunRecordRepository.EXPECT().
		ListLatestByBot(mock.Anything, strategyBotID, "").
		Return([]strategybot.StrategyBotRunRecord{
			{RunNumber: 2, RanAt: time.Date(2026, 9, 16, 13, 5, 0, 0, time.UTC), Result: "buy"},
			{RunNumber: 1, RanAt: time.Date(2026, 9, 16, 13, 0, 0, 0, time.UTC), Result: "hold"},
		}, nil).Once()

	runRecords, err := underTest.strategyBotUseCase.ListRunRecords(
		context.Background(), strategyBotOwnerID, strategyBotID, "")

	require.NoError(t, err)
	require.Len(t, runRecords, 2)
	assert.Equal(t, 2, runRecords[0].RunNumber)
	assert.Equal(t, "buy", runRecords[0].Result)
	assert.Equal(t, time.Date(2026, 9, 16, 13, 5, 0, 0, time.UTC), runRecords[0].RanAt)
}

func TestStrategyBotUseCase_RefusesSomebodyElsesHistory(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()

	_, err := underTest.strategyBotUseCase.ListRunRecords(
		context.Background(), strategyBotStrangerID, strategyBotID, "")

	require.ErrorIs(t, err, strategybot.ErrStrategyBotNotFound)
}

// The system does not lend, so a bot may not suggest borrowing; the refusal reuses the replay's error.
func TestStrategyBotUseCase_CreateRefusesBorrowing(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.expectTheNamedTradingStrategyIsThisPersons()

	writeDto := aBotWrite()
	writeDto.PositionPlan = strategybot.PositionPlanSettingsDto{Capital: decimal.NewFromInt(150)}
	writeDto.DeclaredLeverage = decimal.RequireFromString("1.8")

	_, err := underTest.strategyBotUseCase.Create(
		context.Background(), strategyBotOwnerID, writeDto)

	require.Error(t, err)
	require.ErrorIs(t, err, strategybot.ErrStrategyBotValidation)
	assert.Contains(t, err.Error(),
		"這個系統只重演現貨，開不了槓桿——現貨是拿現金換東西，沒有人借錢給你")
}

// aStoppedBotWatchingBitcoinAndEthereum last said buy on BTC; ETH holds whatever position is given.
func aStoppedBotWatchingBitcoinAndEthereum(ethereumPosition string) strategybot.StrategyBot {
	bot := storedBot(strategybot.StrategyBotStopped)
	bot.WatchedSymbols = []strategybot.StrategyBotWatchedSymbol{
		{StrategyBotID: strategyBotID, Symbol: "BTCUSDT", LastSentSignal: string(position.SignalBuy)},
		{StrategyBotID: strategyBotID, Symbol: "ETHUSDT", AutoOrderPositionDirection: ethereumPosition},
	}

	return bot
}

func TestStrategyBotUseCase_RewritesTheListOfWatchedSymbols(t *testing.T) {
	testCases := []struct {
		name            string
		ethereumHolds   string
		ethereumInWork  bool
		writtenSymbols  []string
		expectedSaved   []string
		expectedRefusal error
		expectedMessage string
	}{
		{name: "a symbol added beside the ones kept", writtenSymbols: []string{"BTCUSDT", "ETHUSDT", "SOLUSDT"},
			expectedSaved: []string{"BTCUSDT", "ETHUSDT", "SOLUSDT"}},
		{name: "a flat symbol removed", writtenSymbols: []string{"BTCUSDT"}, expectedSaved: []string{"BTCUSDT"}},
		{name: "a symbol still holding a position cannot be removed", ethereumHolds: "long",
			writtenSymbols: []string{"BTCUSDT"}, expectedRefusal: strategybot.ErrStrategyBotWatchedSymbolHoldsPosition,
			expectedMessage: "ETHUSDT 還有機器人持倉，要先讓它空手才能移除"},
		{name: "a symbol with an auto order not yet done cannot be removed", ethereumInWork: true,
			writtenSymbols: []string{"BTCUSDT"}, expectedRefusal: strategybot.ErrStrategyBotWatchedSymbolAutoOrderOutstanding,
			expectedMessage: "ETHUSDT 還有沒做完的自動下單，要等它做完才能移除"},
		{name: "a symbol holding a position may stay", ethereumHolds: "long",
			writtenSymbols: []string{"ETHUSDT", "BTCUSDT"}, expectedSaved: []string{"ETHUSDT", "BTCUSDT"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotUseCaseUnderTest(t)
			underTest.expectTheNamedTradingStrategyIsThisPersons()
			underTest.unsettledAutoOrderSymbols["ETHUSDT"] = testCase.ethereumInWork
			stored := aStoppedBotWatchingBitcoinAndEthereum(testCase.ethereumHolds)
			underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).Return(stored, nil).Maybe()
			if testCase.expectedRefusal == nil {
				underTest.strategyBotRepository.EXPECT().Save(mock.Anything, mock.Anything).
					RunAndReturn(func(_ context.Context, bot strategybot.StrategyBot) (strategybot.StrategyBot, error) {
						assert.Equal(t, testCase.expectedSaved, bot.Symbols())

						return bot, nil
					}).Once()
			}
			writeDto := aBotWrite()
			writeDto.ID = strategyBotID
			writeDto.Symbols = testCase.writtenSymbols

			_, err := underTest.strategyBotUseCase.Update(
				context.Background(), strategyBotOwnerID, writeDto)

			if testCase.expectedRefusal == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, testCase.expectedRefusal)
			assert.ErrorContains(t, err, testCase.expectedMessage)
		})
	}
}

func TestStrategyBotUseCase_StartRevivesEveryWatchedSymbolButKeepsWhatAutoOrdersOpened(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	stopped := aStoppedBotWatchingBitcoinAndEthereum("long")
	stopped.WatchedSymbols[1].AutoOrderPositionQuantity = decimal.RequireFromString("0.5")
	stopped.WatchedSymbols[1].HaltReason = string(strategybot.StrategyBotHaltScriptFailed)
	stopped.WatchedSymbols[1].Conflicting = true
	underTest.telegramDeliveryRepository.EXPECT().FindByUser(mock.Anything, strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).Maybe()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).Return(stopped, nil).Maybe()
	underTest.strategyBotRepository.EXPECT().CountRunningByOwner(mock.Anything, strategyBotOwnerID).Return(0, nil).Once()
	started := strategybot.StrategyBot{}
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, bot strategybot.StrategyBot) error {
			started = bot

			return nil
		}).Once()

	_, err := underTest.strategyBotUseCase.Start(context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, err)
	for _, watchedSymbol := range started.WatchedSymbols {
		assert.Empty(t, watchedSymbol.LastSentSignal, watchedSymbol.Symbol)
		assert.Empty(t, watchedSymbol.HaltReason, watchedSymbol.Symbol)
		assert.False(t, watchedSymbol.Conflicting, watchedSymbol.Symbol)
	}
	ethereum, _ := started.WatchedSymbol("ETHUSDT")
	assert.Equal(t, "long", ethereum.AutoOrderPositionDirection)
	assert.True(t, decimal.RequireFromString("0.5").Equal(ethereum.AutoOrderPositionQuantity))
	require.Len(t, underTest.announced(), 1)
	assert.Contains(t, underTest.announced()[0], "【已啟動】早盤突破 · BTCUSDT、ETHUSDT")
	assert.Contains(t, underTest.announced()[0], "它開始盯這 2 檔了")
}

func TestStrategyBotUseCase_KeepsTheSymbolsWhenItCannotTellWhetherOneIsDone(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	underTest.expectTheNamedTradingStrategyIsThisPersons()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(aStoppedBotWatchingBitcoinAndEthereum(""), nil).Maybe()
	*underTest.autoOrderReadFailure = errors.New("the database went away")
	writeDto := aBotWrite()
	writeDto.ID = strategyBotID

	_, err := underTest.strategyBotUseCase.Update(context.Background(), strategyBotOwnerID, writeDto)

	require.ErrorIs(t, err, *underTest.autoOrderReadFailure)
}

func TestStrategyBotUseCase_KeepsTheSymbolsWhenTheBotCannotBeHeld(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	underTest.expectTheNamedTradingStrategyIsThisPersons()
	lockFailure := errors.New("the database went away")
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(aStoppedBotWatchingBitcoinAndEthereum(""), nil).Once()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(strategybot.StrategyBot{}, lockFailure).Once()
	writeDto := aBotWrite()
	writeDto.ID = strategyBotID

	_, err := underTest.strategyBotUseCase.Update(context.Background(), strategyBotOwnerID, writeDto)

	require.ErrorIs(t, err, lockFailure)
}

func TestStrategyBotUseCase_RefusesAHistoryNarrowedToAnUnreadableSymbol(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()

	_, err := underTest.strategyBotUseCase.ListRunRecords(
		context.Background(), strategyBotOwnerID, strategyBotID, "BTC\x00USDT")

	require.ErrorIs(t, err, strategybot.ErrStrategyBotValidation)
}

func TestStrategyBotUseCase_RefusesAContractBotWhenAnyOfItsSymbolsCannotBeTraded(t *testing.T) {
	testCases := []struct {
		name            string
		dogeWatched     bool
		dogeLadder      []contractmarketdata.ContractMaintenanceMarginTier
		expectedRefusal string
	}{
		{name: "one symbol nobody follows", dogeWatched: false, expectedRefusal: "DOGEUSDT 不在合約追蹤名單上"},
		{name: "one symbol allowing less leverage than the bot's", dogeWatched: true,
			dogeLadder:      []contractmarketdata.ContractMaintenanceMarginTier{{Symbol: "DOGEUSDT", Tier: 1, MaximumLeverage: 20}},
			expectedRefusal: "DOGEUSDT 最高只能開 20 倍槓桿"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotUseCaseUnderTest(t)
			underTest.expectTheNamedTradingStrategyIsOfKind(market.MarketDataKindContractKCandle)
			underTest.expectTheContract(true, aLadderAllowing(125))
			underTest.contractTradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "DOGEUSDT").
				Return(tradingsymbol.ContractTradingSymbol{Symbol: "DOGEUSDT", IsWatched: testCase.dogeWatched}, true, nil).Once()
			underTest.contractMaintenanceMarginTierRepository.EXPECT().ListBySymbol(mock.Anything, "DOGEUSDT").
				Return(testCase.dogeLadder, nil).Once()
			writeDto := aContractBotWrite()
			writeDto.Symbols = []string{"BTCUSDT", "DOGEUSDT"}
			writeDto.DeclaredLeverage = decimal.NewFromInt(50)

			_, err := underTest.strategyBotUseCase.Create(
				context.Background(), strategyBotOwnerID, writeDto)

			require.ErrorIs(t, err, strategybot.ErrStrategyBotValidation)
			assert.ErrorContains(t, err, testCase.expectedRefusal)
		})
	}
}

// A start pressed between the first read and the lock is seen under the lock, so symbols never change under a running
// round.
func TestStrategyBotUseCase_RefusesARewriteOfABotStartedMeanwhile(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	underTest.expectTheNamedTradingStrategyIsThisPersons()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(aStoppedBotWatchingBitcoinAndEthereum(""), nil).Once()
	underTest.strategyBotRepository.EXPECT().FindByID(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()
	writeDto := aBotWrite()
	writeDto.ID = strategyBotID

	_, err := underTest.strategyBotUseCase.Update(context.Background(), strategyBotOwnerID, writeDto)

	require.ErrorIs(t, err, strategybot.ErrStrategyBotRunning)
}

func TestStrategyBotAccessUseCase_HaltForRefusedMessageLeavesTheBotRunningForAReasonThatHaltsNothing(t *testing.T) {
	testCases := []struct {
		name    string
		refusal pendingmessage.PendingMessageAbandonReasonVo
	}{
		{name: "an expired message was never refused", refusal: pendingmessage.PendingMessageAbandonedExpired},
		{name: "a reason nobody knows", refusal: "somethingNew"},
		{name: "no reason at all", refusal: ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			transactionRepository := strategybot.NewMockTransactionRepository(t)
			transactionRepository.EXPECT().Atomically(mock.Anything, mock.Anything).
				RunAndReturn(func(ctx context.Context, work func(context.Context) error) error {
					return work(ctx)
				}).Once()
			strategyBotRepository := strategybot.NewMockStrategyBotRepository(t)
			strategyBotRepository.EXPECT().FindByIDLocked(mock.Anything, uint(3)).
				Return(strategybot.StrategyBot{ID: 3, RunState: string(strategybot.StrategyBotRunning)}, nil).Once()
			// No UpdateRunState expectation: a bot that was not halted is not written.
			strategyBotAccessUseCase := strategybot.NewStrategyBotAccessUseCase(strategyBotRepository, transactionRepository)

			err := strategyBotAccessUseCase.HaltForRefusedMessage(
				context.Background(), 3, testCase.refusal, time.Date(2026, 10, 2, 8, 0, 0, 0, time.UTC))

			assert.ErrorIs(t, err, strategybot.ErrStrategyBotHaltReasonUnknown)
		})
	}
}
