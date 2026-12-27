package pendingmessage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
)

var (
	errJournalStorage = errors.New("the database went away")
	journalLookedAt   = time.Date(2026, 10, 2, 8, 0, 0, 0, time.UTC)
)

// journalledDispatch sends one message through a queue, a bot and a venue that write down everything they are asked, in order.
// Its clock moves on a second with every reading, so each moment tells which reading it came from.
type journalledDispatch struct {
	t        *testing.T
	entries  []string
	readings int
	message  PendingMessage
	answer   telegramdelivery.DeliveryResultVo
	failures map[string]error
}

func newJournalledDispatch(t *testing.T) *journalledDispatch {
	roundDueAt := journalLookedAt.Add(-5 * time.Minute)

	return &journalledDispatch{
		t: t, failures: map[string]error{},
		message: PendingMessage{
			ID: 41, StrategyBotID: 3, Symbol: "BTCUSDT", RoundDueAt: &roundDueAt, RecipientUserID: 7, Kind: "round", Signal: "buy",
			Text: "Run 52", Status: "ready", NextAttemptAt: journalLookedAt, ExpiresAt: journalLookedAt.Add(5 * time.Minute),
		},
	}
}

func (journal *journalledDispatch) asked(step string, details string) error {
	journal.entries = append(journal.entries, step+": "+details)

	return journal.failures[step]
}

// dispatch looks at the queue once and reports how many arrived and what was logged, without the time in front.
func (journal *journalledDispatch) dispatch() (int, string) {
	controller := gomock.NewController(journal.t)
	queue := NewMockPendingMessageRepository(controller)
	queue.EXPECT().DeleteSettledBefore(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, cutoff time.Time) error {
			return journal.asked("trim", cutoff.Format(time.DateTime))
		})
	queue.EXPECT().FindDispatchCandidates(gomock.Any(), gomock.Any(), 500).
		DoAndReturn(func(_ context.Context, moment time.Time, _ int) ([]PendingMessage, error) {
			return []PendingMessage{journal.message}, journal.asked("look", moment.Format(time.TimeOnly))
		})
	queue.EXPECT().Claim(gomock.Any(), uint(41), "replica-a", gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ uint, _ string, moment time.Time, until time.Time) (bool, error) {
			claimError := journal.asked("claim", moment.Format(time.TimeOnly)+" to "+until.Format(time.TimeOnly))

			return claimError == nil, claimError
		}).AnyTimes()
	queue.EXPECT().MarkSent(gomock.Any(), uint(41), "replica-a", gomock.Any()).
		DoAndReturn(func(_ context.Context, _ uint, _ string, settledAt time.Time) error {
			return journal.asked("mark sent", settledAt.Format(time.TimeOnly))
		}).AnyTimes()
	queue.EXPECT().Reschedule(gomock.Any(), uint(41), "replica-a", gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ uint, _ string, attemptCount int, nextAttemptAt time.Time) error {
			return journal.asked("reschedule", fmt.Sprintf("attempt %d at %s", attemptCount, nextAttemptAt.Format(time.TimeOnly)))
		}).AnyTimes()
	queue.EXPECT().Abandon(gomock.Any(), uint(41), "replica-a", gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ uint, _ string, reason PendingMessageAbandonReasonVo, settledAt time.Time) error {
			return journal.asked("abandon", string(reason)+" at "+settledAt.Format(time.TimeOnly))
		}).AnyTimes()
	halter := NewMockStrategyBotHalter(controller)
	halter.EXPECT().HaltForRefusedMessage(gomock.Any(), uint(3), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ uint, refusal PendingMessageAbandonReasonVo, refusedAt time.Time) error {
			return journal.asked("halt", string(refusal)+" at "+refusedAt.Format(time.TimeOnly))
		}).AnyTimes()
	forgetter := NewMockSentSignalForgetter(controller)
	forgetter.EXPECT().ForgetSentSignal(gomock.Any(), uint(3), "BTCUSDT", gomock.Any()).
		DoAndReturn(func(_ context.Context, _ uint, _ string, roundDueAt time.Time) error {
			return journal.asked("forget", roundDueAt.Format(time.TimeOnly))
		}).AnyTimes()
	deliveries := telegramdelivery.NewMockTelegramDeliveryRepository(controller)
	deliveries.EXPECT().FindOneByUser(gomock.Any(), uint(7)).
		Return(telegramdelivery.TelegramDelivery{UserID: 7, SealedBotToken: "sealed", ChatID: "987654"}, nil).AnyTimes()
	seals := telegramdelivery.NewMockSecretSealProxy(controller)
	seals.EXPECT().Unseal("sealed").Return("the-token", nil).AnyTimes()
	venue := telegramdelivery.NewMockMessageDeliveryProxy(controller)
	venue.EXPECT().Deliver(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ telegramdelivery.MessageDeliveryCredentialVo, text string) (telegramdelivery.DeliveryResultVo, error) {
			return journal.answer, journal.asked("deliver", text)
		}).AnyTimes()

	recorded := &bytes.Buffer{}
	previousWriter, previousFlags := log.Writer(), log.Flags()
	log.SetOutput(recorded)
	log.SetFlags(0)
	defer func() {
		log.SetOutput(previousWriter)
		log.SetFlags(previousFlags)
	}()

	deliveredCount, dispatchError := NewPendingMessageDispatchApplication(NewPendingMessageService(
		queue, halter, forgetter, telegramdelivery.NewTelegramDeliveryUseCase(deliveries, seals, venue),
		func() time.Time {
			journal.readings++

			return journalLookedAt.Add(time.Duration(journal.readings-1) * time.Second)
		}, "replica-a", 2*time.Minute, 1)).DispatchPendingMessages(journal.t.Context())
	require.NoError(journal.t, dispatchError)

	return deliveredCount, recorded.String()
}

