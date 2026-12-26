package telegramdelivery

import (
	"context"
)

//go:generate go tool mockgen -source=i_message_delivery_proxy.go -destination=i_message_delivery_proxy_mock.go -package=telegramdelivery -self_package=github.com/CodeMachine0121/go-trading/internal/telegramdelivery -mock_names=IMessageDeliveryProxy=MockMessageDeliveryProxy

// IMessageDeliveryProxy sends one message a person can read; Telegram is currently the only implementation.
type IMessageDeliveryProxy interface {
	// Deliver returns a destination's refusal as a reason with a nil error, with how long the destination asked to wait when it said; only local failures (unbuildable request, unreadable answer) are errors.
	Deliver(
		executionContext context.Context,
		credential MessageDeliveryCredentialVo,
		message string,
	) (DeliveryResultVo, error)
}
