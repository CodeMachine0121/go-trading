package pendingmessage

import (
	"errors"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
)

const (
	// pendingMessageFirstRetryWait doubles with every failed attempt up to pendingMessageLongestRetryWait.
	pendingMessageFirstRetryWait   = 2 * time.Second
	pendingMessageLongestRetryWait = 5 * time.Minute
	// pendingMessageShortestRoundDeadline keeps a one-minute bot's message from being given up within a minute.
	pendingMessageShortestRoundDeadline = 5 * time.Minute
	// pendingMessageLifecycleDeadline is longer because "started" or "stopped" stays true for hours.
	pendingMessageLifecycleDeadline = time.Hour
	// PendingMessageRetention is how long sent and abandoned messages are kept before they are dropped.
	PendingMessageRetention = 7 * 24 * time.Hour
)

// PendingMessageDomain decides what happens to one queued message: when it may be sent, when it is too late, and what one attempt leaves it as.
type PendingMessageDomain struct {
	message PendingMessage
}

// NewPendingMessageDomain reads an unrecognised status as ready, so a damaged row is retried rather than stranded.
func NewPendingMessageDomain(message PendingMessage) PendingMessageDomain {
	switch PendingMessageStatusVo(message.Status) {
	case PendingMessageReady, PendingMessageSending, PendingMessageSent, PendingMessageAbandoned:
	default:
		message.Status = string(PendingMessageReady)
	}

	return PendingMessageDomain{message: message}
}

// NewRoundPendingMessageDomain queues one watched symbol's round message, giving up after the bot's own interval but never within five minutes, since a signal speaks about now.
func NewRoundPendingMessageDomain(
	strategyBotID uint, recipientUserID uint, symbol string, roundDueAt time.Time, signal position.SignalVo,
	text string, triggerInterval time.Duration, now time.Time,
) PendingMessageDomain {
	deadline := max(triggerInterval, pendingMessageShortestRoundDeadline)
	roundDueAtUtc := roundDueAt.UTC()

	return NewPendingMessageDomain(PendingMessage{
		StrategyBotID: strategyBotID, RecipientUserID: recipientUserID, Symbol: symbol, RoundDueAt: &roundDueAtUtc,
		Kind: string(PendingMessageRound), Signal: string(signal), Text: text,
		Status: string(PendingMessageReady), NextAttemptAt: now.UTC(), ExpiresAt: now.UTC().Add(deadline),
		CreatedAt: now.UTC(),
	})
}

// NewLifecyclePendingMessageDomain queues a bot's message about itself.
func NewLifecyclePendingMessageDomain(
	strategyBotID uint, recipientUserID uint, text string, now time.Time,
) PendingMessageDomain {
	return NewPendingMessageDomain(PendingMessage{
		StrategyBotID: strategyBotID, RecipientUserID: recipientUserID,
		Kind: string(PendingMessageLifecycle), Text: text,
		Status: string(PendingMessageReady), NextAttemptAt: now.UTC(),
		ExpiresAt: now.UTC().Add(pendingMessageLifecycleDeadline), CreatedAt: now.UTC(),
	})
}

// NewAutoOrderPendingMessageDomain queues what an auto order did; it stays worth sending as long as a bot's message about itself, since it describes money already moved.
func NewAutoOrderPendingMessageDomain(
	strategyBotID uint, recipientUserID uint, text string, now time.Time,
) PendingMessageDomain {
	return NewPendingMessageDomain(PendingMessage{
		StrategyBotID: strategyBotID, RecipientUserID: recipientUserID,
		Kind: string(PendingMessageAutoOrder), Text: text,
		Status: string(PendingMessageReady), NextAttemptAt: now.UTC(),
		ExpiresAt: now.UTC().Add(pendingMessageLifecycleDeadline), CreatedAt: now.UTC(),
	})
}

func (pendingMessageDomain PendingMessageDomain) ToEntity() PendingMessage {
	return pendingMessageDomain.message
}

func (pendingMessageDomain PendingMessageDomain) ID() uint {
	return pendingMessageDomain.message.ID
}

func (pendingMessageDomain PendingMessageDomain) StrategyBotID() uint {
	return pendingMessageDomain.message.StrategyBotID
}

// Symbol is the watched symbol a round's message speaks for; empty on a message about the bot as a whole.
func (pendingMessageDomain PendingMessageDomain) Symbol() string {
	return pendingMessageDomain.message.Symbol
}

func (pendingMessageDomain PendingMessageDomain) RecipientUserID() uint {
	return pendingMessageDomain.message.RecipientUserID
}

func (pendingMessageDomain PendingMessageDomain) Text() string {
	return pendingMessageDomain.message.Text
}

// RoundDueAt is the round the message speaks for; a bot's message about itself speaks for none.
func (pendingMessageDomain PendingMessageDomain) RoundDueAt() (time.Time, bool) {
	if pendingMessageDomain.message.RoundDueAt == nil {
		return time.Time{}, false
	}

	return *pendingMessageDomain.message.RoundDueAt, true
}

// IsExpiredAt counts the deadline itself as too late.
func (pendingMessageDomain PendingMessageDomain) IsExpiredAt(now time.Time) bool {
	return !now.Before(pendingMessageDomain.message.ExpiresAt)
}

