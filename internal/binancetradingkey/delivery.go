package binancetradingkey

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// Deps is what the Binance trading key feature needs of the rest of the program.
type Deps struct {
	TradingKeys   IBinanceTradingKeyRepository
	SecretSeal    ISecretSealProxy
	Verifications ITradingKeyVerificationProxy

	RequiresSignIn    gin.HandlerFunc
	RequiresWebSignIn gin.HandlerFunc
}

// Register builds the feature once and registers its routes. It returns the service, which the strategy bots share.
func Register(router gin.IRouter, deps Deps) *BinanceTradingKeyUseCase {
	binanceTradingKeyUseCase := NewBinanceTradingKeyUseCase(deps.TradingKeys, deps.SecretSeal, deps.Verifications)
	binanceTradingKeyHandler := NewBinanceTradingKeyHandler(binanceTradingKeyUseCase)

	// Only the user in the browser may see the key tail or change anything: a trading key must never pass through an AI
	// conversation.
	router.GET("/users/me/binance-trading-key",
		deps.RequiresWebSignIn, binanceTradingKeyHandler.Get)
	router.GET("/users/me/binance-trading-key/status",
		deps.RequiresSignIn, binanceTradingKeyHandler.GetStatus)
	router.PUT("/users/me/binance-trading-key",
		deps.RequiresWebSignIn, binanceTradingKeyHandler.Save)
	router.DELETE("/users/me/binance-trading-key",
		deps.RequiresWebSignIn, binanceTradingKeyHandler.Remove)

	return binanceTradingKeyUseCase
}

// BinanceTradingKeyHandler serves /users/me/binance-trading-key; no answer ever carries a key.
type BinanceTradingKeyHandler struct {
	binanceTradingKeyUseCase *BinanceTradingKeyUseCase
}

func NewBinanceTradingKeyHandler(
	binanceTradingKeyUseCase *BinanceTradingKeyUseCase,
) *BinanceTradingKeyHandler {
	return &BinanceTradingKeyHandler{binanceTradingKeyUseCase: binanceTradingKeyUseCase}
}

// Get handles GET /users/me/binance-trading-key; no key answers 200 saying so, since that is the resource's ordinary
// state.
func (h *BinanceTradingKeyHandler) Get(ginContext *gin.Context) {
	binanceTradingKeyDto, err := h.binanceTradingKeyUseCase.Get(
		ginContext.Request.Context(), user.CurrentUserID(ginContext))
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, binanceTradingKeyDto)
}

// GetStatus handles GET /users/me/binance-trading-key/status, the one view a connector may read.
func (h *BinanceTradingKeyHandler) GetStatus(ginContext *gin.Context) {
	statusDto, err := h.binanceTradingKeyUseCase.GetStatus(
		ginContext.Request.Context(), user.CurrentUserID(ginContext))
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, statusDto)
}

// Save handles PUT /users/me/binance-trading-key; PUT because each person has at most one key.
func (h *BinanceTradingKeyHandler) Save(ginContext *gin.Context) {
	var binanceTradingKeyRequest BinanceTradingKeyRequest

	if err := ginContext.ShouldBindJSON(&binanceTradingKeyRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	binanceTradingKeyDto, err := h.binanceTradingKeyUseCase.Save(
		ginContext.Request.Context(),
		user.CurrentUserID(ginContext),
		binanceTradingKeyRequest.ToBinanceTradingKeyWriteDto())
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, binanceTradingKeyDto)
}

// Remove handles DELETE /users/me/binance-trading-key; 204 whether or not a key existed, since the requested state
// holds either way.
func (h *BinanceTradingKeyHandler) Remove(ginContext *gin.Context) {
	if err := h.binanceTradingKeyUseCase.Remove(
		ginContext.Request.Context(), user.CurrentUserID(ginContext)); err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

// respondWithError names Binance's refusal in failureReason so callers branch on a value, not on wording.
func (h *BinanceTradingKeyHandler) respondWithError(
	ginContext *gin.Context, err error,
) {
	if errors.Is(err, ErrBinanceTradingKeyValidation) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, ErrBinanceTradingKeySealUnavailable) {
		ginContext.JSON(http.StatusServiceUnavailable, gin.H{"message": err.Error()})
		return
	}

	verificationError, isVerificationError := errors.AsType[BinanceTradingKeyVerificationError](err)
	if isVerificationError {
		statusCode := http.StatusUnprocessableEntity
		switch verificationError.Reason {
		case TradingKeyVerificationFailureUnreachable:
			statusCode = http.StatusBadGateway
		case TradingKeyVerificationFailureTimedOut:
			statusCode = http.StatusGatewayTimeout
		}

		ginContext.JSON(statusCode, gin.H{
			"message":       verificationError.Error(),
			"failureReason": string(verificationError.Reason),
		})
		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
}

// BinanceTradingKeyRequest names no account, since the account comes from the sign-in.
type BinanceTradingKeyRequest struct {
	ApiKey    string `json:"apiKey"`
	SecretKey string `json:"secretKey"`
}

func (b BinanceTradingKeyRequest) ToBinanceTradingKeyWriteDto() BinanceTradingKeyWriteDto {
	return BinanceTradingKeyWriteDto(b)
}
