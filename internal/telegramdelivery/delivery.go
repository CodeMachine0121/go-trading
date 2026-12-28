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
func Register(router gin.IRouter, deps Deps) *TelegramDeliveryUseCase {
	telegramDeliveryUseCase := NewTelegramDeliveryUseCase(deps.Deliveries, deps.SecretSeal, deps.Messages)
	telegramDeliveryHandler := NewTelegramDeliveryHandler(telegramDeliveryUseCase)

	router.GET("/users/me/telegram-delivery",
		deps.RequiresSignIn, telegramDeliveryHandler.GetSetting)
	// PUT because each person has at most one setting, so it is idempotent.
	router.PUT("/users/me/telegram-delivery",
		deps.RequiresSignIn, telegramDeliveryHandler.SaveSetting)
	router.DELETE("/users/me/telegram-delivery",
		deps.RequiresSignIn, telegramDeliveryHandler.RemoveSetting)
	router.POST("/users/me/telegram-delivery/test-message",
		deps.RequiresSignIn, telegramDeliveryHandler.SendTestMessage)

	return telegramDeliveryUseCase
}

// TelegramDeliveryHandler serves /users/me/telegram-delivery; no answer ever carries the bot token.
type TelegramDeliveryHandler struct {
	telegramDeliveryUseCase *TelegramDeliveryUseCase
}

func NewTelegramDeliveryHandler(
	telegramDeliveryUseCase *TelegramDeliveryUseCase,
) *TelegramDeliveryHandler {
	return &TelegramDeliveryHandler{telegramDeliveryUseCase: telegramDeliveryUseCase}
}

// GetSetting handles GET /users/me/telegram-delivery.
// No setting answers 200 with a setting saying so, since that is the resource's ordinary state rather than a 404.
func (h *TelegramDeliveryHandler) GetSetting(
	ginContext *gin.Context,
) {
	telegramDeliveryDto, err := h.telegramDeliveryUseCase.
		GetSetting(ginContext.Request.Context(), user.CurrentUserID(ginContext))
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, telegramDeliveryDto)
}

// SaveSetting handles PUT /users/me/telegram-delivery.
// PUT because each person has at most one setting and resending leaves the same one.
func (h *TelegramDeliveryHandler) SaveSetting(
	ginContext *gin.Context,
) {
	var telegramDeliveryRequest TelegramDeliveryRequest

	if err := ginContext.ShouldBindJSON(&telegramDeliveryRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	telegramDeliveryDto, err := h.telegramDeliveryUseCase.
		SaveSetting(
			ginContext.Request.Context(),
			user.CurrentUserID(ginContext),
			telegramDeliveryRequest.ToTelegramDeliveryWriteDto(),
		)
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, telegramDeliveryDto)
}

// RemoveSetting handles DELETE /users/me/telegram-delivery.
// Answers 204 whether or not anything was removed, since the requested state holds either way.
func (h *TelegramDeliveryHandler) RemoveSetting(
	ginContext *gin.Context,
) {
	if err := h.telegramDeliveryUseCase.RemoveSetting(
		ginContext.Request.Context(), user.CurrentUserID(ginContext)); err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

// SendTestMessage handles POST /users/me/telegram-delivery/test-message.
// A message Telegram rejects still answers 200 with the named reason in the body, since the send was attempted; only a
// send that never happened fails.
func (h *TelegramDeliveryHandler) SendTestMessage(
	ginContext *gin.Context,
) {
	var testMessageRequest TestMessageRequest

	if err := ginContext.ShouldBindJSON(&testMessageRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	testMessageResultDto, err := h.telegramDeliveryUseCase.
		SendTestMessage(
			ginContext.Request.Context(),
			user.CurrentUserID(ginContext),
			testMessageRequest.ToTestMessageDto(),
		)
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, testMessageResultDto)
}

// respondWithError maps only this feature's own errors.
func (h *TelegramDeliveryHandler) respondWithError(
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

func (t TelegramDeliveryRequest) ToTelegramDeliveryWriteDto() TelegramDeliveryWriteDto {
	return TelegramDeliveryWriteDto(t)
}
