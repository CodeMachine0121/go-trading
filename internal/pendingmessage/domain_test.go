package pendingmessage

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
)

// attemptedAt and the moments derived from it are written out so assertions state the requirement.
var attemptedAt = time.Date(2026, 10, 2, 8, 0, 0, 0, time.UTC)

func aQueuedMessage(status PendingMessageStatusVo, attemptCount int) PendingMessage {
	roundDueAt := time.Date(2026, 10, 2, 7, 59, 0, 0, time.UTC)

	return PendingMessage{
		RoundDueAt: &roundDueAt,
		ID:         1, StrategyBotID: 3, RecipientUserID: 7, Kind: string(PendingMessageRound),
		Signal: string(position.SignalBuy), Text: "🔖 Run 52", Status: string(status), AttemptCount: attemptCount,
		NextAttemptAt: attemptedAt, ExpiresAt: time.Date(2026, 10, 2, 8, 5, 0, 0, time.UTC),
	}
}

func TestPendingMessageDomain_IsTooLateFromItsDeadlineOn(t *testing.T) {
	testCases := []struct {
		name     string
		at       time.Time
		expected bool
	}{
		{name: "at the deadline itself it is too late", at: time.Date(2026, 10, 2, 8, 5, 0, 0, time.UTC), expected: true},
		{name: "a second before the deadline it still counts", at: time.Date(2026, 10, 2, 8, 4, 59, 0, time.UTC), expected: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			message := NewPendingMessageDomain(aQueuedMessage(PendingMessageReady, 0))

			assert.Equal(t, testCase.expected, message.IsExpiredAt(testCase.at))
		})
	}
}

func TestPendingMessageDomain_AfterAnAttempt(t *testing.T) {
	testCases := []struct {
		name           string
		attemptCount   int
		deliveryResult telegramdelivery.DeliveryResultVo
		// expiresAt overrides the queued message's deadline, which is otherwise five minutes on.
		expiresAt time.Time
		expected  PendingMessageAttemptOutcomeVo
	}{
		{
			name: "a delivered message is sent", deliveryResult: telegramdelivery.DeliveryResultVo{},
			expected: PendingMessageAttemptOutcomeVo{Kind: PendingMessageAttemptSent},
		},
		{
			name: "the first failure waits two seconds", attemptCount: 0,
			deliveryResult: telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureUnreachable},
			expected: PendingMessageAttemptOutcomeVo{Kind: PendingMessageAttemptRetry, AttemptCount: 1,
				NextAttemptAt: time.Date(2026, 10, 2, 8, 0, 2, 0, time.UTC)},
		},
		{
			name: "the third failure waits eight seconds", attemptCount: 2,
			deliveryResult: telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureTimedOut},
			expected: PendingMessageAttemptOutcomeVo{Kind: PendingMessageAttemptRetry, AttemptCount: 3,
				NextAttemptAt: time.Date(2026, 10, 2, 8, 0, 8, 0, time.UTC)},
		},
		{
			name: "the wait never grows past five minutes", attemptCount: 20,
			deliveryResult: telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureUnreachable},
			expected: PendingMessageAttemptOutcomeVo{Kind: PendingMessageAttemptRetry, AttemptCount: 21,
				NextAttemptAt: time.Date(2026, 10, 2, 8, 5, 0, 0, time.UTC)},
		},
		{
			name: "Telegram asking for seven seconds is honoured over a shorter wait", attemptCount: 0,
			deliveryResult: telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureUnreachable, RetryAfter: 7 * time.Second},
			expected: PendingMessageAttemptOutcomeVo{Kind: PendingMessageAttemptRetry, AttemptCount: 1,
				NextAttemptAt: time.Date(2026, 10, 2, 8, 0, 7, 0, time.UTC)},
		},
		{
			name: "a longer wait of our own beats a shorter one Telegram asked for", attemptCount: 5,
			deliveryResult: telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureUnreachable, RetryAfter: 7 * time.Second},
			expected: PendingMessageAttemptOutcomeVo{Kind: PendingMessageAttemptRetry, AttemptCount: 6,
				NextAttemptAt: time.Date(2026, 10, 2, 8, 1, 4, 0, time.UTC)},
		},
		{
			name: "a wait never runs past the message's deadline", attemptCount: 20,
			deliveryResult: telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureUnreachable},
			expiresAt:      time.Date(2026, 10, 2, 8, 1, 0, 0, time.UTC),
			expected: PendingMessageAttemptOutcomeVo{Kind: PendingMessageAttemptRetry, AttemptCount: 21,
				NextAttemptAt: time.Date(2026, 10, 2, 8, 1, 0, 0, time.UTC)},
		},
		{
			name:           "a rejected token is refused and halts the bot",
			deliveryResult: telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureCredentialRejected},
			expected: PendingMessageAttemptOutcomeVo{Kind: PendingMessageAttemptRefused,
				AbandonReason: PendingMessageAbandonedCredentialRejected},
		},
		{
			name:           "an unknown chat is refused and halts the bot",
			deliveryResult: telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureDestinationNotFound},
			expected: PendingMessageAttemptOutcomeVo{Kind: PendingMessageAttemptRefused,
				AbandonReason: PendingMessageAbandonedDestinationNotFound},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			queued := aQueuedMessage(PendingMessageSending, testCase.attemptCount)
			if !testCase.expiresAt.IsZero() {
				queued.ExpiresAt = testCase.expiresAt
			}
			message := NewPendingMessageDomain(queued)

			assert.Equal(t, testCase.expected, message.AfterAttempt(testCase.deliveryResult, nil, attemptedAt))
		})
	}
}

