package config

import "time"

// TelegramConfig is where messages are sent; whose bot sends them is each person's own setting.
type TelegramConfig struct {
	ApiBaseUrl     string
	RequestTimeout time.Duration
}

func newTelegramConfig() TelegramConfig {
	return TelegramConfig{
		ApiBaseUrl:     stringWithDefault("TELEGRAM_API_BASE_URL", "https://api.telegram.org"),
		RequestTimeout: positiveDurationWithDefault("TELEGRAM_REQUEST_TIMEOUT_SECONDS", 10, time.Second),
	}
}

// PendingMessageConfig tunes how queued bot messages are sent; SendTimeout must outlast one Telegram request, or a slow
// send is sent twice.
type PendingMessageConfig struct {
	DispatchInterval        time.Duration
	SendTimeout             time.Duration
	MaxConcurrentDeliveries int
}

func newPendingMessageConfig(telegramRequestTimeout time.Duration) PendingMessageConfig {
	return PendingMessageConfig{
		DispatchInterval:        positiveDurationWithDefault("PENDING_MESSAGE_DISPATCH_INTERVAL_SECONDS", 2, time.Second),
		SendTimeout:             positiveDurationWithDefault("PENDING_MESSAGE_SEND_TIMEOUT_SECONDS", 120, time.Second),
		MaxConcurrentDeliveries: positiveIntWithDefault("PENDING_MESSAGE_MAX_CONCURRENT_DELIVERIES", 8),
	}.outlasting(telegramRequestTimeout)
}

// outlasting keeps a send's claim longer than one Telegram request, or a slow send would be sent again by another
// replica while still in flight.
func (p PendingMessageConfig) outlasting(telegramRequestTimeout time.Duration) PendingMessageConfig {
	if p.SendTimeout <= 2*telegramRequestTimeout {
		p.SendTimeout = 2*telegramRequestTimeout + 10*time.Second
	}

	return p
}
