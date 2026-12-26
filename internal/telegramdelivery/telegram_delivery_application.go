package telegramdelivery

import (
	"context"
)

type TelegramDeliveryApplication struct {
	telegramDeliveryService *TelegramDeliveryService
}

func NewTelegramDeliveryApplication(
	telegramDeliveryService *TelegramDeliveryService,
) *TelegramDeliveryApplication {
	return &TelegramDeliveryApplication{telegramDeliveryService: telegramDeliveryService}
}

func (telegramDeliveryApplication *TelegramDeliveryApplication) GetDeliverySetting(
	executionContext context.Context, userID uint,
) (TelegramDeliveryDto, error) {
	return telegramDeliveryApplication.telegramDeliveryService.GetDeliverySetting(
		executionContext, userID)
}

func (telegramDeliveryApplication *TelegramDeliveryApplication) SaveDeliverySetting(
	executionContext context.Context, userID uint, writeDto TelegramDeliveryWriteDto,
) (TelegramDeliveryDto, error) {
	return telegramDeliveryApplication.telegramDeliveryService.SaveDeliverySetting(
		executionContext, userID, writeDto)
}

func (telegramDeliveryApplication *TelegramDeliveryApplication) RemoveDeliverySetting(
	executionContext context.Context, userID uint,
) error {
	return telegramDeliveryApplication.telegramDeliveryService.RemoveDeliverySetting(
		executionContext, userID)
}

func (telegramDeliveryApplication *TelegramDeliveryApplication) SendTestMessage(
	executionContext context.Context, userID uint, testMessageDto TestMessageDto,
) (TestMessageResultDto, error) {
	return telegramDeliveryApplication.telegramDeliveryService.SendTestMessage(
		executionContext, userID, testMessageDto)
}
