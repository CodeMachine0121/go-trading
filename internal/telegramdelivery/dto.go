package telegramdelivery

import "time"

// TelegramDeliveryDto has no bot token field so no route can leak it; Configured false is a
// normal state, not an error.
type TelegramDeliveryDto struct {
	Configured   bool      `json:"configured"`
	ChatID       string    `json:"chatId"`
	BotTokenTail string    `json:"botTokenTail"`
	ConfiguredAt time.Time `json:"configuredAt"`
}

// TelegramDeliveryWriteDto is the only shape holding a whole bot token and is inbound only;
// the owner comes from the request's credentials.
type TelegramDeliveryWriteDto struct {
	BotToken string
	ChatID   string
}
