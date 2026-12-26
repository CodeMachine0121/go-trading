package telegramdelivery

import "context"

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=telegramdelivery -self_package=github.com/CodeMachine0121/go-trading/internal/telegramdelivery -mock_names=ITelegramDeliveryRepository=MockTelegramDeliveryRepository,IBotTokenSealProxy=MockBotTokenSealProxy,IMessageDeliveryProxy=MockMessageDeliveryProxy

// ITelegramDeliveryRepository keys every method by user, enforcing at most one setting per person.
type ITelegramDeliveryRepository interface {
	// FindOneByUser returns ErrTelegramDeliveryNotConfigured when none is set.
	FindOneByUser(executionContext context.Context, userID uint) (TelegramDelivery, error)
	// Upsert replaces any existing setting atomically so concurrent writes rely on the unique index rather than a read-then-write.
	Upsert(
		executionContext context.Context, delivery TelegramDelivery,
	) (TelegramDelivery, error)
	// DeleteByUser is a no-op when nothing is set.
	DeleteByUser(executionContext context.Context, userID uint) error
}

// IBotTokenSealProxy keeps the bot token of a delivery setting unreadable while it is stored.
// Without a key both methods return ErrSecretSealUnavailable; there is deliberately no fallback that stores a token unencrypted.
type IBotTokenSealProxy interface {
	// Seal is randomized, so the same token yields different results.
	Seal(plaintext string) (string, error)
	// Unseal errors on unreadable input rather than returning an empty token that would be sent as if real.
	Unseal(sealed string) (string, error)
}

// IMessageDeliveryProxy sends one message a person can read; Telegram is currently the only implementation.
type IMessageDeliveryProxy interface {
	// Deliver returns a destination's refusal as a reason with a nil error, with how long the destination asked to wait when it said; only local failures (unbuildable request, unreadable answer) are errors.
	Deliver(
		executionContext context.Context,
		credential MessageDeliveryCredentialVo,
		message string,
	) (DeliveryResultVo, error)
}
