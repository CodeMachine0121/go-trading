package kcandle

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// KCandleHistorySyncRequest has no interval field because only one-minute candles are stored and coarser ones are
// computed; unlike the catch-up, the caller picks how far back.
type KCandleHistorySyncRequest struct {
	Symbol string `json:"symbol"`
	// No default: a missing value arrives as zero and is refused.
	LookbackDays int `json:"lookbackDays"`
}

func (k KCandleHistorySyncRequest) ToSyncDto() KCandleHistorySyncDto {
	return KCandleHistorySyncDto(k)
}

// KCandleHistorySyncHandler fetches a caller-named stretch of one symbol's history, unlike the catch-up whose reach is
// system-set; the ceiling is an operator setting.
type KCandleHistorySyncHandler struct {
	kCandleIngestionUseCase *KCandleIngestionUseCase
	lookbackCeilingDays     int
}

func NewKCandleHistorySyncHandler(
	kCandleIngestionUseCase *KCandleIngestionUseCase,
	lookbackCeilingDays int,
) *KCandleHistorySyncHandler {
	return &KCandleHistorySyncHandler{
		kCandleIngestionUseCase: kCandleIngestionUseCase,
		lookbackCeilingDays:     lookbackCeilingDays,
	}
}

// StartSymbolHistorySync handles POST /k-candles/history.
// StartSymbolHistorySync handles POST /k-candles/history and answers 202 with the run, since the fetch can take tens of
// minutes.
func (h *KCandleHistorySyncHandler) StartSymbolHistorySync(
	ginContext *gin.Context,
) {
	var historySyncRequest KCandleHistorySyncRequest
	if err := ginContext.ShouldBindJSON(&historySyncRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest,
			gin.H{"message": "請指定交易標的與回溯天數"})

		return
	}

	syncRun, err := h.kCandleIngestionUseCase.StartSymbolHistorySync(
		ginContext.Request.Context(),
		historySyncRequest.ToSyncDto(),
		h.lookbackCeilingDays)
	// Each case calls for a different caller action: shorten, register or retype, wait for the running sync, wait for a
	// free place, or retry later.
	switch {
	case errors.Is(err, ErrKCandleHistoryLookback),
		errors.Is(err, tradingsymbol.ErrTradingSymbolNamed):
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})

		return
	case errors.Is(err, tradingsymbol.ErrTradingSymbolNotRegistered):
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})

		return
	case errors.Is(err, ErrKCandleHistorySyncCapacityReached):
		ginContext.JSON(http.StatusTooManyRequests, gin.H{"message": err.Error()})

		return
	case errors.Is(err, ErrKCandleHistorySyncInProgress):
		ginContext.JSON(http.StatusConflict, gin.H{"message": err.Error()})

		return
	case err != nil:
		ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})

		return
	}

	ginContext.JSON(http.StatusAccepted, syncRun)
}

// GetSymbolHistorySync handles GET /k-candles/history/:id.
func (h *KCandleHistorySyncHandler) GetSymbolHistorySync(
	ginContext *gin.Context,
) {
	id, err := strconv.ParseUint(ginContext.Param("id"), 10, 64)
	if err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "請指定同步輪次的編號"})

		return
	}

	syncRun, err := h.kCandleIngestionUseCase.GetSymbolHistorySync(
		ginContext.Request.Context(), uint(id))
	if errors.Is(err, ErrKCandleHistorySyncRunNotFound) {
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})

		return
	}
	if err != nil {
		ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})

		return
	}

	ginContext.JSON(http.StatusOK, syncRun)
}
