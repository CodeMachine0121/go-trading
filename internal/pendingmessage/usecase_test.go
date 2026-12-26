package pendingmessage_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
)

var (
	dispatchNow          = time.Date(2026, 10, 2, 8, 0, 0, 0, time.UTC)
	dispatchClaimedUntil = time.Date(2026, 10, 2, 8, 2, 0, 0, time.UTC)
	sevenDaysBefore      = time.Date(2026, 9, 25, 8, 0, 0, 0, time.UTC)
)

const (
	queuedMessageID  = uint(41)
	queuedBotID      = uint(3)
	queuedRecipient  = uint(7)
	queuedRoundText  = "🟢【買入】早盤突破 · BTCUSDT\n\n🔖 Run 52"
	dispatchReplica  = "replica-a"
	dispatchStopText = "⏹️【已停止】早盤突破 · BTCUSDT"
)

type pendingMessageDispatchUnderTest struct {
	dispatchApplication        *pendingmessage.PendingMessageDispatchApplication
	pendingMessageRepository   *pendingmessage.MockPendingMessageRepository
	strategyBotRepository      *mocks.MockIStrategyBotRepository
	telegramDeliveryRepository *telegramdelivery.MockTelegramDeliveryRepository
	messageDeliveryProxy       *telegramdelivery.MockMessageDeliveryProxy
	// trimmedBefore lists the cutoff of every trim of settled messages.
	trimmedBefore *[]time.Time
}

func newPendingMessageDispatchUnderTest(t *testing.T) pendingMessageDispatchUnderTest {
	controller := gomock.NewController(t)
	pendingMessageRepository := pendingmessage.NewMockPendingMessageRepository(controller)
	strategyBotRepository := mocks.NewMockIStrategyBotRepository(controller)
	transactionRepository := mocks.NewMockITransactionRepository(controller)
	transactionRepository.EXPECT().Atomically(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
			return work(context.WithValue(executionContext, insideTransaction{}, true))
		}).AnyTimes()
	telegramDeliveryRepository := telegramdelivery.NewMockTelegramDeliveryRepository(controller)
	secretSealProxy := telegramdelivery.NewMockSecretSealProxy(controller)
	secretSealProxy.EXPECT().Unseal("sealed").Return("the-token", nil).AnyTimes()
	messageDeliveryProxy := telegramdelivery.NewMockMessageDeliveryProxy(controller)
	clockProxy := mocks.NewMockIClockProxy(controller)
	clockProxy.EXPECT().Now().Return(dispatchNow).AnyTimes()
	trimmedBefore := []time.Time{}
	pendingMessageRepository.EXPECT().DeleteSettledBefore(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, cutoff time.Time) error {
			trimmedBefore = append(trimmedBefore, cutoff)

			return nil
		}).AnyTimes()

	strategyBotService := service.NewStrategyBotService(strategyBotRepository, nil, nil, nil, nil, nil, nil, transactionRepository, clockProxy)

	return pendingMessageDispatchUnderTest{
		dispatchApplication: pendingmessage.NewPendingMessageDispatchApplication(pendingmessage.NewPendingMessageService(
			pendingMessageRepository, strategyBotService, strategyBotService,
			telegramdelivery.NewTelegramDeliveryService(telegramDeliveryRepository, secretSealProxy, messageDeliveryProxy),
			clockProxy.Now, dispatchReplica, 2*time.Minute, 8)),
		pendingMessageRepository:   pendingMessageRepository,
		strategyBotRepository:      strategyBotRepository,
		telegramDeliveryRepository: telegramDeliveryRepository,
		messageDeliveryProxy:       messageDeliveryProxy,
		trimmedBefore:              &trimmedBefore,
	}
}

// queuedRoundDueAt is the round the queued message speaks for.
var queuedRoundDueAt = time.Date(2026, 10, 2, 7, 55, 0, 0, time.UTC)

// queuedRoundSymbol is the watched symbol the queued round message speaks for.
const queuedRoundSymbol = "BTCUSDT"