func TestPendingMessageDomain_AfterAnAttemptThatFailedOnThisSide(t *testing.T) {
	testCases := []struct {
		name         string
		deliverError error
		expected     PendingMessageAttemptOutcomeVo
	}{
		{
			name: "a removed delivery setting is refused and halts the bot", deliverError: telegramdelivery.ErrTelegramDeliveryNotConfigured,
			expected: PendingMessageAttemptOutcomeVo{
				Kind: PendingMessageAttemptRefused, AbandonReason: PendingMessageAbandonedDeliveryNotConfigured},
		},
		{
			name: "any other failure on this side is retried, never halts", deliverError: errors.New("the request could not be built"),
			expected: PendingMessageAttemptOutcomeVo{Kind: PendingMessageAttemptRetry, AttemptCount: 1,
				NextAttemptAt: time.Date(2026, 10, 2, 8, 0, 2, 0, time.UTC)},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			message := NewPendingMessageDomain(aQueuedMessage(PendingMessageSending, 0))

			assert.Equal(t, testCase.expected,
				message.AfterAttempt(telegramdelivery.DeliveryResultVo{}, testCase.deliverError, attemptedAt))
		})
	}
}

func TestPendingMessageDomain_OnlyARoundMessageMakesItsBotForget(t *testing.T) {
	roundMessage := aQueuedMessage(PendingMessageReady, 0)
	lifecycleMessage := aQueuedMessage(PendingMessageReady, 0)
	lifecycleMessage.Kind = string(PendingMessageLifecycle)
	lifecycleMessage.Signal = ""

	assert.True(t, NewPendingMessageDomain(roundMessage).ForgetsSignalWhenAbandoned())
	assert.False(t, NewPendingMessageDomain(lifecycleMessage).ForgetsSignalWhenAbandoned())
}

func TestPendingMessageDomain_WhenAMessageMayBeSent(t *testing.T) {
	oneSecondOn := time.Date(2026, 10, 2, 8, 0, 1, 0, time.UTC)
	testCases := []struct {
		name          string
		status        string
		nextAttemptAt time.Time
		claimedUntil  *time.Time
		expected      bool
	}{
		{name: "a ready message whose wait is over", status: string(PendingMessageReady),
			nextAttemptAt: attemptedAt, expected: true},
		{name: "a ready message still waiting", status: string(PendingMessageReady),
			nextAttemptAt: oneSecondOn, expected: false},
		{name: "a message another replica is still sending", status: string(PendingMessageSending),
			claimedUntil: &oneSecondOn, expected: false},
		{name: "a message whose sender's claim ran out", status: string(PendingMessageSending),
			claimedUntil: &attemptedAt, expected: true},
		{name: "a message already sent", status: string(PendingMessageSent), expected: false},
		{name: "a damaged status is read as ready", status: "garbled", nextAttemptAt: attemptedAt, expected: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			stored := aQueuedMessage(PendingMessageReady, 0)
			stored.Status = testCase.status
			stored.NextAttemptAt = testCase.nextAttemptAt
			stored.ClaimedUntil = testCase.claimedUntil

			assert.Equal(t, testCase.expected, NewPendingMessageDomain(stored).IsDispatchableAt(attemptedAt))
		})
	}
}

