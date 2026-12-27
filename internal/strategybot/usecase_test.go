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
	"go.uber.org/mock/gomock"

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
	controller := gomock.NewController(t)

	strategyBotRepository := strategybot.NewMockStrategyBotRepository(t)
	// 歷史寫入與這些測試無關，一律放行。
	strategyBotRunRecordRepository := strategybot.NewMockStrategyBotRunRecordRepository(t)
	strategyBotRunRecordRepository.EXPECT().Append(mock.Anything, mock.Anything).Return(1, nil).Maybe()
	tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(t)
	telegramDeliveryRepository := telegramdelivery.NewMockTelegramDeliveryRepository(t)
	binanceTradingKeyRepository := binancetradingkey.NewMockBinanceTradingKeyRepository(t)
	now := func() time.Time { return time.Date(2026, 9, 16, 13, 0, 0, 0, time.UTC) }

	// 啟動與停止會寫一則待送通知；寄送是郵差的事，這裡一則都不該直接送出。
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

	contractTradingSymbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(controller)
	contractMaintenanceMarginTierRepository := contractmarketdata.NewMockContractMaintenanceMarginTierRepository(controller)
	// The rounds' auto orders, read back beside the history; none unless a test stores some.
	storedAutoOrders := []autoorder.ContractAutoOrder{}
	autoOrderReadFailure := error(nil)
	contractAutoOrderRepository := autoorder.NewMockContractAutoOrderRepository(t)
	contractAutoOrderRepository.EXPECT().FindByBotRunNumbers(mock.Anything, mock.Anything, mock.Anything).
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

	// A rewrite is one transaction; the mock runs it inline, so the real rollback is a storage test.
	transactionRepository := strategybot.NewMockTransactionRepository(t)
	transactionRepository.EXPECT().Atomically(mock.Anything, mock.Anything).
		RunAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
			return work(executionContext)
		}).Maybe()
	// The locked read answers whatever the plain read is set up to answer in each test.
	strategyBotRepository.EXPECT().FindOneLocked(mock.Anything, mock.Anything).
		RunAndReturn(func(executionContext context.Context, id uint) (strategybot.StrategyBot, error) {
			return strategyBotRepository.FindOne(executionContext, id)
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

func (underTest strategyBotUseCaseUnderTest) expectTheNamedTradingStrategyIsThisPersons() {
	underTest.tradingStrategyRepository.EXPECT().
		FindOne(mock.Anything, botsTradingStrategyID).
		Return(tradingstrategy.TradingStrategy{
			ID: botsTradingStrategyID, OwnerID: strategyBotOwnerID, Name: "黃金交叉",
		}, nil).Once()
}

func (underTest strategyBotUseCaseUnderTest) announced() []string {
	return *underTest.announcements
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

func TestStrategyBotUseCaseCreateChecksTheNamedTradingStrategyIsThisPersons(t *testing.T) {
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

	botDto, createError := underTest.strategyBotUseCase.CreateStrategyBot(
		context.Background(), strategyBotOwnerID, aBotWrite())

	require.NoError(t, createError)
	assert.Equal(t, strategyBotID, botDto.ID)
	assert.Equal(t, string(strategybot.StrategyBotStopped), botDto.RunState)
}

func TestStrategyBotUseCaseCreateRefusesATradingStrategyThisPersonCannotSee(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.tradingStrategyRepository.EXPECT().
		FindOne(mock.Anything, botsTradingStrategyID).
		Return(tradingstrategy.TradingStrategy{
			ID: botsTradingStrategyID, OwnerID: strategyBotStrangerID, Name: "別人的",
		}, nil).Once()

	_, createError := underTest.strategyBotUseCase.CreateStrategyBot(
		context.Background(), strategyBotOwnerID, aBotWrite())

	// Same error as a missing one, so the field cannot probe for other people's strategies.
	require.ErrorIs(t, createError, tradingstrategy.ErrTradingStrategyNotFound)
}

func TestStrategyBotUseCaseReadsAndListsOnlyThisPersonsBots(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotStopped), nil).Times(2)

	botDto, getError := underTest.strategyBotUseCase.GetStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)
	require.NoError(t, getError)
	assert.Equal(t, "早盤突破", botDto.Name)

	_, strangerError := underTest.strategyBotUseCase.GetStrategyBot(
		context.Background(), strategyBotStrangerID, strategyBotID)

	require.ErrorIs(t, strangerError, strategybot.ErrStrategyBotNotFound)
}

