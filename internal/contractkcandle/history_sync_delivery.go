package contractkcandle

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// ContractKCandleHistorySyncHandler fetches a stretch of one contract's history on demand; the operator-set ceiling is
// the contract venue's own, since venues hold different amounts of history.
type ContractKCandleHistorySyncHandler struct {
	contractKCandleIngestionUseCase *ContractKCandleIngestionUseCase
	lookbackCeilingDays             int
}

func NewContractKCandleHistorySyncHandler(
	contractKCandleIngestionUseCase *ContractKCandleIngestionUseCase,
	lookbackCeilingDays int,
) *ContractKCandleHistorySyncHandler {
	return &ContractKCandleHistorySyncHandler{
		contractKCandleIngestionUseCase: contractKCandleIngestionUseCase,
		lookbackCeilingDays:             lookbackCeilingDays,
	}
}

// StartSymbolHistorySync handles POST /contract-k-candles/history.
func (h *ContractKCandleHistorySyncHandler) StartSymbolHistorySync(
	ginContext *gin.Context,
) {
	var historySyncRequest kcandle.KCandleHistorySyncRequest
	if err := ginContext.ShouldBindJSON(&historySyncRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "請指定交易標的與回溯天數"})

		return
	}

	syncRun, err := h.contractKCandleIngestionUseCase.
		StartSymbolHistorySync(
			ginContext.Request.Context(),
			historySyncRequest.ToSyncDto(),
			h.lookbackCeilingDays)
	// Each case calls for a different caller action: shorten, register or retype, wait for the running sync, wait for a
	// free place, or retry later.
	switch {
	case errors.Is(err, kcandle.ErrKCandleHistoryLookback),
		errors.Is(err, tradingsymbol.ErrTradingSymbolNamed):
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})

		return
	case errors.Is(err, tradingsymbol.ErrTradingSymbolNotRegistered):
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})

		return
	case errors.Is(err, kcandle.ErrKCandleHistorySyncCapacityReached):
		ginContext.JSON(http.StatusTooManyRequests, gin.H{"message": err.Error()})

		return
	case errors.Is(err, kcandle.ErrKCandleHistorySyncInProgress):
		ginContext.JSON(http.StatusConflict, gin.H{"message": err.Error()})

		return
	case err != nil:
		ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})

		return
	}

	ginContext.JSON(http.StatusAccepted, syncRun)
}

// GetSymbolHistorySync handles GET /contract-k-candles/history/:id.
func (h *ContractKCandleHistorySyncHandler) GetSymbolHistorySync(
	ginContext *gin.Context,
) {
	id, err := strconv.ParseUint(ginContext.Param("id"), 10, 64)
	if err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "請指定同步輪次的編號"})

		return
	}

	syncRun, err := h.contractKCandleIngestionUseCase.
		GetSymbolHistorySync(ginContext.Request.Context(), uint(id))
	if errors.Is(err, kcandle.ErrKCandleHistorySyncRunNotFound) {
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})

		return
	}
	if err != nil {
		ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})

		return
	}

	ginContext.JSON(http.StatusOK, syncRun)
}
