package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/position"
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

type strategyBotApplicationUnderTest struct {
	strategyBotApplication         *application.StrategyBotApplication
	strategyBotRepository          *mocks.MockIStrategyBotRepository
	strategyBotRunRecordRepository *mocks.MockIStrategyBotRunRecordRepository
	messageDeliveryProxy           *telegramdelivery.MockMessageDeliveryProxy
	// announcements are the texts of what the bot queued to say about itself.
	announcements *[]string
	// queuedAnnouncements are those messages exactly as queued.
	queuedAnnouncements         *[]pendingmessage.PendingMessage
	enqueueFailure              *error
	tradingStrategyRepository   *tradingstrategy.MockTradingStrategyRepository
	telegramDeliveryRepository  *telegramdelivery.MockTelegramDeliveryRepository
	binanceTradingKeyRepository *binancetradingkey.MockBinanceTradingKeyRepository
	clockProxy                  *mocks.MockIClockProxy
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

// newStrategyBotApplicationUnderTest wires real domain services, mocking only storage, the seal, the carrier and the clock.
func newStrategyBotApplicationUnderTest(t *testing.T) strategyBotApplicationUnderTest {
	controller := gomock.NewController(t)

	strategyBotRepository := mocks.NewMockIStrategyBotRepository(controller)
	// 歷史寫入與這些測試無關，一律放行。
	strategyBotRunRecordRepository := mocks.NewMockIStrategyBotRunRecordRepository(controller)
	strategyBotRunRecordRepository.EXPECT().Append(gomock.Any(), gomock.Any()).Return(1, nil).AnyTimes()
	tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(controller)
	telegramDeliveryRepository := telegramdelivery.NewMockTelegramDeliveryRepository(controller)
	binanceTradingKeyRepository := binancetradingkey.NewMockBinanceTradingKeyRepository(controller)
	clockProxy := mocks.NewMockIClockProxy(controller)

	clockProxy.EXPECT().Now().Return(time.Date(2026, 9, 16, 13, 0, 0, 0, time.UTC)).AnyTimes()

	// 啟動與停止會寫一則待送通知；寄送是郵差的事，這裡一則都不該直接送出。
	secretSealProxy := binancetradingkey.NewMockSecretSealProxy(controller)
	secretSealProxy.EXPECT().Unseal(gomock.Any()).Return("the-token", nil).AnyTimes()
	announcements := &[]string{}
	queuedAnnouncements := &[]pendingmessage.PendingMessage{}
	enqueueFailure := error(nil)
	pendingMessageRepository := pendingmessage.NewMockPendingMessageRepository(controller)
	pendingMessageRepository.EXPECT().Enqueue(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, pendingMessage pendingmessage.PendingMessage) error {
			if enqueueFailure != nil {
				return enqueueFailure
			}
			*announcements = append(*announcements, pendingMessage.Text)
			*queuedAnnouncements = append(*queuedAnnouncements, pendingMessage)

			return nil
		}).AnyTimes()
	messageDeliveryProxy := telegramdelivery.NewMockMessageDeliveryProxy(controller)

	contractTradingSymbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(controller)
	contractMaintenanceMarginTierRepository := contractmarketdata.NewMockContractMaintenanceMarginTierRepository(controller)
	contractFundingRateSettlementRepository := contractmarketdata.NewMockContractFundingRateSettlementRepository(controller)
	// The rounds' auto orders, read back beside the history; none unless a test stores some.
	storedAutoOrders := []autoorder.ContractAutoOrder{}
	autoOrderReadFailure := error(nil)
	contractAutoOrderRepository := autoorder.NewMockContractAutoOrderRepository(controller)
	contractAutoOrderRepository.EXPECT().FindByBotRunNumbers(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(context.Context, uint, []int) ([]autoorder.ContractAutoOrder, error) {
			return storedAutoOrders, autoOrderReadFailure
		}).AnyTimes()

	outstandingEntry := false
	contractAutoOrderRepository.EXPECT().ExistsOutstandingEntry(gomock.Any(), gomock.Any()).
		DoAndReturn(func(context.Context, uint) (bool, error) { return outstandingEntry, autoOrderReadFailure }).AnyTimes()

	unsettledAutoOrderSymbols := map[string]bool{}
	contractAutoOrderRepository.EXPECT().ExistsUnsettled(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ uint, symbol string) (bool, error) {
			return unsettledAutoOrderSymbols[symbol], autoOrderReadFailure
		}).AnyTimes()

	// A rewrite is one transaction; the mock runs it inline, so the real rollback is a storage test.
	transactionRepository := mocks.NewMockITransactionRepository(controller)
	transactionRepository.EXPECT().Atomically(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
			return work(executionContext)
		}).AnyTimes()
	// The locked read answers whatever the plain read is set up to answer in each test.
	strategyBotRepository.EXPECT().FindOneLocked(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, id uint) (entities.StrategyBot, error) {
			return strategyBotRepository.FindOne(executionContext, id)
		}).AnyTimes()

	telegramDeliveryService := telegramdelivery.NewTelegramDeliveryService(
		telegramDeliveryRepository, secretSealProxy, messageDeliveryProxy)

	return strategyBotApplicationUnderTest{
		strategyBotApplication: application.NewStrategyBotApplication(
			service.NewStrategyBotService(
				strategyBotRepository, strategyBotRunRecordRepository,
				contractTradingSymbolRepository, contractMaintenanceMarginTierRepository,
				contractFundingRateSettlementRepository, nil, contractAutoOrderRepository, transactionRepository, clockProxy),
			tradingstrategy.NewTradingStrategyService(tradingStrategyRepository),
			telegramDeliveryService,
			binancetradingkey.NewBinanceTradingKeyService(
				binanceTradingKeyRepository, secretSealProxy,
				binancetradingkey.NewMockTradingKeyVerificationProxy(controller)),
			pendingmessage.NewPendingMessageService(
				pendingMessageRepository, nil, nil, telegramDeliveryService, clockProxy.Now,
				"replica-under-test", 2*time.Minute, 8),
		),
		strategyBotRepository:          strategyBotRepository,
		strategyBotRunRecordRepository: strategyBotRunRecordRepository,
		messageDeliveryProxy:           messageDeliveryProxy,
		announcements:                  announcements,
		queuedAnnouncements:            queuedAnnouncements,
		enqueueFailure:                 &enqueueFailure,
		tradingStrategyRepository:      tradingStrategyRepository,
		telegramDeliveryRepository:     telegramDeliveryRepository,
		binanceTradingKeyRepository:    binanceTradingKeyRepository,
		clockProxy:                     clockProxy,

		contractTradingSymbolRepository:         contractTradingSymbolRepository,
		contractMaintenanceMarginTierRepository: contractMaintenanceMarginTierRepository,
		storedAutoOrders:                        &storedAutoOrders,
		autoOrderReadFailure:                    &autoOrderReadFailure,
		outstandingEntry:                        &outstandingEntry,
		unsettledAutoOrderSymbols:               unsettledAutoOrderSymbols,
	}
}