func TestStrategyBotUseCaseListHandsBackAnEmptyListRatherThanARefusal(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.strategyBotRepository.EXPECT().
		FindAllByOwner(mock.Anything, strategyBotOwnerID).
		Return([]strategybot.StrategyBot{}, nil).Once()

	botDtos, listError := underTest.strategyBotUseCase.ListStrategyBots(
		context.Background(), strategyBotOwnerID, "")

	require.NoError(t, listError)
	assert.Empty(t, botDtos)
}

func TestStrategyBotUseCaseUpdateRefusesWhileTheBotIsRunning(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.expectTheNamedTradingStrategyIsThisPersons()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Maybe()

	writeDto := aBotWrite()
	writeDto.ID = strategyBotID

	_, updateError := underTest.strategyBotUseCase.UpdateStrategyBot(
		context.Background(), strategyBotOwnerID, writeDto)

	// A round in flight could not say which version it used, so a running bot must be stopped first.
	require.ErrorIs(t, updateError, strategybot.ErrStrategyBotRunning)
}

func TestStrategyBotUseCaseDeleteDoesNotAskForAStopFirst(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()
	underTest.strategyBotRepository.EXPECT().Delete(mock.Anything, strategyBotID).Return(nil).Once()

	assert.NoError(t, underTest.strategyBotUseCase.DeleteStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID))
}

func TestStrategyBotUseCaseDeleteKeepsABotWhoseEntryOrderStillRests(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	*underTest.outstandingEntry = true
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()
	// No Delete expectation: deleting fails the test.

	deleteError := underTest.strategyBotUseCase.DeleteStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.ErrorIs(t, deleteError, strategybot.ErrStrategyBotAutoOrderEntryOutstanding)
	assert.Contains(t, deleteError.Error(), "這台機器人還有一張進場單掛在幣安上，請先關掉自動下單，等它撤單後再刪除")
}

func TestStrategyBotUseCaseDeleteReportsEntryOrdersThatCannotBeRead(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	*underTest.autoOrderReadFailure = errors.New("the database went away")
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotStopped), nil).Once()

	deleteError := underTest.strategyBotUseCase.DeleteStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.Error(t, deleteError)
	assert.NotErrorIs(t, deleteError, strategybot.ErrStrategyBotAutoOrderEntryOutstanding)
}

func TestStrategyBotUseCaseStartRefusesWithNowhereToBeSpokenTo(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.telegramDeliveryRepository.EXPECT().
		FindOneByUser(mock.Anything, strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{}, telegramdelivery.ErrTelegramDeliveryNotConfigured).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotStopped), nil).Once()
	underTest.strategyBotRepository.EXPECT().
		CountRunningByOwner(mock.Anything, strategyBotOwnerID).Return(0, nil).Once()

	_, startError := underTest.strategyBotUseCase.StartStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.ErrorIs(t, startError, strategybot.ErrStrategyBotDeliveryNotConfigured)
}

func TestStrategyBotUseCaseStartRefusesAtTheRunningLimitWithoutStoppingAnything(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.telegramDeliveryRepository.EXPECT().
		FindOneByUser(mock.Anything, strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).Maybe()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotStopped), nil).Once()
	underTest.strategyBotRepository.EXPECT().
		CountRunningByOwner(mock.Anything, strategyBotOwnerID).Return(10, nil).Once()

	_, startError := underTest.strategyBotUseCase.StartStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.ErrorIs(t, startError, strategybot.ErrStrategyBotRunningLimitReached)
}

