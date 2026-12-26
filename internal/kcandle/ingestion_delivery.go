package kcandle

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// KCandleBackfillRequest names only the symbol; how far back to reach is a system setting so callers cannot spend the source's usage allowance at will.
type KCandleBackfillRequest struct {
	Symbol string `json:"symbol"`
}

// KCandleBackfillController runs the start-up ingestion for a single symbol on demand.
type KCandleBackfillController struct {
	kCandleIngestionApplication *KCandleIngestionApplication
}

func NewKCandleBackfillController(
	kCandleIngestionApplication *KCandleIngestionApplication,
) *KCandleBackfillController {
	return &KCandleBackfillController{kCandleIngestionApplication: kCandleIngestionApplication}
}

// CatchUpSymbol handles POST /k-candles/backfill.
func (kCandleBackfillController *KCandleBackfillController) CatchUpSymbol(ginContext *gin.Context) {
	var backfillRequest KCandleBackfillRequest
	if bindError := ginContext.ShouldBindJSON(&backfillRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "請指定交易標的"})

		return
	}

	report, catchUpError := kCandleBackfillController.kCandleIngestionApplication.CatchUpSymbol(
		ginContext.Request.Context(), backfillRequest.Symbol)
	if catchUpError != nil {
		// An unregistered symbol is the caller's to fix and must not read like an unavailable source.
		if errors.Is(catchUpError, tradingsymbol.ErrTradingSymbolNotRegistered) {
			ginContext.JSON(http.StatusNotFound, gin.H{"message": catchUpError.Error()})

			return
		}

		if errors.Is(catchUpError, tradingsymbol.ErrTradingSymbolNamed) {
			ginContext.JSON(http.StatusBadRequest, gin.H{"message": catchUpError.Error()})

			return
		}

		ginContext.JSON(http.StatusBadGateway, gin.H{"message": catchUpError.Error()})

		return
	}

	ginContext.JSON(http.StatusOK, report)
}
