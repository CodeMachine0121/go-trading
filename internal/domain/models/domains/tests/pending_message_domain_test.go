package domains_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
)

// attemptedAt and the moments derived from it are written out so assertions state the requirement.
var attemptedAt = time.Date(2026, 10, 2, 8, 0, 0, 0, time.UTC)

func aQueuedMessage(status vo.PendingMessageStatusVo, attemptCount int) entities.PendingMessage {
	roundDueAt := time.Date(2026, 10, 2, 7, 59, 0, 0, time.UTC)

	return entities.PendingMessage{
		RoundDueAt: &roundDueAt,
		ID:         1, StrategyBotID: 3, RecipientUserID: 7, Kind: string(vo.PendingMessageRound),
		Signal: string(position.SignalBuy), Text: "🔖 Run 52", Status: string(status), AttemptCount: attemptCount,
		NextAttemptAt: attemptedAt, ExpiresAt: time.Date(2026, 10, 2, 8, 5, 0, 0, time.UTC),
	}
}

func TestPendingMessageDomainIsTooLateFromItsDeadlineOn(t *testing.T) {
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
			message := domains.NewPendingMessageDomain(aQueuedMessage(vo.PendingMessageReady, 0))

			assert.Equal(t, testCase.expected, message.IsExpiredAt(testCase.at))
		})
	}
}

func TestPendingMessageDomainAfterAnAttempt(t *testing.T) {
	testCases := []struct {
		name           string
		attemptCount   int
		deliveryResult telegramdelivery.DeliveryResultVo
		// expiresAt overrides the queued message's deadline, which is otherwise five minutes on.
		expiresAt time.Time
		expected  vo.PendingMessageAttemptOutcomeVo
	}{
		{
			name: "a delivered message is sent", deliveryResult: telegramdelivery.DeliveryResultVo{},
			expected: vo.PendingMessageAttemptOutcomeVo{Kind: vo.PendingMessageAttemptSent},
		},
		{
			name: "the first failure waits two seconds", attemptCount: 0,
			deliveryResult: telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureUnreachable},
			expected: vo.PendingMessageAttemptOutcomeVo{Kind: vo.PendingMessageAttemptRetry, AttemptCount: 1,
				NextAttemptAt: time.Date(2026, 10, 2, 8, 0, 2, 0, time.UTC)},
		},
		{
			name: "the third failure waits eight seconds", attemptCount: 2,
			deliveryResult: telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureTimedOut},
			expected: vo.PendingMessageAttemptOutcomeVo{Kind: vo.PendingMessageAttemptRetry, AttemptCount: 3,
				NextAttemptAt: time.Date(2026, 10, 2, 8, 0, 8, 0, time.UTC)},
		},
		{
			name: "the wait never grows past five minutes", attemptCount: 20,
			deliveryResult: telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureUnreachable},
			expected: vo.PendingMessageAttemptOutcomeVo{Kind: vo.PendingMessageAttemptRetry, AttemptCount: 21,
				NextAttemptAt: time.Date(2026, 10, 2, 8, 5, 0, 0, time.UTC)},
		},
		{
			name: "Telegram asking for seven seconds is honoured over a shorter wait", attemptCount: 0,
			deliveryResult: telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureUnreachable, RetryAfter: 7 * time.Second},
			expected: vo.PendingMessageAttemptOutcomeVo{Kind: vo.PendingMessageAttemptRetry, AttemptCount: 1,
				NextAttemptAt: time.Date(2026, 10, 2, 8, 0, 7, 0, time.UTC)},
		},
		{
			name: "a longer wait of our own beats a shorter one Telegram asked for", attemptCount: 5,
			deliveryResult: telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureUnreachable, RetryAfter: 7 * time.Second},
			expected: vo.PendingMessageAttemptOutcomeVo{Kind: vo.PendingMessageAttemptRetry, AttemptCount: 6,
				NextAttemptAt: time.Date(2026, 10, 2, 8, 1, 4, 0, time.UTC)},
		},
		{
			name: "a wait never runs past the message's deadline", attemptCount: 20,
			deliveryResult: telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureUnreachable},
			expiresAt:      time.Date(2026, 10, 2, 8, 1, 0, 0, time.UTC),
			expected: vo.PendingMessageAttemptOutcomeVo{Kind: vo.PendingMessageAttemptRetry, AttemptCount: 21,
				NextAttemptAt: time.Date(2026, 10, 2, 8, 1, 0, 0, time.UTC)},
		},
		{
			name:           "a rejected token is refused and halts the bot",
			deliveryResult: telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureCredentialRejected},
			expected: vo.PendingMessageAttemptOutcomeVo{Kind: vo.PendingMessageAttemptRefused,
				AbandonReason: vo.PendingMessageAbandonedCredentialRejected},
		},
		{
			name:           "an unknown chat is refused and halts the bot",
			deliveryResult: telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureDestinationNotFound},
			expected: vo.PendingMessageAttemptOutcomeVo{Kind: vo.PendingMessageAttemptRefused,
				AbandonReason: vo.PendingMessageAbandonedDestinationNotFound},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			queued := aQueuedMessage(vo.PendingMessageSending, testCase.attemptCount)
			if !testCase.expiresAt.IsZero() {
				queued.ExpiresAt = testCase.expiresAt
			}
			message := domains.NewPendingMessageDomain(queued)

			assert.Equal(t, testCase.expected, message.AfterAttempt(testCase.deliveryResult, nil, attemptedAt))
		})
	}
}

