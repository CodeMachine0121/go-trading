package strategyscript

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

type StrategyScriptMarketplaceHandler struct {
	strategyScriptMarketplaceUseCase *StrategyScriptMarketplaceUseCase
}

func NewStrategyScriptMarketplaceHandler(
	strategyScriptMarketplaceUseCase *StrategyScriptMarketplaceUseCase,
) *StrategyScriptMarketplaceHandler {
	return &StrategyScriptMarketplaceHandler{strategyScriptMarketplaceUseCase: strategyScriptMarketplaceUseCase}
}

// Browse handles GET /marketplace/strategy-scripts.
func (strategyScriptMarketplaceHandler *StrategyScriptMarketplaceHandler) Browse(ginContext *gin.Context) {
	publishedStrategyScriptDtos, err := strategyScriptMarketplaceHandler.strategyScriptMarketplaceUseCase.Browse(
		ginContext.Request.Context())
	if err != nil {
		strategyScriptMarketplaceHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, publishedStrategyScriptDtos)
}

// Publish handles POST /strategy-scripts/:id/publication.
// Publishing sets a state, so repeating it is idempotent.
func (strategyScriptMarketplaceHandler *StrategyScriptMarketplaceHandler) Publish(ginContext *gin.Context) {
	id, idIsReadable := strategyScriptMarketplaceHandler.readID(ginContext)
	if !idIsReadable {
		return
	}

	if err := strategyScriptMarketplaceHandler.strategyScriptMarketplaceUseCase.Publish(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id); err != nil {
		strategyScriptMarketplaceHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

// Withdraw handles DELETE /strategy-scripts/:id/publication.
func (strategyScriptMarketplaceHandler *StrategyScriptMarketplaceHandler) Withdraw(ginContext *gin.Context) {
	id, idIsReadable := strategyScriptMarketplaceHandler.readID(ginContext)
	if !idIsReadable {
		return
	}

	if err := strategyScriptMarketplaceHandler.strategyScriptMarketplaceUseCase.Withdraw(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id); err != nil {
		strategyScriptMarketplaceHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

// Adopt handles POST /marketplace/strategy-scripts/:id/adoption.
func (strategyScriptMarketplaceHandler *StrategyScriptMarketplaceHandler) Adopt(ginContext *gin.Context) {
	id, idIsReadable := strategyScriptMarketplaceHandler.readID(ginContext)
	if !idIsReadable {
		return
	}

	if err := strategyScriptMarketplaceHandler.strategyScriptMarketplaceUseCase.Adopt(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id); err != nil {
		strategyScriptMarketplaceHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

// readID answers a bad request itself when the path ID is invalid; false means the response was already sent.
func (strategyScriptMarketplaceHandler *StrategyScriptMarketplaceHandler) readID(ginContext *gin.Context) (uint, bool) {
	id, parseError := strconv.ParseUint(ginContext.Param("id"), 10, strconv.IntSize)
	if parseError != nil || id == 0 || id > math.MaxInt64 {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "策略腳本識別碼必須是正整數"})
		return 0, false
	}

	return uint(id), true
}

// respondWithError maps a domain error onto the status code that reports it.
// Missing, foreign and unpublished scripts all arrive as one error and answer 404, so strangers cannot probe which identifiers exist.
func (strategyScriptMarketplaceHandler *StrategyScriptMarketplaceHandler) respondWithError(
	ginContext *gin.Context, err error,
) {
	if errors.Is(err, ErrStrategyScriptNotFound) {
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}
	// The copy's name is already held, or a copy is being published again.
	if errors.Is(err, ErrStrategyScriptNameConflict) ||
		errors.Is(err, ErrStrategyScriptFromMarketplace) {
		ginContext.JSON(http.StatusConflict, gin.H{"message": err.Error()})
		return
	}

	ginContext.JSON(http.StatusInternalServerError, gin.H{"message": err.Error()})
}
