package telegramdelivery

import "errors"

// ErrTelegramDeliveryValidation wraps a message naming the broken rule of a delivery setting or message.
var ErrTelegramDeliveryValidation = errors.New("telegram delivery validation failed")

// ErrTelegramDeliveryNotConfigured is deliberately not a validation failure: the fix is setting delivery up, not correcting input.
var ErrTelegramDeliveryNotConfigured = errors.New("尚未完成 Telegram 設定")