func TestPendingMessageDomainAfterAnAttemptThatFailedOnThisSide(t *testing.T) {
	testCases := []struct {
		name         string
		deliverError error
		expected     vo.PendingMessageAttemptOutcomeVo
	}{
		{
			name: "a removed delivery setting is refused and halts the bot", deliverError: telegramdelivery.ErrTelegramDeliveryNotConfigured,
			expected: vo.PendingMessageAttemptOutcomeVo{
				Kind: vo.PendingMessageAttemptRefused, AbandonReason: vo.PendingMessageAbandonedDeliveryNotConfigured},
		},
		{
			name: "any other failure on this side is retried, never halts", deliverError: errors.New("the request could not be built"),
			expected: vo.PendingMessageAttemptOutcomeVo{Kind: vo.PendingMessageAttemptRetry, AttemptCount: 1,
				NextAttemptAt: time.Date(2026, 10, 2, 8, 0, 2, 0, time.UTC)},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			message := domains.NewPendingMessageDomain(aQueuedMessage(vo.PendingMessageSending, 0))

			assert.Equal(t, testCase.expected,
				message.AfterAttempt(telegramdelivery.DeliveryResultVo{}, testCase.deliverError, attemptedAt))
		})
	}
}

func TestPendingMessageDomainOnlyARoundMessageMakesItsBotForget(t *testing.T) {
	roundMessage := aQueuedMessage(vo.PendingMessageReady, 0)
	lifecycleMessage := aQueuedMessage(vo.PendingMessageReady, 0)
	lifecycleMessage.Kind = string(vo.PendingMessageLifecycle)
	lifecycleMessage.Signal = ""

	assert.True(t, domains.NewPendingMessageDomain(roundMessage).ForgetsSignalWhenAbandoned())
	assert.False(t, domains.NewPendingMessageDomain(lifecycleMessage).ForgetsSignalWhenAbandoned())
}

func TestPendingMessageDomainWhenAMessageMayBeSent(t *testing.T) {
	oneSecondOn := time.Date(2026, 10, 2, 8, 0, 1, 0, time.UTC)
	testCases := []struct {
		name          string
		status        string
		nextAttemptAt time.Time
		claimedUntil  *time.Time
		expected      bool
	}{
		{name: "a ready message whose wait is over", status: string(vo.PendingMessageReady),
			nextAttemptAt: attemptedAt, expected: true},
		{name: "a ready message still waiting", status: string(vo.PendingMessageReady),
			nextAttemptAt: oneSecondOn, expected: false},
		{name: "a message another replica is still sending", status: string(vo.PendingMessageSending),
			claimedUntil: &oneSecondOn, expected: false},
		{name: "a message whose sender's claim ran out", status: string(vo.PendingMessageSending),
			claimedUntil: &attemptedAt, expected: true},
		{name: "a message already sent", status: string(vo.PendingMessageSent), expected: false},
		{name: "a damaged status is read as ready", status: "garbled", nextAttemptAt: attemptedAt, expected: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			stored := aQueuedMessage(vo.PendingMessageReady, 0)
			stored.Status = testCase.status
			stored.NextAttemptAt = testCase.nextAttemptAt
			stored.ClaimedUntil = testCase.claimedUntil

			assert.Equal(t, testCase.expected, domains.NewPendingMessageDomain(stored).IsDispatchableAt(attemptedAt))
		})
	}
}