func aDueRoundMessage() pendingmessage.PendingMessage {
	roundDueAt := queuedRoundDueAt

	return pendingmessage.PendingMessage{
		RoundDueAt: &roundDueAt,
		ID:         queuedMessageID, StrategyBotID: queuedBotID, Symbol: queuedRoundSymbol, RecipientUserID: queuedRecipient,
		Kind: string(pendingmessage.PendingMessageRound), Signal: string(position.SignalBuy), Text: queuedRoundText,
		Status: string(pendingmessage.PendingMessageReady), NextAttemptAt: dispatchNow,
		ExpiresAt: dispatchNow.Add(5 * time.Minute),
	}
}

func (underTest pendingMessageDispatchUnderTest) queueHolds(messages ...pendingmessage.PendingMessage) {
	underTest.pendingMessageRepository.EXPECT().FindDispatchCandidates(gomock.Any(), gomock.Any(), gomock.Any()).Return(messages, nil)
}

func (underTest pendingMessageDispatchUnderTest) claimSucceeds() {
	underTest.pendingMessageRepository.EXPECT().
		Claim(gomock.Any(), queuedMessageID, dispatchReplica, dispatchNow, dispatchClaimedUntil).Return(true, nil)
}

func (underTest pendingMessageDispatchUnderTest) recipientHasADeliverySetting() {
	underTest.telegramDeliveryRepository.EXPECT().FindOneByUser(gomock.Any(), queuedRecipient).
		Return(telegramdelivery.TelegramDelivery{UserID: queuedRecipient, SealedBotToken: "sealed", ChatID: "987654"}, nil).
		AnyTimes()
}

func (underTest pendingMessageDispatchUnderTest) telegramAnswers(deliveryResult telegramdelivery.DeliveryResultVo) {
	underTest.messageDeliveryProxy.EXPECT().Deliver(gomock.Any(), gomock.Any(), queuedRoundText).
		Return(deliveryResult, nil)
}

func aBotThatIs(runState vo.StrategyBotRunStateVo) entities.StrategyBot {
	return entities.StrategyBot{ID: queuedBotID, OwnerID: queuedRecipient, RunState: string(runState),
		TriggerIntervalMinutes: 5,
		WatchedSymbols: []entities.StrategyBotWatchedSymbol{
			{StrategyBotID: queuedBotID, Symbol: queuedRoundSymbol, LastSentSignal: string(position.SignalBuy)},
		}}
}

func TestPendingMessageDispatchSendsAQueuedMessageAndMarksItSent(t *testing.T) {
	underTest := newPendingMessageDispatchUnderTest(t)
	underTest.queueHolds(aDueRoundMessage())
	underTest.claimSucceeds()
	underTest.recipientHasADeliverySetting()
	underTest.messageDeliveryProxy.EXPECT().
		Deliver(gomock.Any(), telegramdelivery.MessageDeliveryCredentialVo{BotToken: "the-token", ChatID: "987654"}, queuedRoundText).
		Return(telegramdelivery.DeliveryResultVo{}, nil)
	underTest.pendingMessageRepository.EXPECT().MarkSent(gomock.Any(), queuedMessageID, dispatchReplica, dispatchNow).
		Return(nil)

	deliveredCount, dispatchError := underTest.dispatchApplication.DispatchPendingMessages(t.Context())

	require.NoError(t, dispatchError)
	assert.Equal(t, 1, deliveredCount)
}

func TestPendingMessageDispatchLeavesAMessageAnotherReplicaTook(t *testing.T) {
	underTest := newPendingMessageDispatchUnderTest(t)
	underTest.queueHolds(aDueRoundMessage())
	underTest.pendingMessageRepository.EXPECT().Claim(gomock.Any(), queuedMessageID, gomock.Any(), gomock.Any(), gomock.Any()).
		Return(false, nil)
	// No Deliver expectation: the mock fails the test if Telegram is asked.

	deliveredCount, dispatchError := underTest.dispatchApplication.DispatchPendingMessages(t.Context())

	require.NoError(t, dispatchError)
	assert.Equal(t, 0, deliveredCount)
}

