package telegramdelivery

import (
	"context"
	"errors"
)

// TelegramDeliveryService is the application layer's only entry point for delivery settings; reading never unseals the token, and only deliver does.
type TelegramDeliveryService struct {
	telegramDeliveryRepository ITelegramDeliveryRepository
	botTokenSealProxy          IBotTokenSealProxy
	messageDeliveryProxy       IMessageDeliveryProxy
}

func NewTelegramDeliveryService(
	telegramDeliveryRepository ITelegramDeliveryRepository,
	botTokenSealProxy IBotTokenSealProxy,
	messageDeliveryProxy IMessageDeliveryProxy,
) *TelegramDeliveryService {
	return &TelegramDeliveryService{
		telegramDeliveryRepository: telegramDeliveryRepository,
		botTokenSealProxy:          botTokenSealProxy,
		messageDeliveryProxy:       messageDeliveryProxy,
	}
}

// GetDeliverySetting returns the user's setting, or Configured=false when none exists, without ever unsealing the token.
func (telegramDeliveryService *TelegramDeliveryService) GetDeliverySetting(
	executionContext context.Context, userID uint,
) (TelegramDeliveryDto, error) {
	delivery, findError := telegramDeliveryService.telegramDeliveryRepository.FindOneByUser(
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
func (telegramDeliveryService *TelegramDeliveryService) SaveDeliverySetting(
	executionContext context.Context, userID uint, writeDto TelegramDeliveryWriteDto,
) (TelegramDeliveryDto, error) {
	deliverySetting, validationError := NewTelegramDeliveryDomain(writeDto)
	if validationError != nil {
		return TelegramDeliveryDto{}, validationError
	}

	sealedBotToken, sealError := telegramDeliveryService.botTokenSealProxy.Seal(
		deliverySetting.BotToken())
	if sealError != nil {
		return TelegramDeliveryDto{}, sealError
	}

	savedDelivery, saveError := telegramDeliveryService.telegramDeliveryRepository.Upsert(
		executionContext, deliverySetting.ToEntity(userID, sealedBotToken))
	if saveError != nil {
		return TelegramDeliveryDto{}, saveError
	}

	return savedDelivery.ToDto(), nil
}

func (telegramDeliveryService *TelegramDeliveryService) RemoveDeliverySetting(
	executionContext context.Context, userID uint,
) error {
	return telegramDeliveryService.telegramDeliveryRepository.DeleteByUser(
		executionContext, userID)
}

// SendTestMessage sends a user-typed message using only the stored setting, so a token can never enter unsealed; a refusing destination is a result, not an error.
func (telegramDeliveryService *TelegramDeliveryService) SendTestMessage(
	executionContext context.Context, userID uint, testMessageDto TestMessageDto,
) (TestMessageResultDto, error) {
	testMessage, validationError := NewTestMessageDomain(testMessageDto.Message)
	if validationError != nil {
		return TestMessageResultDto{}, validationError
	}

	deliveryResult, deliverError := telegramDeliveryService.deliver(
		executionContext, userID, testMessage.Value())
	if deliverError != nil {
		return TestMessageResultDto{}, deliverError
	}

	return deliveryResult.FailureReason.ToDto(), nil
}

// DeliverPendingMessage sends one queued message; a person without a delivery setting comes back as ErrTelegramDeliveryNotConfigured.
func (telegramDeliveryService *TelegramDeliveryService) DeliverPendingMessage(
	executionContext context.Context, userID uint, message string,
) (DeliveryResultVo, error) {
	return telegramDeliveryService.deliver(executionContext, userID, message)
}

// deliver is the only path that unseals a bot token, kept as one method so unsealing has exactly one caller.
func (telegramDeliveryService *TelegramDeliveryService) deliver(
	executionContext context.Context, userID uint, message string,
) (DeliveryResultVo, error) {
	delivery, findError := telegramDeliveryService.telegramDeliveryRepository.FindOneByUser(
		executionContext, userID)
	if findError != nil {
		return DeliveryResultVo{}, findError
	}

	botToken, unsealError := telegramDeliveryService.botTokenSealProxy.Unseal(
		delivery.SealedBotToken)
	if unsealError != nil {
		return DeliveryResultVo{}, unsealError
	}

	return telegramDeliveryService.messageDeliveryProxy.Deliver(
		executionContext,
		MessageDeliveryCredentialVo{BotToken: botToken, ChatID: delivery.ChatID},
		message,
	)
}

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