func TestNewRoundPendingMessageDomainGivesUpAfterTheIntervalButNeverWithinFiveMinutes(t *testing.T) {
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
			queued := domains.NewRoundPendingMessageDomain(
				3, 7, "ETHUSDT", attemptedAt.Add(-time.Minute), position.SignalBuy, "🔖 Run 52", testCase.triggerInterval,
				attemptedAt).ToEntity()

			assert.Equal(t, testCase.expectedExpiresAt, queued.ExpiresAt)
			assert.Equal(t, "ETHUSDT", queued.Symbol)
			assert.Equal(t, string(vo.PendingMessageRound), queued.Kind)
			assert.Equal(t, string(vo.PendingMessageReady), queued.Status)
			assert.Equal(t, attemptedAt, queued.NextAttemptAt)
		})
	}
}

func TestNewLifecyclePendingMessageDomainGivesUpAfterAnHour(t *testing.T) {
	queued := domains.NewLifecyclePendingMessageDomain(3, 7, "已停止", attemptedAt).ToEntity()

	assert.Equal(t, time.Date(2026, 10, 2, 9, 0, 0, 0, time.UTC), queued.ExpiresAt)
	assert.Equal(t, string(vo.PendingMessageLifecycle), queued.Kind)
	assert.Nil(t, queued.RoundDueAt)
}

func TestPendingMessageQueueDomainSendsEachPersonsOldestMessageFirst(t *testing.T) {
	testCases := []struct {
		name        string
		messages    []entities.PendingMessage
		expectedIDs []uint
	}{
		{
			name: "one head per person, people never wait on each other",
			messages: []entities.PendingMessage{
				{ID: 1, RecipientUserID: 1, Status: string(vo.PendingMessageReady), NextAttemptAt: attemptedAt, ExpiresAt: attemptedAt.Add(time.Hour)},
				{ID: 2, RecipientUserID: 1, Status: string(vo.PendingMessageReady), NextAttemptAt: attemptedAt, ExpiresAt: attemptedAt.Add(time.Hour)},
				{ID: 3, RecipientUserID: 2, Status: string(vo.PendingMessageReady), NextAttemptAt: attemptedAt, ExpiresAt: attemptedAt.Add(time.Hour)},
			},
			expectedIDs: []uint{1, 3},
		},
		{
			name: "a later message waits while the earlier one is still waiting to be retried",
			messages: []entities.PendingMessage{
				{ID: 1, RecipientUserID: 1, Status: string(vo.PendingMessageReady),
					NextAttemptAt: attemptedAt.Add(time.Minute), ExpiresAt: attemptedAt.Add(time.Hour)},
				{ID: 2, RecipientUserID: 1, Status: string(vo.PendingMessageReady), NextAttemptAt: attemptedAt, ExpiresAt: attemptedAt.Add(time.Hour)},
			},
			expectedIDs: []uint{},
		},
		{
			name: "a later message that already expired is let through to be given up",
			messages: []entities.PendingMessage{
				{ID: 1, RecipientUserID: 1, Status: string(vo.PendingMessageReady),
					NextAttemptAt: attemptedAt.Add(time.Minute), ExpiresAt: attemptedAt.Add(time.Hour)},
				{ID: 2, RecipientUserID: 1, Status: string(vo.PendingMessageReady), NextAttemptAt: attemptedAt,
					ExpiresAt: attemptedAt},
				{ID: 3, RecipientUserID: 1, Status: string(vo.PendingMessageReady), NextAttemptAt: attemptedAt,
					ExpiresAt: attemptedAt.Add(time.Hour)},
			},
			expectedIDs: []uint{2},
		},
		{name: "an empty queue has nothing to send", messages: nil, expectedIDs: []uint{}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			heads := domains.NewPendingMessageQueueDomain(testCase.messages).DueAt(attemptedAt)

			headIDs := []uint{}
			for _, head := range heads {
				headIDs = append(headIDs, head.ID())
			}
			assert.Equal(t, testCase.expectedIDs, headIDs)
		})
	}
}

// A return to holding decided no signal, so giving its message up leaves the bot's last signal alone.
func TestPendingMessageDomainAReturnToHoldingForgetsNothing(t *testing.T) {
	holdMessage := aQueuedMessage(vo.PendingMessageReady, 0)
	holdMessage.Signal = string(position.SignalHold)

	assert.False(t, domains.NewPendingMessageDomain(holdMessage).ForgetsSignalWhenAbandoned())
}
