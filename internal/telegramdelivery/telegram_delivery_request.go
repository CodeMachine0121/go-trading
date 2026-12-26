package telegramdelivery

// TelegramDeliveryRequest names no account, since the account comes from the token.
type TelegramDeliveryRequest struct {
	BotToken string `json:"botToken"`
	ChatID   string `json:"chatId"`
}

func (telegramDeliveryRequest TelegramDeliveryRequest) ToTelegramDeliveryWriteDto() TelegramDeliveryWriteDto {
	return TelegramDeliveryWriteDto(telegramDeliveryRequest)
}