func TestPendingMessageDispatchPutsATemporaryFailureBackToWait(t *testing.T) {
	testCases := []struct {
		name                  string
		deliveryResult        telegramdelivery.DeliveryResultVo
		expectedNextAttemptAt time.Time
	}{
		{name: "Telegram could not be reached", deliveryResult: telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureUnreachable},
			expectedNextAttemptAt: time.Date(2026, 10, 2, 8, 0, 2, 0, time.UTC)},
		{name: "Telegram asked to wait seven seconds",
			deliveryResult:        telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureUnreachable, RetryAfter: 7 * time.Second},
			expectedNextAttemptAt: time.Date(2026, 10, 2, 8, 0, 7, 0, time.UTC)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newPendingMessageDispatchUnderTest(t)
			underTest.queueHolds(aDueRoundMessage())
			underTest.claimSucceeds()
			underTest.recipientHasADeliverySetting()
			underTest.telegramAnswers(testCase.deliveryResult)
			underTest.pendingMessageRepository.EXPECT().
				Reschedule(gomock.Any(), queuedMessageID, dispatchReplica, 1, testCase.expectedNextAttemptAt).Return(nil)

			_, dispatchError := underTest.dispatchApplication.DispatchPendingMessages(t.Context())

			require.NoError(t, dispatchError)
		})
	}
}

func TestPendingMessageDispatchRetriesWhenThisSideFails(t *testing.T) {
	underTest := newPendingMessageDispatchUnderTest(t)
	underTest.queueHolds(aDueRoundMessage())
	underTest.claimSucceeds()
	underTest.recipientHasADeliverySetting()
	underTest.messageDeliveryProxy.EXPECT().Deliver(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(telegramdelivery.DeliveryResultVo{}, errors.New("the request could not be built"))
	underTest.pendingMessageRepository.EXPECT().
		Reschedule(gomock.Any(), queuedMessageID, dispatchReplica, 1, time.Date(2026, 10, 2, 8, 0, 2, 0, time.UTC)).
		Return(nil)

	_, dispatchError := underTest.dispatchApplication.DispatchPendingMessages(t.Context())

	require.NoError(t, dispatchError)
}

func TestPendingMessageDispatchHaltsTheBotOnARefusalThatWillNotFixItself(t *testing.T) {
	testCases := []struct {
		name               string
		deliveryResult     telegramdelivery.DeliveryResultVo
		deliverySetting    bool
		expectedHaltReason vo.StrategyBotHaltReasonVo
	}{
		{name: "the token is rejected", deliverySetting: true,
			deliveryResult:     telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureCredentialRejected},
			expectedHaltReason: vo.StrategyBotHaltCredentialRejected},
		{name: "the chat is unknown", deliverySetting: true,
			deliveryResult:     telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureDestinationNotFound},
			expectedHaltReason: vo.StrategyBotHaltDestinationNotFound},
		{name: "the owner removed the delivery setting", deliverySetting: false,
			expectedHaltReason: vo.StrategyBotHaltDeliveryNotConfigured},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newPendingMessageDispatchUnderTest(t)
			underTest.queueHolds(aDueRoundMessage())
			underTest.claimSucceeds()
			if testCase.deliverySetting {
				underTest.recipientHasADeliverySetting()
				underTest.telegramAnswers(testCase.deliveryResult)
			} else {
				underTest.telegramDeliveryRepository.EXPECT().FindOneByUser(gomock.Any(), queuedRecipient).
					Return(telegramdelivery.TelegramDelivery{}, telegramdelivery.ErrTelegramDeliveryNotConfigured)
			}
			underTest.strategyBotRepository.EXPECT().FindOneLocked(gomock.Any(), queuedBotID).
				DoAndReturn(func(executionContext context.Context, _ uint) (entities.StrategyBot, error) {
					assert.True(t, isInsideTransaction(executionContext), "the bot is locked outside the halt's transaction")

					return aBotThatIs(vo.StrategyBotRunning), nil
				})
			halted := underTest.strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).
				DoAndReturn(func(executionContext context.Context, halted entities.StrategyBot) error {
					assert.True(t, isInsideTransaction(executionContext), "the bot is halted outside its transaction")
					assert.Equal(t, string(vo.StrategyBotStopped), halted.RunState)
					assert.Equal(t, string(testCase.expectedHaltReason), halted.HaltReason)

					return nil
				})
			// Given up only once the bot is halted, so a crash in between sends the refusal again rather than losing the halt.
			underTest.pendingMessageRepository.EXPECT().
				Abandon(gomock.Any(), queuedMessageID, dispatchReplica, pendingmessage.PendingMessageAbandonReasonVo(testCase.expectedHaltReason), dispatchNow).
				Return(nil).After(halted)

			deliveredCount, dispatchError := underTest.dispatchApplication.DispatchPendingMessages(t.Context())

			require.NoError(t, dispatchError)
			assert.Equal(t, 0, deliveredCount)
		})
	}
}