func TestRoundPendingMessageDomain_GivesUpAfterTheIntervalButNeverWithinFiveMinutes(t *testing.T) {
	testCases := []struct {
		name              string
		triggerInterval   time.Duration
		expectedExpiresAt time.Time
	}{
		{name: "a one-minute bot still gets five minutes", triggerInterval: time.Minute,
			expectedExpiresAt: time.Date(2026, 10, 2, 8, 5, 0, 0, time.UTC)},
		{name: "a fifteen-minute bot gets its own interval", triggerInterval: 15 * time.Minute,
			expectedExpiresAt: time.Date(2026, 10, 2, 8, 15, 0, 0, time.UTC)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			queued := NewRoundPendingMessageDomain(RoundMessageDto{
				StrategyBotID: 3, RecipientUserID: 7, Symbol: "ETHUSDT", RoundDueAt: attemptedAt.Add(-time.Minute),
				Signal: position.SignalBuy, Text: "🔖 Run 52", TriggerInterval: testCase.triggerInterval,
			}, attemptedAt).ToEntity()

			assert.Equal(t, testCase.expectedExpiresAt, queued.ExpiresAt)
			assert.Equal(t, "ETHUSDT", queued.Symbol)
			assert.Equal(t, string(PendingMessageRound), queued.Kind)
			assert.Equal(t, string(PendingMessageReady), queued.Status)
			assert.Equal(t, attemptedAt, queued.NextAttemptAt)
		})
	}
}

func TestLifecyclePendingMessageDomain_GivesUpAfterAnHour(t *testing.T) {
	queued := NewLifecyclePendingMessageDomain(3, 7, "已停止", attemptedAt).ToEntity()

	assert.Equal(t, time.Date(2026, 10, 2, 9, 0, 0, 0, time.UTC), queued.ExpiresAt)
	assert.Equal(t, string(PendingMessageLifecycle), queued.Kind)
	assert.Nil(t, queued.RoundDueAt)
}

func TestPendingMessageQueueDomain_SendsEachPersonsOldestMessageFirst(t *testing.T) {
	testCases := []struct {
		name        string
		messages    []PendingMessage
		expectedIDs []uint
	}{
		{
			name: "one head per person, people never wait on each other",
			messages: []PendingMessage{
				{ID: 1, RecipientUserID: 1, Status: string(PendingMessageReady), NextAttemptAt: attemptedAt, ExpiresAt: attemptedAt.Add(time.Hour)},
				{ID: 2, RecipientUserID: 1, Status: string(PendingMessageReady), NextAttemptAt: attemptedAt, ExpiresAt: attemptedAt.Add(time.Hour)},
				{ID: 3, RecipientUserID: 2, Status: string(PendingMessageReady), NextAttemptAt: attemptedAt, ExpiresAt: attemptedAt.Add(time.Hour)},
			},
			expectedIDs: []uint{1, 3},
		},
		{
			name: "a later message waits while the earlier one is still waiting to be retried",
			messages: []PendingMessage{
				{ID: 1, RecipientUserID: 1, Status: string(PendingMessageReady),
					NextAttemptAt: attemptedAt.Add(time.Minute), ExpiresAt: attemptedAt.Add(time.Hour)},
				{ID: 2, RecipientUserID: 1, Status: string(PendingMessageReady), NextAttemptAt: attemptedAt, ExpiresAt: attemptedAt.Add(time.Hour)},
			},
			expectedIDs: []uint{},
		},
		{
			name: "a later message that already expired is let through to be given up",
			messages: []PendingMessage{
				{ID: 1, RecipientUserID: 1, Status: string(PendingMessageReady),
					NextAttemptAt: attemptedAt.Add(time.Minute), ExpiresAt: attemptedAt.Add(time.Hour)},
				{ID: 2, RecipientUserID: 1, Status: string(PendingMessageReady), NextAttemptAt: attemptedAt,
					ExpiresAt: attemptedAt},
				{ID: 3, RecipientUserID: 1, Status: string(PendingMessageReady), NextAttemptAt: attemptedAt,
					ExpiresAt: attemptedAt.Add(time.Hour)},
			},
			expectedIDs: []uint{2},
		},
		{name: "an empty queue has nothing to send", messages: nil, expectedIDs: []uint{}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			heads := NewPendingMessageQueueDomain(testCase.messages).DueAt(attemptedAt)

			headIDs := []uint{}
			for _, head := range heads {
				headIDs = append(headIDs, head.ID())
			}
			assert.Equal(t, testCase.expectedIDs, headIDs)
		})
	}
}

// A return to holding decided no signal, so giving its message up leaves the bot's last signal alone.
func TestPendingMessageDomain_AReturnToHoldingForgetsNothing(t *testing.T) {
	holdMessage := aQueuedMessage(PendingMessageReady, 0)
	holdMessage.Signal = string(position.SignalHold)

	assert.False(t, NewPendingMessageDomain(holdMessage).ForgetsSignalWhenAbandoned())
}