func TestStrategyBotUseCaseStartPutsTheBotToWorkDueImmediately(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	stopped := storedBot(strategybot.StrategyBotStopped)
	stopped.WatchedSymbols[0].LastSentSignal = string(position.SignalBuy)
	stopped.HaltReason = string(strategybot.StrategyBotHaltScriptFailed)

	underTest.telegramDeliveryRepository.EXPECT().
		FindOneByUser(mock.Anything, strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).Maybe()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).Return(stopped, nil).Maybe()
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

	botDto, startError := underTest.strategyBotUseCase.StartStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, startError)
	assert.Equal(t, string(strategybot.StrategyBotRunning), botDto.RunState)
}

func TestStrategyBotUseCaseStartingAlreadyRunningChangesNothing(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	running := storedBot(strategybot.StrategyBotRunning)
	running.WatchedSymbols[0].LastSentSignal = string(position.SignalBuy)

	underTest.telegramDeliveryRepository.EXPECT().
		FindOneByUser(mock.Anything, strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).Return(running, nil).Maybe()

	botDto, startError := underTest.strategyBotUseCase.StartStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, startError)
	assert.Equal(t, string(strategybot.StrategyBotRunning), botDto.RunState)
	// Starting again must not reset the last sent signal into a repeat message.
	assert.Equal(t, string(position.SignalBuy), botDto.WatchedSymbols[0].LastSentSignal)
}

func TestStrategyBotUseCaseStoppingAnAlreadyStoppedBotIsNotAFailure(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotStopped), nil).Once()
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	botDto, stopError := underTest.strategyBotUseCase.StopStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, stopError)
	assert.Equal(t, string(strategybot.StrategyBotStopped), botDto.RunState)
}

func TestStrategyBotUseCaseStopRefusesToTouchSomebodyElsesBot(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()

	_, stopError := underTest.strategyBotUseCase.StopStrategyBot(
		context.Background(), strategyBotStrangerID, strategyBotID)

	require.ErrorIs(t, stopError, strategybot.ErrStrategyBotNotFound)
}