func (underTest strategyBotApplicationUnderTest) expectTheNamedTradingStrategyIsThisPersons() {
	underTest.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), botsTradingStrategyID).
		Return(tradingstrategy.TradingStrategy{
			ID: botsTradingStrategyID, OwnerID: strategyBotOwnerID, Name: "黃金交叉",
		}, nil)
}

func (underTest strategyBotApplicationUnderTest) announced() []string {
	return *underTest.announcements
}

func aBotWrite() dto.StrategyBotWriteDto {
	return dto.StrategyBotWriteDto{
		Name:                   "早盤突破",
		Symbols:                []string{"BTCUSDT"},
		TradingStrategyID:      botsTradingStrategyID,
		TriggerIntervalMinutes: 5,
	}
}

func storedBot(runState vo.StrategyBotRunStateVo) entities.StrategyBot {
	return entities.StrategyBot{
		ID: strategyBotID, OwnerID: strategyBotOwnerID, Name: "早盤突破", WatchedSymbols: []entities.StrategyBotWatchedSymbol{{Symbol: "BTCUSDT"}},
		TradingStrategyID:      botsTradingStrategyID,
		TradingStrategy:        tradingstrategy.TradingStrategy{ID: botsTradingStrategyID, Name: "黃金交叉"},
		TriggerIntervalMinutes: 5,
		RunState:               string(runState),
	}
}

