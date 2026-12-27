package contractkcandle

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// KCandleContractBackfillHandler runs the ingestion for a single perpetual contract on demand.
type KCandleContractBackfillHandler struct {
	contractKCandleIngestionUseCase *ContractKCandleIngestionUseCase
}

func NewKCandleContractBackfillHandler(
	contractKCandleIngestionUseCase *ContractKCandleIngestionUseCase,
) *KCandleContractBackfillHandler {
	return &KCandleContractBackfillHandler{
		contractKCandleIngestionUseCase: contractKCandleIngestionUseCase,
	}
}

// CatchUpSymbol handles POST /contract-k-candles/backfill.
func (kCandleContractBackfillHandler *KCandleContractBackfillHandler) CatchUpSymbol(
	ginContext *gin.Context,
) {
	var backfillRequest kcandle.KCandleBackfillRequest
	if bindError := ginContext.ShouldBindJSON(&backfillRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "請指定交易標的"})

		return
	}

	report, catchUpError := kCandleContractBackfillHandler.contractKCandleIngestionUseCase.
		CatchUpSymbol(ginContext.Request.Context(), backfillRequest.Symbol)
	if catchUpError != nil {
		// An unregistered contract is the caller's to fix and must not read like an unavailable source.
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
