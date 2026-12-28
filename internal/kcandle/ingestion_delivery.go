package kcandle

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// KCandleBackfillRequest names only the symbol; how far back to reach is a system setting so callers cannot spend the
// source's usage allowance at will.
type KCandleBackfillRequest struct {
	Symbol string `json:"symbol"`
}

// KCandleBackfillHandler runs the start-up ingestion for a single symbol on demand.
type KCandleBackfillHandler struct {
	kCandleIngestionUseCase *KCandleIngestionUseCase
}

func NewKCandleBackfillHandler(
	kCandleIngestionUseCase *KCandleIngestionUseCase,
) *KCandleBackfillHandler {
	return &KCandleBackfillHandler{kCandleIngestionUseCase: kCandleIngestionUseCase}
}

// CatchUpSymbol handles POST /k-candles/backfill.
func (h *KCandleBackfillHandler) CatchUpSymbol(ginContext *gin.Context) {
	var backfillRequest KCandleBackfillRequest
	if err := ginContext.ShouldBindJSON(&backfillRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "請指定交易標的"})

		return
	}

	report, err := h.kCandleIngestionUseCase.CatchUpSymbol(
		ginContext.Request.Context(), backfillRequest.Symbol)
	if err != nil {
		// An unregistered symbol is the caller's to fix and must not read like an unavailable source.
		if errors.Is(err, tradingsymbol.ErrTradingSymbolNotRegistered) {
			ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})

			return
		}

		if errors.Is(err, tradingsymbol.ErrTradingSymbolNamed) {
			ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})

			return
		}

		ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})

		return
	}

	ginContext.JSON(http.StatusOK, report)
}