func TestStrategyBotUseCaseReportsStorageThatCouldNotAnswer(t *testing.T) {
	testCases := []struct {
		name    string
		arrange func(underTest strategyBotUseCaseUnderTest)
		act     func(underTest strategyBotUseCaseUnderTest) error
	}{
		{
			name: "deleting one that cannot be read",
			arrange: func(underTest strategyBotUseCaseUnderTest) {
				underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
					Return(strategybot.StrategyBot{}, errors.New("the database went away")).Once()
			},
			act: func(underTest strategyBotUseCaseUnderTest) error {
				return underTest.strategyBotUseCase.DeleteStrategyBot(
					context.Background(), strategyBotOwnerID, strategyBotID)
			},
		},
		{
			name: "listing when the read fails",
			arrange: func(underTest strategyBotUseCaseUnderTest) {
				underTest.strategyBotRepository.EXPECT().
					FindAllByOwner(mock.Anything, strategyBotOwnerID).
					Return(nil, errors.New("the database went away")).Once()
			},
			act: func(underTest strategyBotUseCaseUnderTest) error {
				_, listError := underTest.strategyBotUseCase.ListStrategyBots(
					context.Background(), strategyBotOwnerID, "")

				return listError
			},
		},
		{
			name: "starting when the delivery setting cannot be read",
			arrange: func(underTest strategyBotUseCaseUnderTest) {
				underTest.telegramDeliveryRepository.EXPECT().
					FindOneByUser(mock.Anything, strategyBotOwnerID).
					Return(telegramdelivery.TelegramDelivery{}, errors.New("the database went away")).Once()
			},
			act: func(underTest strategyBotUseCaseUnderTest) error {
				_, startError := underTest.strategyBotUseCase.StartStrategyBot(
					context.Background(), strategyBotOwnerID, strategyBotID)

				return startError
			},
		},
		{
			name: "starting when the running bots cannot be counted",
			arrange: func(underTest strategyBotUseCaseUnderTest) {
				underTest.telegramDeliveryRepository.EXPECT().
					FindOneByUser(mock.Anything, strategyBotOwnerID).
					Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).Once()
				underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
					Return(storedBot(strategybot.StrategyBotStopped), nil).Maybe()
				underTest.strategyBotRepository.EXPECT().
					CountRunningByOwner(mock.Anything, strategyBotOwnerID).
					Return(0, errors.New("the database went away")).Once()
			},
			act: func(underTest strategyBotUseCaseUnderTest) error {
				_, startError := underTest.strategyBotUseCase.StartStrategyBot(
					context.Background(), strategyBotOwnerID, strategyBotID)

				return startError
			},
		},
		{
			name: "starting when the new state cannot be written",
			arrange: func(underTest strategyBotUseCaseUnderTest) {
				underTest.telegramDeliveryRepository.EXPECT().
					FindOneByUser(mock.Anything, strategyBotOwnerID).
					Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).Once()
				underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
					Return(storedBot(strategybot.StrategyBotStopped), nil).Maybe()
				underTest.strategyBotRepository.EXPECT().
					CountRunningByOwner(mock.Anything, strategyBotOwnerID).Return(0, nil).Once()
				underTest.strategyBotRepository.EXPECT().
					UpdateRunState(mock.Anything, mock.Anything).
					Return(errors.New("the database went away")).Once()
			},
			act: func(underTest strategyBotUseCaseUnderTest) error {
				_, startError := underTest.strategyBotUseCase.StartStrategyBot(
					context.Background(), strategyBotOwnerID, strategyBotID)

				return startError
			},
		},
		{
			name: "stopping when the new state cannot be written",
			arrange: func(underTest strategyBotUseCaseUnderTest) {
				underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
					Return(storedBot(strategybot.StrategyBotRunning), nil).Maybe()
				underTest.strategyBotRepository.EXPECT().
					UpdateRunState(mock.Anything, mock.Anything).
					Return(errors.New("the database went away")).Once()
			},
			act: func(underTest strategyBotUseCaseUnderTest) error {
				_, stopError := underTest.strategyBotUseCase.StopStrategyBot(
					context.Background(), strategyBotOwnerID, strategyBotID)

				return stopError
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
				_, createError := underTest.strategyBotUseCase.CreateStrategyBot(
					context.Background(), strategyBotOwnerID, aBotWrite())

				return createError
			},
		},
		{
			name: "rewriting when the bot cannot be read",
			arrange: func(underTest strategyBotUseCaseUnderTest) {
				underTest.expectTheNamedTradingStrategyIsThisPersons()
				underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
					Return(strategybot.StrategyBot{}, errors.New("the database went away")).Once()
			},
			act: func(underTest strategyBotUseCaseUnderTest) error {
				writeDto := aBotWrite()
				writeDto.ID = strategyBotID
				_, updateError := underTest.strategyBotUseCase.UpdateStrategyBot(
					context.Background(), strategyBotOwnerID, writeDto)

				return updateError
			},
		},
		{
			name: "rewriting when the write fails",
			arrange: func(underTest strategyBotUseCaseUnderTest) {
				underTest.expectTheNamedTradingStrategyIsThisPersons()
				underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
					Return(storedBot(strategybot.StrategyBotStopped), nil).Maybe()
				underTest.strategyBotRepository.EXPECT().Save(mock.Anything, mock.Anything).
					Return(strategybot.StrategyBot{}, errors.New("the database went away")).Once()
			},
			act: func(underTest strategyBotUseCaseUnderTest) error {
				writeDto := aBotWrite()
				writeDto.ID = strategyBotID
				_, updateError := underTest.strategyBotUseCase.UpdateStrategyBot(
					context.Background(), strategyBotOwnerID, writeDto)

				return updateError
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

func TestStrategyBotUseCaseRewriteRefusesATradingStrategyThisPersonCannotSee(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.tradingStrategyRepository.EXPECT().
		FindOne(mock.Anything, botsTradingStrategyID).
		Return(tradingstrategy.TradingStrategy{
			ID: botsTradingStrategyID, OwnerID: strategyBotStrangerID, Name: "別人的",
		}, nil).Once()

	writeDto := aBotWrite()
	writeDto.ID = strategyBotID

	_, updateError := underTest.strategyBotUseCase.UpdateStrategyBot(
		context.Background(), strategyBotOwnerID, writeDto)

	require.ErrorIs(t, updateError, tradingstrategy.ErrTradingStrategyNotFound)
}

func TestStrategyBotUseCaseTellsItsOwnerWhenABotStartsAndStops(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.telegramDeliveryRepository.EXPECT().
		FindOneByUser(mock.Anything, strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).Maybe()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotStopped), nil).Once()
	underTest.strategyBotRepository.EXPECT().
		CountRunningByOwner(mock.Anything, strategyBotOwnerID).Return(0, nil).Once()
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	_, startError := underTest.strategyBotUseCase.StartStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, startError)
	require.Len(t, underTest.announced(), 1)
	assert.Contains(t, underTest.announced()[0], "【已啟動】早盤突破")
}

