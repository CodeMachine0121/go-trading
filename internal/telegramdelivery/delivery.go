package telegramdelivery

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/domainerror"
	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// Deps is what the Telegram delivery feature needs of the rest of the program.
type Deps struct {
	Deliveries ITelegramDeliveryRepository
	SecretSeal ISecretSealProxy
	Messages   IMessageDeliveryProxy

	RequiresSignIn gin.HandlerFunc
}

// Register builds the feature once and registers its routes. It returns the service, which the features that send
// messages share.
func Register(router gin.IRouter, deps Deps) *TelegramDeliveryService {
	telegramDeliveryService := NewTelegramDeliveryService(deps.Deliveries, deps.SecretSeal, deps.Messages)
	telegramDeliveryHandler := NewTelegramDeliveryHandler(NewTelegramDeliveryApplication(telegramDeliveryService))

	router.GET("/users/me/telegram-delivery",
		deps.RequiresSignIn, telegramDeliveryHandler.GetDeliverySetting)
	// PUT because each person has at most one setting, so it is idempotent.
	router.PUT("/users/me/telegram-delivery",
		deps.RequiresSignIn, telegramDeliveryHandler.SaveDeliverySetting)
	router.DELETE("/users/me/telegram-delivery",
		deps.RequiresSignIn, telegramDeliveryHandler.RemoveDeliverySetting)
	router.POST("/users/me/telegram-delivery/test-message",
		deps.RequiresSignIn, telegramDeliveryHandler.SendTestMessage)

	return telegramDeliveryService
}

type TelegramDeliveryHandler struct {
	telegramDeliveryApplication *TelegramDeliveryApplication
}

func NewTelegramDeliveryHandler(
	telegramDeliveryApplication *TelegramDeliveryApplication,
) *TelegramDeliveryHandler {
	return &TelegramDeliveryHandler{telegramDeliveryApplication: telegramDeliveryApplication}
}

// GetDeliverySetting handles GET /users/me/telegram-delivery.
// No setting answers 200 with a setting saying so, since that is the resource's ordinary state rather than a 404.
func (telegramDeliveryHandler *TelegramDeliveryHandler) GetDeliverySetting(
	ginContext *gin.Context,
) {
	telegramDeliveryDto, err := telegramDeliveryHandler.telegramDeliveryApplication.
		GetDeliverySetting(ginContext.Request.Context(), user.CurrentUserID(ginContext))
	if err != nil {
		telegramDeliveryHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, telegramDeliveryDto)
}

// SaveDeliverySetting handles PUT /users/me/telegram-delivery.
// PUT because each person has at most one setting and resending leaves the same one.
func (telegramDeliveryHandler *TelegramDeliveryHandler) SaveDeliverySetting(
	ginContext *gin.Context,
) {
	var telegramDeliveryRequest TelegramDeliveryRequest

	if bindError := ginContext.ShouldBindJSON(&telegramDeliveryRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	telegramDeliveryDto, err := telegramDeliveryHandler.telegramDeliveryApplication.
		SaveDeliverySetting(
			ginContext.Request.Context(),
			user.CurrentUserID(ginContext),
			telegramDeliveryRequest.ToTelegramDeliveryWriteDto(),
		)
	if err != nil {
		telegramDeliveryHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, telegramDeliveryDto)
}

// RemoveDeliverySetting handles DELETE /users/me/telegram-delivery.
// Answers 204 whether or not anything was removed, since the requested state holds either way.
func (telegramDeliveryHandler *TelegramDeliveryHandler) RemoveDeliverySetting(
	ginContext *gin.Context,
) {
	if err := telegramDeliveryHandler.telegramDeliveryApplication.RemoveDeliverySetting(
		ginContext.Request.Context(), user.CurrentUserID(ginContext)); err != nil {
		telegramDeliveryHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

// SendTestMessage handles POST /users/me/telegram-delivery/test-message.
// A message Telegram rejects still answers 200 with the named reason in the body, since the send was attempted; only a send that never happened fails.
func (telegramDeliveryHandler *TelegramDeliveryHandler) SendTestMessage(
	ginContext *gin.Context,
) {
	var testMessageRequest TestMessageRequest

	if bindError := ginContext.ShouldBindJSON(&testMessageRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	testMessageResultDto, err := telegramDeliveryHandler.telegramDeliveryApplication.
		SendTestMessage(
			ginContext.Request.Context(),
			user.CurrentUserID(ginContext),
			testMessageRequest.ToTestMessageDto(),
		)
	if err != nil {
		telegramDeliveryHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, testMessageResultDto)
}

// respondWithError maps only this feature's own errors.
func (telegramDeliveryHandler *TelegramDeliveryHandler) respondWithError(
	ginContext *gin.Context, err error,
) {
	if errors.Is(err, ErrTelegramDeliveryValidation) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	// 409 rather than 400: a setup step is missing, nothing the caller sent is wrong.
	if errors.Is(err, ErrTelegramDeliveryNotConfigured) {
		ginContext.JSON(http.StatusConflict, gin.H{"message": err.Error()})
		return
	}
	// A missing sealing key is a system failure; the caller's token was fine.
	if errors.Is(err, domainerror.ErrSecretSealUnavailable) {
		ginContext.JSON(http.StatusServiceUnavailable, gin.H{"message": err.Error()})
		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
}

// TelegramDeliveryRequest names no account, since the account comes from the token.
type TelegramDeliveryRequest struct {
	BotToken string `json:"botToken"`
	ChatID   string `json:"chatId"`
}

func (telegramDeliveryRequest TelegramDeliveryRequest) ToTelegramDeliveryWriteDto() TelegramDeliveryWriteDto {
	return TelegramDeliveryWriteDto(telegramDeliveryRequest)
}