func TestPendingMessageDispatchOnlyAbandonsWhenTheBotIsAlreadyStopped(t *testing.T) {
	underTest := newPendingMessageDispatchUnderTest(t)
	underTest.queueHolds(aDueRoundMessage())
	underTest.claimSucceeds()
	underTest.recipientHasADeliverySetting()
	underTest.telegramAnswers(telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureCredentialRejected})
	underTest.strategyBotRepository.EXPECT().FindOneLocked(gomock.Any(), queuedBotID).
		Return(aBotThatIs(vo.StrategyBotStopped), nil)
	// No UpdateRunState expectation: a stopped bot is left as it is.
	underTest.pendingMessageRepository.EXPECT().
		Abandon(gomock.Any(), queuedMessageID, dispatchReplica, pendingmessage.PendingMessageAbandonedCredentialRejected, dispatchNow).
		Return(nil)

	_, dispatchError := underTest.dispatchApplication.DispatchPendingMessages(t.Context())

	require.NoError(t, dispatchError)
}

func TestPendingMessageDispatchLeavesTheMessageWhenTheBotCannotBeHalted(t *testing.T) {
	underTest := newPendingMessageDispatchUnderTest(t)
	underTest.queueHolds(aDueRoundMessage())
	underTest.claimSucceeds()
	underTest.recipientHasADeliverySetting()
	underTest.telegramAnswers(telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureCredentialRejected})
	underTest.strategyBotRepository.EXPECT().FindOneLocked(gomock.Any(), queuedBotID).
		Return(entities.StrategyBot{}, errors.New("the database went away"))
	// No Abandon expectation: the message stays taken and is tried again once the claim runs out.

	_, dispatchError := underTest.dispatchApplication.DispatchPendingMessages(t.Context())

	require.NoError(t, dispatchError)
}

func TestPendingMessageDispatchGivesUpAMessageThatCameTooLate(t *testing.T) {
	testCases := []struct {
		name          string
		kind          pendingmessage.PendingMessageKindVo
		signal        string
		expectsForget bool
	}{
		{name: "a round's message makes its bot forget the signal", kind: pendingmessage.PendingMessageRound,
			signal: string(position.SignalBuy), expectsForget: true},
		{name: "a bot's message about itself forgets nothing", kind: pendingmessage.PendingMessageLifecycle,
			expectsForget: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newPendingMessageDispatchUnderTest(t)
			expired := aDueRoundMessage()
			expired.Kind = string(testCase.kind)
			expired.Signal = testCase.signal
			expired.ExpiresAt = dispatchNow
			underTest.queueHolds(expired)
			underTest.claimSucceeds()
			forgetCall := (*gomock.Call)(nil)
			if testCase.expectsForget {
				forgetCall = underTest.strategyBotRepository.EXPECT().
					ForgetSentSignal(gomock.Any(), queuedBotID, queuedRoundSymbol, queuedRoundDueAt).Return(nil)
			}
			abandonCall := underTest.pendingMessageRepository.EXPECT().
				Abandon(gomock.Any(), queuedMessageID, dispatchReplica, pendingmessage.PendingMessageAbandonedExpired, dispatchNow).Return(nil)
			if forgetCall != nil {
				abandonCall.After(forgetCall)
			}
			// No Deliver expectation: a message too late is never sent.

			_, dispatchError := underTest.dispatchApplication.DispatchPendingMessages(t.Context())

			require.NoError(t, dispatchError)
		})
	}
}