func TestAQueuedMessageIsHandledInOneOrderWhateverComesOfIt(t *testing.T) {
	expire := func(journal *journalledDispatch) { journal.message.ExpiresAt = journalLookedAt.Add(time.Second) }
	refuse := func(journal *journalledDispatch) {
		journal.answer.FailureReason = telegramdelivery.DeliveryFailureCredentialRejected
	}
	testCases := []struct {
		name           string
		arrange        func(journal *journalledDispatch)
		expected       []string
		expectedLog    string
		deliveredCount int
	}{
		{name: "sent", arrange: func(*journalledDispatch) {}, deliveredCount: 1,
			expected: []string{"deliver: Run 52", "mark sent: 08:00:02"}},
		{name: "sent again after a claim ran out", deliveredCount: 1,
			arrange:     func(journal *journalledDispatch) { journal.message.Status = "sending" },
			expected:    []string{"deliver: Run 52", "mark sent: 08:00:02"},
			expectedLog: "pending message 41 is being sent again: the replica sending it never said how it went\n"},
		{name: "sent but not marked", deliveredCount: 1,
			arrange:     func(journal *journalledDispatch) { journal.failures["mark sent"] = errJournalStorage },
			expected:    []string{"deliver: Run 52", "mark sent: 08:00:02"},
			expectedLog: "pending message 41 was sent but could not be marked so: the database went away\n"},
		{name: "expired",
			arrange:     expire,
			expected:    []string{"forget: 07:55:00", "abandon: expired at 08:00:01"},
			expectedLog: "pending message 41 given up: not sent before it stopped mattering\n"},
		{name: "expired when a claim ran out",
			arrange: func(journal *journalledDispatch) {
				expire(journal)
				journal.message.Status = "sending"
			},
			expected: []string{"forget: 07:55:00", "abandon: expired at 08:00:01"},
			expectedLog: "pending message 41 is being sent again: the replica sending it never said how it went\n" +
				"pending message 41 given up: not sent before it stopped mattering\n"},
		{name: "expired, speaking for no round",
			arrange: func(journal *journalledDispatch) {
				expire(journal)
				journal.message.Kind, journal.message.Signal, journal.message.RoundDueAt = "lifecycle", "", nil
			},
			expected:    []string{"abandon: expired at 08:00:01"},
			expectedLog: "pending message 41 given up: not sent before it stopped mattering\n"},
		{name: "expired, the signal not forgotten",
			arrange: func(journal *journalledDispatch) {
				expire(journal)
				journal.failures["forget"] = errJournalStorage
			},
			expected:    []string{"forget: 07:55:00"},
			expectedLog: "pending message 41 expired but its bot could not forget the signal: the database went away\n"},
		{name: "expired, not given up",
			arrange: func(journal *journalledDispatch) {
				expire(journal)
				journal.failures["abandon"] = errJournalStorage
			},
			expected:    []string{"forget: 07:55:00", "abandon: expired at 08:00:01"},
			expectedLog: "pending message 41 could not be given up: the database went away\n"},
		{name: "refused for good",
			arrange:     refuse,
			expected:    []string{"deliver: Run 52", "halt: credentialRejected at 08:00:02", "abandon: credentialRejected at 08:00:02"},
			expectedLog: "pending message 41 given up and its bot halted: credentialRejected\n"},
		{name: "refused, the bot not halted",
			arrange: func(journal *journalledDispatch) {
				refuse(journal)
				journal.failures["halt"] = errJournalStorage
			},
			expected:    []string{"deliver: Run 52", "halt: credentialRejected at 08:00:02"},
			expectedLog: "pending message 41 was refused but its bot could not be halted: the database went away\n"},
		{name: "refused, not given up",
			arrange: func(journal *journalledDispatch) {
				refuse(journal)
				journal.failures["abandon"] = errJournalStorage
			},
			expected:    []string{"deliver: Run 52", "halt: credentialRejected at 08:00:02", "abandon: credentialRejected at 08:00:02"},
			expectedLog: "pending message 41 could not be given up: the database went away\n"},
		{name: "put back to wait",
			arrange: func(journal *journalledDispatch) {
				journal.answer.FailureReason = telegramdelivery.DeliveryFailureUnreachable
				journal.message.AttemptCount = 2
			},
			expected: []string{"deliver: Run 52", "reschedule: attempt 3 at 08:00:10"}},
		{name: "not put back to wait",
			arrange: func(journal *journalledDispatch) {
				journal.answer.FailureReason = telegramdelivery.DeliveryFailureUnreachable
				journal.failures["reschedule"] = errJournalStorage
			},
			expected:    []string{"deliver: Run 52", "reschedule: attempt 1 at 08:00:04"},
			expectedLog: "pending message 41 could not be put back to wait: the database went away\n"},
		{name: "not taken",
			arrange:     func(journal *journalledDispatch) { journal.failures["claim"] = errJournalStorage },
			expected:    []string{},
			expectedLog: "pending message 41 could not be taken: the database went away\n"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			journal := newJournalledDispatch(t)
			testCase.arrange(journal)

			deliveredCount, recorded := journal.dispatch()

			assert.Equal(t, append([]string{
				"trim: 2026-09-25 08:00:00", "look: 08:00:00", "claim: 08:00:01 to 08:02:01",
			}, testCase.expected...), journal.entries)
			assert.Equal(t, testCase.expectedLog, recorded)
			assert.Equal(t, testCase.deliveredCount, deliveredCount)
		})
	}
}