func TestStrategyBotApplicationCreateChecksTheNamedTradingStrategyIsThisPersons(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)

	underTest.expectTheNamedTradingStrategyIsThisPersons()
	underTest.strategyBotRepository.EXPECT().
		Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, bot entities.StrategyBot) (entities.StrategyBot, error) {
			// The owner comes from the signed-in caller, never the body.
			assert.Equal(t, strategyBotOwnerID, bot.OwnerID)
			assert.Equal(t, string(vo.StrategyBotStopped), bot.RunState)
			assert.Equal(t, botsTradingStrategyID, bot.TradingStrategyID)

			return storedBot(vo.StrategyBotStopped), nil
		})

	botDto, createError := underTest.strategyBotApplication.CreateStrategyBot(
		context.Background(), strategyBotOwnerID, aBotWrite())

	require.NoError(t, createError)
	assert.Equal(t, strategyBotID, botDto.ID)
	assert.Equal(t, string(vo.StrategyBotStopped), botDto.RunState)
}

func TestStrategyBotApplicationCreateRefusesATradingStrategyThisPersonCannotSee(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)

	underTest.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), botsTradingStrategyID).
		Return(tradingstrategy.TradingStrategy{
			ID: botsTradingStrategyID, OwnerID: strategyBotStrangerID, Name: "別人的",
		}, nil)

	_, createError := underTest.strategyBotApplication.CreateStrategyBot(
		context.Background(), strategyBotOwnerID, aBotWrite())

	// Same error as a missing one, so the field cannot probe for other people's strategies.
	require.ErrorIs(t, createError, tradingstrategy.ErrTradingStrategyNotFound)
}

func TestStrategyBotApplicationReadsAndListsOnlyThisPersonsBots(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(storedBot(vo.StrategyBotStopped), nil).Times(2)

	botDto, getError := underTest.strategyBotApplication.GetStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)
	require.NoError(t, getError)
	assert.Equal(t, "早盤突破", botDto.Name)

	_, strangerError := underTest.strategyBotApplication.GetStrategyBot(
		context.Background(), strategyBotStrangerID, strategyBotID)

	require.ErrorIs(t, strangerError, domains.ErrStrategyBotNotFound)
}

func TestStrategyBotApplicationListHandsBackAnEmptyListRatherThanARefusal(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)

	underTest.strategyBotRepository.EXPECT().
		FindAllByOwner(gomock.Any(), strategyBotOwnerID).
		Return([]entities.StrategyBot{}, nil)

	botDtos, listError := underTest.strategyBotApplication.ListStrategyBots(
		context.Background(), strategyBotOwnerID, "")

	require.NoError(t, listError)
	assert.Empty(t, botDtos)
}

func TestStrategyBotApplicationUpdateRefusesWhileTheBotIsRunning(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)

	underTest.expectTheNamedTradingStrategyIsThisPersons()
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(storedBot(vo.StrategyBotRunning), nil).AnyTimes()

	writeDto := aBotWrite()
	writeDto.ID = strategyBotID

	_, updateError := underTest.strategyBotApplication.UpdateStrategyBot(
		context.Background(), strategyBotOwnerID, writeDto)

	// A round in flight could not say which version it used, so a running bot must be stopped first.
	require.ErrorIs(t, updateError, domains.ErrStrategyBotRunning)
}

func TestStrategyBotApplicationDeleteDoesNotAskForAStopFirst(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(storedBot(vo.StrategyBotRunning), nil)
	underTest.strategyBotRepository.EXPECT().Delete(gomock.Any(), strategyBotID).Return(nil)

	assert.NoError(t, underTest.strategyBotApplication.DeleteStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID))
}

