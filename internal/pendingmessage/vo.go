package pendingmessage

import "time"

// PendingMessageAbandonReasonVo is why a message will never be sent: it came too late to matter, or its destination
// refused it for good.
type PendingMessageAbandonReasonVo string

const (
	PendingMessageAbandonedExpired               PendingMessageAbandonReasonVo = "expired"
	PendingMessageAbandonedCredentialRejected    PendingMessageAbandonReasonVo = "credentialRejected"
	PendingMessageAbandonedDestinationNotFound   PendingMessageAbandonReasonVo = "destinationNotFound"
	PendingMessageAbandonedDeliveryNotConfigured PendingMessageAbandonReasonVo = "deliveryNotConfigured"
)

// PendingMessageAttemptOutcomeKindVo is what one attempt at sending leaves a message as.
type PendingMessageAttemptOutcomeKindVo string

const (
	PendingMessageAttemptSent PendingMessageAttemptOutcomeKindVo = "sent"
	// PendingMessageAttemptRetry is a failure that may fix itself; the message waits and is tried again.
	PendingMessageAttemptRetry PendingMessageAttemptOutcomeKindVo = "retry"
	// PendingMessageAttemptRefused is a failure that will never fix itself; the message is abandoned and its bot
	// halted.
	PendingMessageAttemptRefused PendingMessageAttemptOutcomeKindVo = "refused"
)

// PendingMessageAttemptOutcomeVo carries a retry's wait or a refusal's reason, never both.
type PendingMessageAttemptOutcomeVo struct {
	Kind          PendingMessageAttemptOutcomeKindVo
	AttemptCount  int
	NextAttemptAt time.Time
	AbandonReason PendingMessageAbandonReasonVo
}

// PendingMessageKindVo tells a round's message from a bot's message about itself, because only the first carries a
// signal the bot must forget if it is never delivered.
type PendingMessageKindVo string

const (
	PendingMessageRound     PendingMessageKindVo = "round"
	PendingMessageLifecycle PendingMessageKindVo = "lifecycle"
	// PendingMessageAutoOrder reports what an auto order did; it speaks for no round, so it never takes a round's place
	// in the queue.
	PendingMessageAutoOrder PendingMessageKindVo = "autoOrder"
)

// PendingMessageStatusVo is where one message waiting to be sent stands; sent and abandoned are settled and never
// change again.
type PendingMessageStatusVo string

const (
	// PendingMessageReady may be taken by any replica once its next attempt is due.
	PendingMessageReady PendingMessageStatusVo = "ready"
	// PendingMessageSending has been taken by one replica; it becomes takeable again if that replica's claim runs out.
	PendingMessageSending PendingMessageStatusVo = "sending"
	PendingMessageSent    PendingMessageStatusVo = "sent"
	// PendingMessageAbandoned will never be sent: it expired, its destination refused for good, or nobody could be
	// told.
	PendingMessageAbandoned PendingMessageStatusVo = "abandoned"
)