// A trim that fails still counts as this minute's: the next look goes straight to the queue.
func TestATrimThatFailedIsNotTriedAgainWithinTheMinute(t *testing.T) {
	queue := NewMockPendingMessageRepository(gomock.NewController(t))
	gomock.InOrder(
		queue.EXPECT().DeleteSettledBefore(gomock.Any(), gomock.Any()).Return(errJournalStorage),
		queue.EXPECT().FindDispatchCandidates(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil),
	)
	dispatcher := NewPendingMessageDispatchApplication(NewPendingMessageService(
		queue, nil, nil, nil, func() time.Time { return journalLookedAt }, "replica-a", 2*time.Minute, 1))

	_, firstError := dispatcher.DispatchPendingMessages(t.Context())
	_, secondError := dispatcher.DispatchPendingMessages(t.Context())

	require.ErrorIs(t, firstError, errJournalStorage)
	require.NoError(t, secondError)
}

// As many messages as allowed are in hand at once, and the next is taken when a place is free, oldest first.
func TestMessagesAreSentSideBySideUpToTheLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		queue := NewMockPendingMessageRepository(gomock.NewController(t))
		waiting := []PendingMessage{}
		for id := range uint(5) {
			waiting = append(waiting, PendingMessage{ID: id + 1, RecipientUserID: id + 1, Status: "ready", ExpiresAt: time.Now().Add(time.Hour)})
		}
		queue.EXPECT().DeleteSettledBefore(gomock.Any(), gomock.Any()).Return(nil)
		queue.EXPECT().FindDispatchCandidates(gomock.Any(), gomock.Any(), gomock.Any()).Return(waiting, nil)
		inHand, takenCount := atomic.Int32{}, atomic.Int32{}
		mayGoOn := make(chan struct{})
		queue.EXPECT().Claim(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, id uint, _ string, _ time.Time, _ time.Time) (bool, error) {
				inHand.Add(1)
				takenCount.Add(1)
				assert.LessOrEqual(t, id, uint(takenCount.Load())+1, "a later message was taken before an earlier one")
				<-mayGoOn
				inHand.Add(-1)

				return false, nil
			}).Times(5)
		dispatcher := NewPendingMessageDispatchApplication(NewPendingMessageService(
			queue, nil, nil, nil, time.Now, "replica-a", 2*time.Minute, 2))

		finished := make(chan error, 1)
		go func() {
			_, dispatchError := dispatcher.DispatchPendingMessages(t.Context())
			finished <- dispatchError
		}()

		synctest.Wait()
		assert.Equal(t, int32(2), inHand.Load())
		assert.Equal(t, int32(2), takenCount.Load())
		mayGoOn <- struct{}{}
		synctest.Wait()
		assert.Equal(t, int32(2), inHand.Load())
		assert.Equal(t, int32(3), takenCount.Load())
		close(mayGoOn)
		assert.NoError(t, <-finished)
	})
}