func TestPendingMessageDispatchSendsEachPersonsMessagesInOrder(t *testing.T) {
	underTest := newPendingMessageDispatchUnderTest(t)
	laterForSamePerson := aDueRoundMessage()
	laterForSamePerson.ID = queuedMessageID + 1
	laterForSamePerson.Kind = string(pendingmessage.PendingMessageLifecycle)
	laterForSamePerson.Text = dispatchStopText
	underTest.queueHolds(aDueRoundMessage(), laterForSamePerson)
	underTest.claimSucceeds()
	underTest.recipientHasADeliverySetting()
	underTest.telegramAnswers(telegramdelivery.DeliveryResultVo{})
	underTest.pendingMessageRepository.EXPECT().MarkSent(gomock.Any(), queuedMessageID, gomock.Any(), gomock.Any()).
		Return(nil)
	// No expectation for the later message: it waits for a later look at the queue.

	deliveredCount, dispatchError := underTest.dispatchApplication.DispatchPendingMessages(t.Context())

	require.NoError(t, dispatchError)
	assert.Equal(t, 1, deliveredCount)
}

func TestPendingMessageDispatchReportsAQueueItCannotRead(t *testing.T) {
	underTest := newPendingMessageDispatchUnderTest(t)
	underTest.pendingMessageRepository.EXPECT().FindDispatchCandidates(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, errors.New("the database went away"))

	_, dispatchError := underTest.dispatchApplication.DispatchPendingMessages(t.Context())

	assert.Error(t, dispatchError)
}

