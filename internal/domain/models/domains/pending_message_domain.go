package domains

import (
	"errors"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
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
	message entities.PendingMessage
}

// NewPendingMessageDomain reads an unrecognised status as ready, so a damaged row is retried rather than stranded.
func NewPendingMessageDomain(message entities.PendingMessage) PendingMessageDomain {
	switch vo.PendingMessageStatusVo(message.Status) {
	case vo.PendingMessageReady, vo.PendingMessageSending, vo.PendingMessageSent, vo.PendingMessageAbandoned:
	default:
		message.Status = string(vo.PendingMessageReady)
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

	return NewPendingMessageDomain(entities.PendingMessage{
		StrategyBotID: strategyBotID, RecipientUserID: recipientUserID, Symbol: symbol, RoundDueAt: &roundDueAtUtc,
		Kind: string(vo.PendingMessageRound), Signal: string(signal), Text: text,
		Status: string(vo.PendingMessageReady), NextAttemptAt: now.UTC(), ExpiresAt: now.UTC().Add(deadline),
		CreatedAt: now.UTC(),
	})
}

// NewLifecyclePendingMessageDomain queues a bot's message about itself.
func NewLifecyclePendingMessageDomain(
	strategyBotID uint, recipientUserID uint, text string, now time.Time,
) PendingMessageDomain {
	return NewPendingMessageDomain(entities.PendingMessage{
		StrategyBotID: strategyBotID, RecipientUserID: recipientUserID,
		Kind: string(vo.PendingMessageLifecycle), Text: text,
		Status: string(vo.PendingMessageReady), NextAttemptAt: now.UTC(),
		ExpiresAt: now.UTC().Add(pendingMessageLifecycleDeadline), CreatedAt: now.UTC(),
	})
}

// NewAutoOrderPendingMessageDomain queues what an auto order did; it stays worth sending as long as a bot's message about itself, since it describes money already moved.
func NewAutoOrderPendingMessageDomain(
	strategyBotID uint, recipientUserID uint, text string, now time.Time,
) PendingMessageDomain {
	return NewPendingMessageDomain(entities.PendingMessage{
		StrategyBotID: strategyBotID, RecipientUserID: recipientUserID,
		Kind: string(vo.PendingMessageAutoOrder), Text: text,
		Status: string(vo.PendingMessageReady), NextAttemptAt: now.UTC(),
		ExpiresAt: now.UTC().Add(pendingMessageLifecycleDeadline), CreatedAt: now.UTC(),
	})
}

func (pendingMessageDomain PendingMessageDomain) ToEntity() entities.PendingMessage {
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
	switch vo.PendingMessageStatusVo(pendingMessageDomain.message.Status) {
	case vo.PendingMessageReady:
		return !pendingMessageDomain.message.NextAttemptAt.After(now)
	case vo.PendingMessageSending:
		claimedUntil := pendingMessageDomain.message.ClaimedUntil

		return claimedUntil == nil || !claimedUntil.After(now)
	default:
		return false
	}
}

// IsBeingSentAgain is a message another replica took and never settled, which is the one way a person can receive a message twice.
func (pendingMessageDomain PendingMessageDomain) IsBeingSentAgain() bool {
	return vo.PendingMessageStatusVo(pendingMessageDomain.message.Status) == vo.PendingMessageSending
}

// ForgetsSignalWhenAbandoned is true only for a round's buy or sell message: its bot must not go on believing the owner heard a signal that never arrived. A return to holding decided no signal, so it has none to forget.
func (pendingMessageDomain PendingMessageDomain) ForgetsSignalWhenAbandoned() bool {
	signal := position.SignalVo(pendingMessageDomain.message.Signal)

	return vo.PendingMessageKindVo(pendingMessageDomain.message.Kind) == vo.PendingMessageRound &&
		(signal == position.SignalBuy || signal == position.SignalSell) && pendingMessageDomain.message.RoundDueAt != nil
}

// AfterAttempt halts only on failures the owner must fix: a token or chat Telegram refused, or a delivery setting the owner removed.
// A failure on this side (unreadable setting, unbuildable request) and every other refusal wait twice as long as last time, or as long as the destination asked if that is longer.
func (pendingMessageDomain PendingMessageDomain) AfterAttempt(
	deliveryResult telegramdelivery.DeliveryResultVo, deliverError error, now time.Time,
) vo.PendingMessageAttemptOutcomeVo {
	if errors.Is(deliverError, telegramdelivery.ErrTelegramDeliveryNotConfigured) {
		return vo.PendingMessageAttemptOutcomeVo{
			Kind: vo.PendingMessageAttemptRefused, AbandonReason: vo.PendingMessageAbandonedDeliveryNotConfigured,
		}
	}

	failureReason := deliveryResult.FailureReason
	if deliverError != nil {
		failureReason = telegramdelivery.DeliveryFailureUnreachable
	}

	if failureReason == telegramdelivery.DeliveryFailureNone {
		return vo.PendingMessageAttemptOutcomeVo{Kind: vo.PendingMessageAttemptSent}
	}

	// A refused token or chat is the only refusal that halts; everything else may fix itself.
	switch failureReason {
	case telegramdelivery.DeliveryFailureCredentialRejected:
		return vo.PendingMessageAttemptOutcomeVo{
			Kind: vo.PendingMessageAttemptRefused, AbandonReason: vo.PendingMessageAbandonedCredentialRejected,
		}
	case telegramdelivery.DeliveryFailureDestinationNotFound:
		return vo.PendingMessageAttemptOutcomeVo{
			Kind: vo.PendingMessageAttemptRefused, AbandonReason: vo.PendingMessageAbandonedDestinationNotFound,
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

	return vo.PendingMessageAttemptOutcomeVo{
		Kind:          vo.PendingMessageAttemptRetry,
		AttemptCount:  pendingMessageDomain.message.AttemptCount + 1,
		NextAttemptAt: nextAttemptAt,
	}
}