func TestStrategyBotApplicationDeleteKeepsABotWhoseEntryOrderStillRests(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)
	*underTest.outstandingEntry = true
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(storedBot(vo.StrategyBotRunning), nil)
	// No Delete expectation: deleting fails the test.

	deleteError := underTest.strategyBotApplication.DeleteStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.ErrorIs(t, deleteError, domains.ErrStrategyBotAutoOrderEntryOutstanding)
	assert.Contains(t, deleteError.Error(), "這台機器人還有一張進場單掛在幣安上，請先關掉自動下單，等它撤單後再刪除")
}

func TestStrategyBotApplicationDeleteReportsEntryOrdersThatCannotBeRead(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)
	*underTest.autoOrderReadFailure = errors.New("the database went away")
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(storedBot(vo.StrategyBotStopped), nil)

	deleteError := underTest.strategyBotApplication.DeleteStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.Error(t, deleteError)
	assert.NotErrorIs(t, deleteError, domains.ErrStrategyBotAutoOrderEntryOutstanding)
}

func TestStrategyBotApplicationStartRefusesWithNowhereToBeSpokenTo(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)

	underTest.telegramDeliveryRepository.EXPECT().
		FindOneByUser(gomock.Any(), strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{}, telegramdelivery.ErrTelegramDeliveryNotConfigured)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(storedBot(vo.StrategyBotStopped), nil)
	underTest.strategyBotRepository.EXPECT().
		CountRunningByOwner(gomock.Any(), strategyBotOwnerID).Return(0, nil)

	_, startError := underTest.strategyBotApplication.StartStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.ErrorIs(t, startError, domains.ErrStrategyBotDeliveryNotConfigured)
}

func TestStrategyBotApplicationStartRefusesAtTheRunningLimitWithoutStoppingAnything(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)

	underTest.telegramDeliveryRepository.EXPECT().
		FindOneByUser(gomock.Any(), strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).AnyTimes()
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(storedBot(vo.StrategyBotStopped), nil)
	underTest.strategyBotRepository.EXPECT().
		CountRunningByOwner(gomock.Any(), strategyBotOwnerID).Return(10, nil)

	_, startError := underTest.strategyBotApplication.StartStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.ErrorIs(t, startError, domains.ErrStrategyBotRunningLimitReached)
}

func TestStrategyBotApplicationStartPutsTheBotToWorkDueImmediately(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)

	stopped := storedBot(vo.StrategyBotStopped)
	stopped.WatchedSymbols[0].LastSentSignal = string(position.SignalBuy)
	stopped.HaltReason = string(vo.StrategyBotHaltScriptFailed)

	underTest.telegramDeliveryRepository.EXPECT().
		FindOneByUser(gomock.Any(), strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).AnyTimes()
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).Return(stopped, nil).AnyTimes()
	underTest.strategyBotRepository.EXPECT().
		CountRunningByOwner(gomock.Any(), strategyBotOwnerID).Return(0, nil)
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, bot entities.StrategyBot) error {
			assert.Equal(t, string(vo.StrategyBotRunning), bot.RunState)
			assert.Equal(t, time.Date(2026, 9, 16, 13, 0, 0, 0, time.UTC), bot.NextRunAt)
			assert.Empty(t, bot.WatchedSymbols[0].LastSentSignal)
			assert.Empty(t, bot.HaltReason)

			return nil
		})

	botDto, startError := underTest.strategyBotApplication.StartStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, startError)
	assert.Equal(t, string(vo.StrategyBotRunning), botDto.RunState)
}

func TestStrategyBotApplicationStartingAlreadyRunningChangesNothing(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)

	running := storedBot(vo.StrategyBotRunning)
	running.WatchedSymbols[0].LastSentSignal = string(position.SignalBuy)

	underTest.telegramDeliveryRepository.EXPECT().
		FindOneByUser(gomock.Any(), strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).Return(running, nil).AnyTimes()

	botDto, startError := underTest.strategyBotApplication.StartStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, startError)
	assert.Equal(t, string(vo.StrategyBotRunning), botDto.RunState)
	// Starting again must not reset the last sent signal into a repeat message.
	assert.Equal(t, string(position.SignalBuy), botDto.WatchedSymbols[0].LastSentSignal)
}