func TestStrategyBotUseCaseSaysNothingWhenTheButtonChangedNothing(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.telegramDeliveryRepository.EXPECT().
		FindOneByUser(mock.Anything, strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).Maybe()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()
	_, startError := underTest.strategyBotUseCase.StartStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, startError)
	assert.Empty(t, underTest.announced())
}

func TestStrategyBotUseCaseStopsEvenWhenItCannotSaySo(t *testing.T) {
	// 通知寫不進待送訊息不代表停止失敗：機器人已經停了，回報失敗只會讓人再按一次。
	underTest := newStrategyBotUseCaseUnderTest(t)
	*underTest.enqueueFailure = errors.New("the database went away")

	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	stoppedBot, stopError := underTest.strategyBotUseCase.StopStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, stopError)
	assert.Equal(t, string(strategybot.StrategyBotStopped), stoppedBot.RunState)
}

func TestStrategyBotUseCaseQueuesWhatABotSaysAboutItselfForAnHour(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).Return(nil).Once()

	_, stopError := underTest.strategyBotUseCase.StopStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, stopError)
	require.Len(t, *underTest.queuedAnnouncements, 1)
	queued := (*underTest.queuedAnnouncements)[0]
	assert.Equal(t, strategyBotID, queued.StrategyBotID)
	assert.Equal(t, strategyBotOwnerID, queued.RecipientUserID)
	assert.Equal(t, string(pendingmessage.PendingMessageLifecycle), queued.Kind)
	assert.Nil(t, queued.RoundDueAt)
	assert.Equal(t, time.Date(2026, 9, 16, 14, 0, 0, 0, time.UTC), queued.ExpiresAt)
}

func TestStrategyBotUseCaseListsWhatABotHasBeenDoing(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()
	underTest.strategyBotRunRecordRepository.EXPECT().
		FindLatestByBot(mock.Anything, strategyBotID, "").
		Return([]strategybot.StrategyBotRunRecord{
			{RunNumber: 2, RanAt: time.Date(2026, 9, 16, 13, 5, 0, 0, time.UTC), Result: "buy"},
			{RunNumber: 1, RanAt: time.Date(2026, 9, 16, 13, 0, 0, 0, time.UTC), Result: "hold"},
		}, nil).Once()

	runRecords, listError := underTest.strategyBotUseCase.ListRunRecords(
		context.Background(), strategyBotOwnerID, strategyBotID, "")

	require.NoError(t, listError)
	require.Len(t, runRecords, 2)
	assert.Equal(t, 2, runRecords[0].RunNumber)
	assert.Equal(t, "buy", runRecords[0].Result)
	assert.Equal(t, time.Date(2026, 9, 16, 13, 5, 0, 0, time.UTC), runRecords[0].RanAt)
}