// IsDispatchableAt is a ready message whose wait is over, or one whose sender's claim has run out, which is how a send cut short by a dying replica is retried.
func (pendingMessageDomain PendingMessageDomain) IsDispatchableAt(now time.Time) bool {
	switch PendingMessageStatusVo(pendingMessageDomain.message.Status) {
	case PendingMessageReady:
		return !pendingMessageDomain.message.NextAttemptAt.After(now)
	case PendingMessageSending:
		claimedUntil := pendingMessageDomain.message.ClaimedUntil

		return claimedUntil == nil || !claimedUntil.After(now)
	default:
		return false
	}
}

// IsBeingSentAgain is a message another replica took and never settled, which is the one way a person can receive a message twice.
func (pendingMessageDomain PendingMessageDomain) IsBeingSentAgain() bool {
	return PendingMessageStatusVo(pendingMessageDomain.message.Status) == PendingMessageSending
}

// ForgetsSignalWhenAbandoned is true only for a round's buy or sell message: its bot must not go on believing the owner heard a signal that never arrived. A return to holding decided no signal, so it has none to forget.
func (pendingMessageDomain PendingMessageDomain) ForgetsSignalWhenAbandoned() bool {
	signal := position.SignalVo(pendingMessageDomain.message.Signal)

	return PendingMessageKindVo(pendingMessageDomain.message.Kind) == PendingMessageRound &&
		(signal == position.SignalBuy || signal == position.SignalSell) && pendingMessageDomain.message.RoundDueAt != nil
}

// AfterAttempt halts only on failures the owner must fix: a token or chat Telegram refused, or a delivery setting the owner removed.
// A failure on this side (unreadable setting, unbuildable request) and every other refusal wait twice as long as last time, or as long as the destination asked if that is longer.
func (pendingMessageDomain PendingMessageDomain) AfterAttempt(
	deliveryResult telegramdelivery.DeliveryResultVo, deliverError error, now time.Time,
) PendingMessageAttemptOutcomeVo {
	if errors.Is(deliverError, telegramdelivery.ErrTelegramDeliveryNotConfigured) {
		return PendingMessageAttemptOutcomeVo{
			Kind: PendingMessageAttemptRefused, AbandonReason: PendingMessageAbandonedDeliveryNotConfigured,
		}
	}

	failureReason := deliveryResult.FailureReason
	if deliverError != nil {
		failureReason = telegramdelivery.DeliveryFailureUnreachable
	}

	if failureReason == telegramdelivery.DeliveryFailureNone {
		return PendingMessageAttemptOutcomeVo{Kind: PendingMessageAttemptSent}
	}

	// A refused token or chat is the only refusal that halts; everything else may fix itself.
	switch failureReason {
	case telegramdelivery.DeliveryFailureCredentialRejected:
		return PendingMessageAttemptOutcomeVo{
			Kind: PendingMessageAttemptRefused, AbandonReason: PendingMessageAbandonedCredentialRejected,
		}
	case telegramdelivery.DeliveryFailureDestinationNotFound:
		return PendingMessageAttemptOutcomeVo{
			Kind: PendingMessageAttemptRefused, AbandonReason: PendingMessageAbandonedDestinationNotFound,
		}
	}

	retryWait := pendingMessageFirstRetryWait
	for range pendingMessageDomain.message.AttemptCount {
		retryWait *= 2
		if retryWait >= pendingMessageLongestRetryWait {
			retryWait = pendingMessageLongestRetryWait

			break
		}
	}

	// Never waits past the deadline, so a message that cannot get through is given up as soon as it stops mattering.
	nextAttemptAt := now.Add(max(retryWait, deliveryResult.RetryAfter))
	if nextAttemptAt.After(pendingMessageDomain.message.ExpiresAt) {
		nextAttemptAt = pendingMessageDomain.message.ExpiresAt
	}

	return PendingMessageAttemptOutcomeVo{
		Kind:          PendingMessageAttemptRetry,
		AttemptCount:  pendingMessageDomain.message.AttemptCount + 1,
		NextAttemptAt: nextAttemptAt,
	}
}

// PendingMessageQueueDomain keeps each person's messages in the order they were queued: only a person's oldest unsettled message may be sent.
type PendingMessageQueueDomain struct {
	messages []PendingMessage
}

// NewPendingMessageQueueDomain expects the messages oldest first.
func NewPendingMessageQueueDomain(messages []PendingMessage) PendingMessageQueueDomain {
	return PendingMessageQueueDomain{messages: messages}
}

// DueAt is each person's oldest unsettled message when it may be sent now, plus any later one that has already expired:
// an expired message is never sent, so giving it up cannot break the order, and holding it back would keep its bot believing a signal arrived.
func (pendingMessageQueueDomain PendingMessageQueueDomain) DueAt(now time.Time) []PendingMessageDomain {
	reachedRecipients := map[uint]bool{}
	due := []PendingMessageDomain{}

	for _, message := range pendingMessageQueueDomain.messages {
		candidate := NewPendingMessageDomain(message)
		isHead := !reachedRecipients[message.RecipientUserID]
		reachedRecipients[message.RecipientUserID] = true

		if !candidate.IsDispatchableAt(now) {
			continue
		}
		if isHead || candidate.IsExpiredAt(now) {
			due = append(due, candidate)
		}
	}

	return due
}