func TestStrategyBotApplicationStoppingAnAlreadyStoppedBotIsNotAFailure(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(storedBot(vo.StrategyBotStopped), nil)
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(gomock.Any(), gomock.Any()).Return(nil)

	botDto, stopError := underTest.strategyBotApplication.StopStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, stopError)
	assert.Equal(t, string(vo.StrategyBotStopped), botDto.RunState)
}

func TestStrategyBotApplicationStopRefusesToTouchSomebodyElsesBot(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(storedBot(vo.StrategyBotRunning), nil)

	_, stopError := underTest.strategyBotApplication.StopStrategyBot(
		context.Background(), strategyBotStrangerID, strategyBotID)

	require.ErrorIs(t, stopError, domains.ErrStrategyBotNotFound)
}

func TestStrategyBotApplicationReportsStorageThatCouldNotAnswer(t *testing.T) {
	testCases := []struct {
		name    string
		arrange func(underTest strategyBotApplicationUnderTest)
		act     func(underTest strategyBotApplicationUnderTest) error
	}{
		{
			name: "deleting one that cannot be read",
			arrange: func(underTest strategyBotApplicationUnderTest) {
				underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
					Return(entities.StrategyBot{}, errors.New("the database went away"))
			},
			act: func(underTest strategyBotApplicationUnderTest) error {
				return underTest.strategyBotApplication.DeleteStrategyBot(
					context.Background(), strategyBotOwnerID, strategyBotID)
			},
		},
		{
			name: "listing when the read fails",
			arrange: func(underTest strategyBotApplicationUnderTest) {
				underTest.strategyBotRepository.EXPECT().
					FindAllByOwner(gomock.Any(), strategyBotOwnerID).
					Return(nil, errors.New("the database went away"))
			},
			act: func(underTest strategyBotApplicationUnderTest) error {
				_, listError := underTest.strategyBotApplication.ListStrategyBots(
					context.Background(), strategyBotOwnerID, "")

				return listError
			},
		},
		{
			name: "starting when the delivery setting cannot be read",
			arrange: func(underTest strategyBotApplicationUnderTest) {
				underTest.telegramDeliveryRepository.EXPECT().
					FindOneByUser(gomock.Any(), strategyBotOwnerID).
					Return(telegramdelivery.TelegramDelivery{}, errors.New("the database went away"))
			},
			act: func(underTest strategyBotApplicationUnderTest) error {
				_, startError := underTest.strategyBotApplication.StartStrategyBot(
					context.Background(), strategyBotOwnerID, strategyBotID)

				return startError
			},
		},
		{
			name: "starting when the running bots cannot be counted",
			arrange: func(underTest strategyBotApplicationUnderTest) {
				underTest.telegramDeliveryRepository.EXPECT().
					FindOneByUser(gomock.Any(), strategyBotOwnerID).
					Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil)
				underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
					Return(storedBot(vo.StrategyBotStopped), nil).AnyTimes()
				underTest.strategyBotRepository.EXPECT().
					CountRunningByOwner(gomock.Any(), strategyBotOwnerID).
					Return(0, errors.New("the database went away"))
			},
			act: func(underTest strategyBotApplicationUnderTest) error {
				_, startError := underTest.strategyBotApplication.StartStrategyBot(
					context.Background(), strategyBotOwnerID, strategyBotID)

				return startError
			},
		},
		{
			name: "starting when the new state cannot be written",
			arrange: func(underTest strategyBotApplicationUnderTest) {
				underTest.telegramDeliveryRepository.EXPECT().
					FindOneByUser(gomock.Any(), strategyBotOwnerID).
					Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil)
				underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
					Return(storedBot(vo.StrategyBotStopped), nil).AnyTimes()
				underTest.strategyBotRepository.EXPECT().
					CountRunningByOwner(gomock.Any(), strategyBotOwnerID).Return(0, nil)
				underTest.strategyBotRepository.EXPECT().
					UpdateRunState(gomock.Any(), gomock.Any()).
					Return(errors.New("the database went away"))
			},
			act: func(underTest strategyBotApplicationUnderTest) error {
				_, startError := underTest.strategyBotApplication.StartStrategyBot(
					context.Background(), strategyBotOwnerID, strategyBotID)

				return startError
			},
		},
		{
			name: "stopping when the new state cannot be written",
			arrange: func(underTest strategyBotApplicationUnderTest) {
				underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
					Return(storedBot(vo.StrategyBotRunning), nil).AnyTimes()
				underTest.strategyBotRepository.EXPECT().
					UpdateRunState(gomock.Any(), gomock.Any()).
					Return(errors.New("the database went away"))
			},
			act: func(underTest strategyBotApplicationUnderTest) error {
				_, stopError := underTest.strategyBotApplication.StopStrategyBot(
					context.Background(), strategyBotOwnerID, strategyBotID)

				return stopError
			},
		},
		{
			name: "creating when the write fails",
			arrange: func(underTest strategyBotApplicationUnderTest) {
				underTest.expectTheNamedTradingStrategyIsThisPersons()
				underTest.strategyBotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
					Return(entities.StrategyBot{}, errors.New("the database went away"))
			},
			act: func(underTest strategyBotApplicationUnderTest) error {
				_, createError := underTest.strategyBotApplication.CreateStrategyBot(
					context.Background(), strategyBotOwnerID, aBotWrite())

				return createError
			},
		},
		{
			name: "rewriting when the bot cannot be read",
			arrange: func(underTest strategyBotApplicationUnderTest) {
				underTest.expectTheNamedTradingStrategyIsThisPersons()
				underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
					Return(entities.StrategyBot{}, errors.New("the database went away"))
			},
			act: func(underTest strategyBotApplicationUnderTest) error {
				writeDto := aBotWrite()
				writeDto.ID = strategyBotID
				_, updateError := underTest.strategyBotApplication.UpdateStrategyBot(
					context.Background(), strategyBotOwnerID, writeDto)

				return updateError
			},
		},
		{
			name: "rewriting when the write fails",
			arrange: func(underTest strategyBotApplicationUnderTest) {
				underTest.expectTheNamedTradingStrategyIsThisPersons()
				underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
					Return(storedBot(vo.StrategyBotStopped), nil).AnyTimes()
				underTest.strategyBotRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
					Return(entities.StrategyBot{}, errors.New("the database went away"))
			},
			act: func(underTest strategyBotApplicationUnderTest) error {
				writeDto := aBotWrite()
				writeDto.ID = strategyBotID
				_, updateError := underTest.strategyBotApplication.UpdateStrategyBot(
					context.Background(), strategyBotOwnerID, writeDto)

				return updateError
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newStrategyBotApplicationUnderTest(t)
			testCase.arrange(underTest)

			assert.Error(t, testCase.act(underTest))
		})
	}
}

