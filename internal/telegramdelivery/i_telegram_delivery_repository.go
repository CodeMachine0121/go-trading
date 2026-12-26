package telegramdelivery

import (
	"context"
)

//go:generate go tool mockgen -source=i_telegram_delivery_repository.go -destination=i_telegram_delivery_repository_mock.go -package=telegramdelivery -self_package=github.com/CodeMachine0121/go-trading/internal/telegramdelivery -mock_names=ITelegramDeliveryRepository=MockTelegramDeliveryRepository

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