func TestStrategyBotUseCaseRefusesSomebodyElsesHistory(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()

	_, listError := underTest.strategyBotUseCase.ListRunRecords(
		context.Background(), strategyBotStrangerID, strategyBotID, "")

	require.ErrorIs(t, listError, strategybot.ErrStrategyBotNotFound)
}

// The system does not lend, so a bot may not suggest borrowing; the refusal reuses the replay's error.
func TestStrategyBotUseCaseCreateRefusesBorrowing(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)

	underTest.expectTheNamedTradingStrategyIsThisPersons()

	writeDto := aBotWrite()
	writeDto.PositionPlan = strategybot.PositionPlanSettingsDto{Capital: decimal.NewFromInt(150)}
	writeDto.DeclaredLeverage = decimal.RequireFromString("1.8")

	_, createError := underTest.strategyBotUseCase.CreateStrategyBot(
		context.Background(), strategyBotOwnerID, writeDto)

	require.Error(t, createError)
	require.ErrorIs(t, createError, strategybot.ErrStrategyBotValidation)
	assert.Contains(t, createError.Error(),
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

func TestStrategyBotUseCaseRewritesTheListOfWatchedSymbols(t *testing.T) {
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
			underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).Return(stored, nil).Maybe()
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

			_, updateError := underTest.strategyBotUseCase.UpdateStrategyBot(
				context.Background(), strategyBotOwnerID, writeDto)

			if testCase.expectedRefusal == nil {
				require.NoError(t, updateError)
				return
			}
			require.ErrorIs(t, updateError, testCase.expectedRefusal)
			assert.ErrorContains(t, updateError, testCase.expectedMessage)
		})
	}
}

func TestStrategyBotUseCaseStartRevivesEveryWatchedSymbolButKeepsWhatAutoOrdersOpened(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	stopped := aStoppedBotWatchingBitcoinAndEthereum("long")
	stopped.WatchedSymbols[1].AutoOrderPositionQuantity = decimal.RequireFromString("0.5")
	stopped.WatchedSymbols[1].HaltReason = string(strategybot.StrategyBotHaltScriptFailed)
	stopped.WatchedSymbols[1].Conflicting = true
	underTest.telegramDeliveryRepository.EXPECT().FindOneByUser(mock.Anything, strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).Maybe()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).Return(stopped, nil).Maybe()
	underTest.strategyBotRepository.EXPECT().CountRunningByOwner(mock.Anything, strategyBotOwnerID).Return(0, nil).Once()
	started := strategybot.StrategyBot{}
	underTest.strategyBotRepository.EXPECT().UpdateRunState(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, bot strategybot.StrategyBot) error {
			started = bot

			return nil
		}).Once()

	_, startError := underTest.strategyBotUseCase.StartStrategyBot(context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, startError)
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

func TestStrategyBotUseCaseKeepsTheSymbolsWhenItCannotTellWhetherOneIsDone(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	underTest.expectTheNamedTradingStrategyIsThisPersons()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(aStoppedBotWatchingBitcoinAndEthereum(""), nil).Maybe()
	*underTest.autoOrderReadFailure = errors.New("the database went away")
	writeDto := aBotWrite()
	writeDto.ID = strategyBotID

	_, updateError := underTest.strategyBotUseCase.UpdateStrategyBot(context.Background(), strategyBotOwnerID, writeDto)

	require.ErrorIs(t, updateError, *underTest.autoOrderReadFailure)
}