func TestStrategyBotApplicationRewriteRefusesATradingStrategyThisPersonCannotSee(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)

	underTest.tradingStrategyRepository.EXPECT().
		FindOne(gomock.Any(), botsTradingStrategyID).
		Return(tradingstrategy.TradingStrategy{
			ID: botsTradingStrategyID, OwnerID: strategyBotStrangerID, Name: "別人的",
		}, nil)

	writeDto := aBotWrite()
	writeDto.ID = strategyBotID

	_, updateError := underTest.strategyBotApplication.UpdateStrategyBot(
		context.Background(), strategyBotOwnerID, writeDto)

	require.ErrorIs(t, updateError, tradingstrategy.ErrTradingStrategyNotFound)
}

func TestStrategyBotApplicationTellsItsOwnerWhenABotStartsAndStops(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)

	underTest.telegramDeliveryRepository.EXPECT().
		FindOneByUser(gomock.Any(), strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).AnyTimes()
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(storedBot(vo.StrategyBotStopped), nil)
	underTest.strategyBotRepository.EXPECT().
		CountRunningByOwner(gomock.Any(), strategyBotOwnerID).Return(0, nil)
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(gomock.Any(), gomock.Any()).Return(nil)

	_, startError := underTest.strategyBotApplication.StartStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, startError)
	require.Len(t, underTest.announced(), 1)
	assert.Contains(t, underTest.announced()[0], "【已啟動】早盤突破")
}