func TestPendingMessageDispatchCountsAMessageItSentButCouldNotMark(t *testing.T) {
	underTest := newPendingMessageDispatchUnderTest(t)
	underTest.queueHolds(aDueRoundMessage())
	underTest.claimSucceeds()
	underTest.recipientHasADeliverySetting()
	underTest.telegramAnswers(telegramdelivery.DeliveryResultVo{})
	underTest.pendingMessageRepository.EXPECT().MarkSent(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(errors.New("the database went away"))

	deliveredCount, dispatchError := underTest.dispatchApplication.DispatchPendingMessages(t.Context())

	require.NoError(t, dispatchError)
	assert.Equal(t, 1, deliveredCount)
}

func TestPendingMessageDispatchDropsWhatSettledAWeekAgoOnEveryLook(t *testing.T) {
	underTest := newPendingMessageDispatchUnderTest(t)
	underTest.queueHolds()

	_, dispatchError := underTest.dispatchApplication.DispatchPendingMessages(t.Context())

	require.NoError(t, dispatchError)
	assert.Equal(t, []time.Time{sevenDaysBefore}, *underTest.trimmedBefore)
}

var errDispatchStorage = errors.New("the database went away")

func TestPendingMessageDispatchReportsATrimItCannotDo(t *testing.T) {
	controller := gomock.NewController(t)
	pendingMessageRepository := pendingmessage.NewMockPendingMessageRepository(controller)
	pendingMessageRepository.EXPECT().DeleteSettledBefore(gomock.Any(), gomock.Any()).Return(errDispatchStorage)
	now := func() time.Time { return dispatchNow }
	dispatchApplication := pendingmessage.NewPendingMessageDispatchApplication(pendingmessage.NewPendingMessageService(
		pendingMessageRepository, pendingmessage.NewMockStrategyBotHalter(controller),
		pendingmessage.NewMockSentSignalForgetter(controller), nil, now, dispatchReplica, 2*time.Minute, 8))

	_, dispatchError := dispatchApplication.DispatchPendingMessages(t.Context())

	assert.ErrorIs(t, dispatchError, errDispatchStorage)
}

func TestPendingMessageDispatchLeavesAMessageItCouldNotTake(t *testing.T) {
	underTest := newPendingMessageDispatchUnderTest(t)
	underTest.queueHolds(aDueRoundMessage())
	underTest.pendingMessageRepository.EXPECT().Claim(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(false, errDispatchStorage)
	// No Deliver expectation: a message not taken is never sent.

	deliveredCount, dispatchError := underTest.dispatchApplication.DispatchPendingMessages(t.Context())

	require.NoError(t, dispatchError)
	assert.Equal(t, 0, deliveredCount)
}

func TestPendingMessageDispatchKeepsAnExpiredMessageWhileItsBotCannotForget(t *testing.T) {
	underTest := newPendingMessageDispatchUnderTest(t)
	expired := aDueRoundMessage()
	expired.ExpiresAt = dispatchNow
	underTest.queueHolds(expired)
	underTest.claimSucceeds()
	underTest.strategyBotRepository.EXPECT().ForgetSentSignal(gomock.Any(), queuedBotID, queuedRoundSymbol, queuedRoundDueAt).
		Return(errDispatchStorage)
	// No Abandon expectation: the message stays taken, so it is given up only once its bot has forgotten.

	_, dispatchError := underTest.dispatchApplication.DispatchPendingMessages(t.Context())

	require.NoError(t, dispatchError)
}

func TestPendingMessageDispatchCarriesOnWhenAWriteAfterSendingFails(t *testing.T) {
	testCases := []struct {
		name    string
		arrange func(underTest pendingMessageDispatchUnderTest)
	}{
		{
			name: "an expired message cannot be marked given up",
			arrange: func(underTest pendingMessageDispatchUnderTest) {
				expired := aDueRoundMessage()
				expired.Kind = string(pendingmessage.PendingMessageLifecycle)
				expired.ExpiresAt = dispatchNow
				underTest.queueHolds(expired)
				underTest.claimSucceeds()
				underTest.pendingMessageRepository.EXPECT().
					Abandon(gomock.Any(), queuedMessageID, dispatchReplica, pendingmessage.PendingMessageAbandonedExpired, dispatchNow).
					Return(errDispatchStorage)
			},
		},
		{
			name: "a refused message cannot be marked given up",
			arrange: func(underTest pendingMessageDispatchUnderTest) {
				underTest.queueHolds(aDueRoundMessage())
				underTest.claimSucceeds()
				underTest.recipientHasADeliverySetting()
				underTest.telegramAnswers(telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureCredentialRejected})
				underTest.strategyBotRepository.EXPECT().FindOneLocked(gomock.Any(), queuedBotID).
					Return(aBotThatIs(vo.StrategyBotStopped), nil)
				underTest.pendingMessageRepository.EXPECT().
					Abandon(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(errDispatchStorage)
			},
		},
		{
			name: "a failed message cannot be put back to wait",
			arrange: func(underTest pendingMessageDispatchUnderTest) {
				underTest.queueHolds(aDueRoundMessage())
				underTest.claimSucceeds()
				underTest.recipientHasADeliverySetting()
				underTest.telegramAnswers(telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureUnreachable})
				underTest.pendingMessageRepository.EXPECT().
					Reschedule(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(errDispatchStorage)
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newPendingMessageDispatchUnderTest(t)
			testCase.arrange(underTest)

			deliveredCount, dispatchError := underTest.dispatchApplication.DispatchPendingMessages(t.Context())

			require.NoError(t, dispatchError)
			assert.Equal(t, 0, deliveredCount)
		})
	}
}

func TestPendingMessageDispatchGivesUpARefusedMessageForABotThatIsGone(t *testing.T) {
	underTest := newPendingMessageDispatchUnderTest(t)
	underTest.queueHolds(aDueRoundMessage())
	underTest.claimSucceeds()
	underTest.recipientHasADeliverySetting()
	underTest.telegramAnswers(telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureDestinationNotFound})
	underTest.strategyBotRepository.EXPECT().FindOneLocked(gomock.Any(), queuedBotID).
		Return(entities.StrategyBot{}, domains.StrategyBotNotFound(queuedBotID))
	underTest.pendingMessageRepository.EXPECT().
		Abandon(gomock.Any(), queuedMessageID, dispatchReplica, pendingmessage.PendingMessageAbandonedDestinationNotFound, dispatchNow).
		Return(nil)

	_, dispatchError := underTest.dispatchApplication.DispatchPendingMessages(t.Context())

	require.NoError(t, dispatchError)
}

// sequencedDispatch is a dispatcher whose clock answers the given moments in turn, then keeps the last.
func sequencedDispatch(
	t *testing.T, moments ...time.Time,
) (*pendingmessage.PendingMessageDispatchApplication, *pendingmessage.MockPendingMessageRepository, *[]time.Time) {
	controller := gomock.NewController(t)
	pendingMessageRepository := pendingmessage.NewMockPendingMessageRepository(controller)
	trimmedBefore := []time.Time{}
	pendingMessageRepository.EXPECT().DeleteSettledBefore(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, cutoff time.Time) error {
			trimmedBefore = append(trimmedBefore, cutoff)

			return nil
		}).AnyTimes()
	readCount := 0
	now := func() time.Time {
		moment := moments[min(readCount, len(moments)-1)]
		readCount++

		return moment
	}

	return pendingmessage.NewPendingMessageDispatchApplication(pendingmessage.NewPendingMessageService(
			pendingMessageRepository, pendingmessage.NewMockStrategyBotHalter(controller),
			pendingmessage.NewMockSentSignalForgetter(controller), nil, now, dispatchReplica, 2*time.Minute, 8)),
		pendingMessageRepository, &trimmedBefore
}