func TestStrategyBotUseCaseKeepsTheSymbolsWhenTheBotCannotBeHeld(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	underTest.expectTheNamedTradingStrategyIsThisPersons()
	lockFailure := errors.New("the database went away")
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(aStoppedBotWatchingBitcoinAndEthereum(""), nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(strategybot.StrategyBot{}, lockFailure).Once()
	writeDto := aBotWrite()
	writeDto.ID = strategyBotID

	_, updateError := underTest.strategyBotUseCase.UpdateStrategyBot(context.Background(), strategyBotOwnerID, writeDto)

	require.ErrorIs(t, updateError, lockFailure)
}

func TestStrategyBotUseCaseRefusesAHistoryNarrowedToAnUnreadableSymbol(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()

	_, listError := underTest.strategyBotUseCase.ListRunRecords(
		context.Background(), strategyBotOwnerID, strategyBotID, "BTC\x00USDT")

	require.ErrorIs(t, listError, strategybot.ErrStrategyBotValidation)
}

func TestStrategyBotUseCaseRefusesAContractBotWhenAnyOfItsSymbolsCannotBeTraded(t *testing.T) {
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
			underTest.contractTradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "DOGEUSDT").
				Return(tradingsymbol.ContractTradingSymbol{Symbol: "DOGEUSDT", IsWatched: testCase.dogeWatched}, true, nil)
			underTest.contractMaintenanceMarginTierRepository.EXPECT().FindBySymbol(gomock.Any(), "DOGEUSDT").
				Return(testCase.dogeLadder, nil)
			writeDto := aContractBotWrite()
			writeDto.Symbols = []string{"BTCUSDT", "DOGEUSDT"}
			writeDto.DeclaredLeverage = decimal.NewFromInt(50)

			_, createError := underTest.strategyBotUseCase.CreateStrategyBot(
				context.Background(), strategyBotOwnerID, writeDto)

			require.ErrorIs(t, createError, strategybot.ErrStrategyBotValidation)
			assert.ErrorContains(t, createError, testCase.expectedRefusal)
		})
	}
}

// A start pressed between the first read and the lock is seen under the lock, so symbols never change under a running round.
func TestStrategyBotUseCaseRefusesARewriteOfABotStartedMeanwhile(t *testing.T) {
	underTest := newStrategyBotUseCaseUnderTest(t)
	underTest.expectTheNamedTradingStrategyIsThisPersons()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(aStoppedBotWatchingBitcoinAndEthereum(""), nil).Once()
	underTest.strategyBotRepository.EXPECT().FindOne(mock.Anything, strategyBotID).
		Return(storedBot(strategybot.StrategyBotRunning), nil).Once()
	writeDto := aBotWrite()
	writeDto.ID = strategyBotID

	_, updateError := underTest.strategyBotUseCase.UpdateStrategyBot(context.Background(), strategyBotOwnerID, writeDto)

	require.ErrorIs(t, updateError, strategybot.ErrStrategyBotRunning)
}

func TestHaltForRefusedMessageLeavesTheBotRunningForAReasonThatHaltsNothing(t *testing.T) {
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
				RunAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
					return work(executionContext)
				}).Once()
			strategyBotRepository := strategybot.NewMockStrategyBotRepository(t)
			strategyBotRepository.EXPECT().FindOneLocked(mock.Anything, uint(3)).
				Return(strategybot.StrategyBot{ID: 3, RunState: string(strategybot.StrategyBotRunning)}, nil).Once()
			// No UpdateRunState expectation: a bot that was not halted is not written.
			strategyBotAccessUseCase := strategybot.NewStrategyBotAccessUseCase(strategyBotRepository, transactionRepository)

			haltError := strategyBotAccessUseCase.HaltForRefusedMessage(
				context.Background(), 3, testCase.refusal, time.Date(2026, 10, 2, 8, 0, 0, 0, time.UTC))

			assert.ErrorIs(t, haltError, strategybot.ErrStrategyBotHaltReasonUnknown)
		})
	}
}