func TestStrategyBotApplicationSaysNothingWhenTheButtonChangedNothing(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)

	underTest.telegramDeliveryRepository.EXPECT().
		FindOneByUser(gomock.Any(), strategyBotOwnerID).
		Return(telegramdelivery.TelegramDelivery{UserID: strategyBotOwnerID}, nil).AnyTimes()
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(storedBot(vo.StrategyBotRunning), nil)
	_, startError := underTest.strategyBotApplication.StartStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, startError)
	assert.Empty(t, underTest.announced())
}

func TestStrategyBotApplicationStopsEvenWhenItCannotSaySo(t *testing.T) {
	// 通知寫不進待送訊息不代表停止失敗：機器人已經停了，回報失敗只會讓人再按一次。
	underTest := newStrategyBotApplicationUnderTest(t)
	*underTest.enqueueFailure = errors.New("the database went away")

	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(storedBot(vo.StrategyBotRunning), nil)
	underTest.strategyBotRepository.EXPECT().
		UpdateRunState(gomock.Any(), gomock.Any()).Return(nil)

	stoppedBot, stopError := underTest.strategyBotApplication.StopStrategyBot(
		context.Background(), strategyBotOwnerID, strategyBotID)

	require.NoError(t, stopError)
	assert.Equal(t, string(vo.StrategyBotStopped), stoppedBot.RunState)
}

func TestStrategyBotApplicationQueuesWhatABotSaysAboutItselfForAnHour(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)
	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(storedBot(vo.StrategyBotRunning), nil)
	underTest.strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).Return(nil)

	_, stopError := underTest.strategyBotApplication.StopStrategyBot(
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

func TestStrategyBotApplicationListsWhatABotHasBeenDoing(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(storedBot(vo.StrategyBotRunning), nil)
	underTest.strategyBotRunRecordRepository.EXPECT().
		FindLatestByBot(gomock.Any(), strategyBotID, "").
		Return([]entities.StrategyBotRunRecord{
			{RunNumber: 2, RanAt: time.Date(2026, 9, 16, 13, 5, 0, 0, time.UTC), Result: "buy"},
			{RunNumber: 1, RanAt: time.Date(2026, 9, 16, 13, 0, 0, 0, time.UTC), Result: "hold"},
		}, nil)

	runRecords, listError := underTest.strategyBotApplication.ListRunRecords(
		context.Background(), strategyBotOwnerID, strategyBotID, "")

	require.NoError(t, listError)
	require.Len(t, runRecords, 2)
	assert.Equal(t, 2, runRecords[0].RunNumber)
	assert.Equal(t, "buy", runRecords[0].Result)
	assert.Equal(t, time.Date(2026, 9, 16, 13, 5, 0, 0, time.UTC), runRecords[0].RanAt)
}

func TestStrategyBotApplicationRefusesSomebodyElsesHistory(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)

	underTest.strategyBotRepository.EXPECT().FindOne(gomock.Any(), strategyBotID).
		Return(storedBot(vo.StrategyBotRunning), nil)

	_, listError := underTest.strategyBotApplication.ListRunRecords(
		context.Background(), strategyBotStrangerID, strategyBotID, "")

	require.ErrorIs(t, listError, domains.ErrStrategyBotNotFound)
}

// The system does not lend, so a bot may not suggest borrowing; the refusal reuses the replay's error.
func TestStrategyBotApplicationCreateRefusesBorrowing(t *testing.T) {
	underTest := newStrategyBotApplicationUnderTest(t)

	underTest.expectTheNamedTradingStrategyIsThisPersons()

	writeDto := aBotWrite()
	writeDto.PositionPlan = dto.PositionPlanSettingsDto{Capital: decimal.NewFromInt(150)}
	writeDto.DeclaredLeverage = decimal.RequireFromString("1.8")

	_, createError := underTest.strategyBotApplication.CreateStrategyBot(
		context.Background(), strategyBotOwnerID, writeDto)

	require.Error(t, createError)
	require.ErrorIs(t, createError, domains.ErrStrategyBotValidation)
	assert.Contains(t, createError.Error(),
		"這個系統只重演現貨，開不了槓桿——現貨是拿現金換東西，沒有人借錢給你")
}
