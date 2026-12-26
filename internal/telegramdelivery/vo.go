package telegramdelivery

import "time"

// DeliveryResultVo is how one send went; RetryAfter is set only when the destination said how long to wait before trying again.
type DeliveryResultVo struct {
	FailureReason DeliveryFailureReasonVo
	RetryAfter    time.Duration
}

// DeliveryFailureReasonVo is why a message did not arrive; the four reasons stay distinct because each calls for a different fix.
type DeliveryFailureReasonVo string

const (
	// DeliveryFailureNone means the delivery succeeded.
	DeliveryFailureNone DeliveryFailureReasonVo = ""
	// DeliveryFailureCredentialRejected means the bot token is wrong.
	DeliveryFailureCredentialRejected DeliveryFailureReasonVo = "credentialRejected"
	// DeliveryFailureDestinationNotFound means the chat identifier is wrong.
	DeliveryFailureDestinationNotFound DeliveryFailureReasonVo = "destinationNotFound"
	// DeliveryFailureUnreachable is no answer or an unintelligible one.
	DeliveryFailureUnreachable DeliveryFailureReasonVo = "unreachable"
	// DeliveryFailureTimedOut is kept apart from unreachable because slow and absent warrant different waits.
	DeliveryFailureTimedOut DeliveryFailureReasonVo = "timedOut"
)

// ToDto derives success from the reason so the two can never disagree.
func (deliveryFailureReasonVo DeliveryFailureReasonVo) ToDto() TestMessageResultDto {
	return TestMessageResultDto{
		Delivered:     deliveryFailureReasonVo == DeliveryFailureNone,
		FailureReason: string(deliveryFailureReasonVo),
	}
}

// MessageDeliveryCredentialVo is the only type holding a usable bot token; it lives for one hop from domain to infrastructure and never travels back out.
type MessageDeliveryCredentialVo struct {
	// BotToken is unsealed moments before it is used.
	BotToken string
	ChatID   string
}