func TestQueueingWhatABotSaysAboutItself(t *testing.T) {
	queue := NewMockPendingMessageRepository(gomock.NewController(t))
	queue.EXPECT().Enqueue(gomock.Any(), PendingMessage{
		StrategyBotID: 3, RecipientUserID: 7, Kind: "lifecycle", Text: "started", Status: "ready",
		NextAttemptAt: journalLookedAt, ExpiresAt: journalLookedAt.Add(time.Hour), CreatedAt: journalLookedAt,
	}).Return(errJournalStorage)
	service := NewPendingMessageService(queue, nil, nil, nil, func() time.Time { return journalLookedAt }, "replica-a", 2*time.Minute, 1)

	assert.ErrorIs(t, service.EnqueueLifecycleMessage(t.Context(), 3, 7, "started"), errJournalStorage)
}

func TestAnAutoOrderMessageIsWorthSendingForAnHour(t *testing.T) {
	message := NewAutoOrderPendingMessageDomain(3, 7, "filled", journalLookedAt)

	assert.Equal(t, PendingMessage{
		StrategyBotID: 3, RecipientUserID: 7, Kind: "autoOrder", Text: "filled", Status: "ready",
		NextAttemptAt: journalLookedAt, ExpiresAt: journalLookedAt.Add(time.Hour), CreatedAt: journalLookedAt,
	}, message.ToEntity())
	_, speaksForARound := message.RoundDueAt()
	assert.False(t, speaksForARound)
}