func TestPendingMessageDispatchTrimsAtMostOnceAMinute(t *testing.T) {
	dispatchApplication, pendingMessageRepository, trimmedBefore := sequencedDispatch(t,
		dispatchNow, dispatchNow.Add(30*time.Second), dispatchNow.Add(time.Minute))
	pendingMessageRepository.EXPECT().FindDispatchCandidates(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, nil).Times(3)

	for range 3 {
		_, dispatchError := dispatchApplication.DispatchPendingMessages(t.Context())
		require.NoError(t, dispatchError)
	}

	assert.Equal(t, []time.Time{sevenDaysBefore, sevenDaysBefore.Add(time.Minute)}, *trimmedBefore)
}

func TestPendingMessageDispatchTakesEachMessageAtTheMomentItsTurnComes(t *testing.T) {
	turnCameAt := dispatchNow.Add(3 * time.Minute)
	dispatchApplication, pendingMessageRepository, _ := sequencedDispatch(t, dispatchNow, turnCameAt)
	pendingMessageRepository.EXPECT().FindDispatchCandidates(gomock.Any(), dispatchNow, gomock.Any()).
		Return([]pendingmessage.PendingMessage{aDueRoundMessage()}, nil)
	// Claimed until two minutes after its own turn, not after the look at the queue, which is already past.
	pendingMessageRepository.EXPECT().
		Claim(gomock.Any(), queuedMessageID, dispatchReplica, turnCameAt, turnCameAt.Add(2*time.Minute)).
		Return(false, nil)

	_, dispatchError := dispatchApplication.DispatchPendingMessages(t.Context())

	require.NoError(t, dispatchError)
}
