package telegramdelivery

import (
	"context"
	"errors"
)

// TelegramDeliveryUseCase is the application layer's only entry point for delivery settings; reading never unseals the token, and only deliver does.
type TelegramDeliveryUseCase struct {
	telegramDeliveryRepository ITelegramDeliveryRepository
	secretSealProxy            ISecretSealProxy
	messageDeliveryProxy       IMessageDeliveryProxy
}

func NewTelegramDeliveryUseCase(
	telegramDeliveryRepository ITelegramDeliveryRepository,
	secretSealProxy ISecretSealProxy,
	messageDeliveryProxy IMessageDeliveryProxy,
) *TelegramDeliveryUseCase {
	return &TelegramDeliveryUseCase{
		telegramDeliveryRepository: telegramDeliveryRepository,
		secretSealProxy:            secretSealProxy,
		messageDeliveryProxy:       messageDeliveryProxy,
	}
}

// GetDeliverySetting returns the user's setting, or Configured=false when none exists, without ever unsealing the token.
func (telegramDeliveryUseCase *TelegramDeliveryUseCase) GetDeliverySetting(
	executionContext context.Context, userID uint,
) (TelegramDeliveryDto, error) {
	delivery, findError := telegramDeliveryUseCase.telegramDeliveryRepository.FindOneByUser(
		executionContext, userID)
	if errors.Is(findError, ErrTelegramDeliveryNotConfigured) {
		return TelegramDeliveryDto{Configured: false}, nil
	}
	if findError != nil {
		return TelegramDeliveryDto{}, findError
	}

	return delivery.ToDto(), nil
}

// SaveDeliverySetting seals the token before upserting and refuses when sealing is unavailable rather than storing it in the clear.
func (telegramDeliveryUseCase *TelegramDeliveryUseCase) SaveDeliverySetting(
	executionContext context.Context, userID uint, writeDto TelegramDeliveryWriteDto,
) (TelegramDeliveryDto, error) {
	deliverySetting, validationError := NewTelegramDeliveryDomain(writeDto)
	if validationError != nil {
		return TelegramDeliveryDto{}, validationError
	}

	sealedBotToken, sealError := telegramDeliveryUseCase.secretSealProxy.Seal(
		deliverySetting.BotToken())
	if sealError != nil {
		return TelegramDeliveryDto{}, sealError
	}

	savedDelivery, saveError := telegramDeliveryUseCase.telegramDeliveryRepository.Upsert(
		executionContext, deliverySetting.ToEntity(userID, sealedBotToken))
	if saveError != nil {
		return TelegramDeliveryDto{}, saveError
	}

	return savedDelivery.ToDto(), nil
}

func (telegramDeliveryUseCase *TelegramDeliveryUseCase) RemoveDeliverySetting(
	executionContext context.Context, userID uint,
) error {
	return telegramDeliveryUseCase.telegramDeliveryRepository.DeleteByUser(
		executionContext, userID)
}

// SendTestMessage sends a user-typed message using only the stored setting, so a token can never enter unsealed; a refusing destination is a result, not an error.
func (telegramDeliveryUseCase *TelegramDeliveryUseCase) SendTestMessage(
	executionContext context.Context, userID uint, testMessageDto TestMessageDto,
) (TestMessageResultDto, error) {
	testMessage, validationError := NewTestMessageDomain(testMessageDto.Message)
	if validationError != nil {
		return TestMessageResultDto{}, validationError
	}

	deliveryResult, deliverError := telegramDeliveryUseCase.deliver(
		executionContext, userID, testMessage.Value())
	if deliverError != nil {
		return TestMessageResultDto{}, deliverError
	}

	return deliveryResult.FailureReason.ToDto(), nil
}

// DeliverPendingMessage sends one queued message; a person without a delivery setting comes back as ErrTelegramDeliveryNotConfigured.
func (telegramDeliveryUseCase *TelegramDeliveryUseCase) DeliverPendingMessage(
	executionContext context.Context, userID uint, message string,
) (DeliveryResultVo, error) {
	return telegramDeliveryUseCase.deliver(executionContext, userID, message)
}

// deliver is the only path that unseals a bot token, kept as one method so unsealing has exactly one caller.
func (telegramDeliveryUseCase *TelegramDeliveryUseCase) deliver(
	executionContext context.Context, userID uint, message string,
) (DeliveryResultVo, error) {
	delivery, findError := telegramDeliveryUseCase.telegramDeliveryRepository.FindOneByUser(
		executionContext, userID)
	if findError != nil {
		return DeliveryResultVo{}, findError
	}

	botToken, unsealError := telegramDeliveryUseCase.secretSealProxy.Unseal(
		delivery.SealedBotToken)
	if unsealError != nil {
		return DeliveryResultVo{}, unsealError
	}

	return telegramDeliveryUseCase.messageDeliveryProxy.Deliver(
		executionContext,
		MessageDeliveryCredentialVo{BotToken: botToken, ChatID: delivery.ChatID},
		message,
	)
}
