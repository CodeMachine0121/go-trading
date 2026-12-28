package backtest

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

// BacktestRunHandler serves /backtest-runs: a person's own runs, their reports and cancelling.
type BacktestRunHandler struct {
	backtestRunUseCase *BacktestRunUseCase
}

func NewBacktestRunHandler(backtestRunUseCase *BacktestRunUseCase) *BacktestRunHandler {
	return &BacktestRunHandler{backtestRunUseCase: backtestRunUseCase}
}

// List handles GET /backtest-runs; limit and the two source filters are read leniently, falling back rather than
// failing.
func (h *BacktestRunHandler) List(ginContext *gin.Context) {
	limit, _ := strconv.Atoi(ginContext.Query("limit"))
	strategyScriptID, _ := strconv.ParseUint(ginContext.Query("strategyScriptId"), 10, strconv.IntSize)
	tradingStrategyID, _ := strconv.ParseUint(ginContext.Query("tradingStrategyId"), 10, strconv.IntSize)

	pageDto, err := h.backtestRunUseCase.List(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), BacktestRunListQueryDto{
			Status:            ginContext.Query("status"),
			StrategyScriptID:  uint(strategyScriptID),
			TradingStrategyID: uint(tradingStrategyID),
			Limit:             limit,
		})
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, pageDto)
}

func (h *BacktestRunHandler) Get(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext)
	if !idIsReadable {
		return
	}
	waitSeconds, _ := strconv.Atoi(ginContext.Query("waitSeconds"))

	detailDto, err := h.backtestRunUseCase.Get(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id,
		time.Duration(waitSeconds)*time.Second)
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, detailDto)
}

func (h *BacktestRunHandler) Cancel(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext)
	if !idIsReadable {
		return
	}

	runDto, err := h.backtestRunUseCase.Cancel(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, runDto)
}

func (h *BacktestRunHandler) readID(ginContext *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(ginContext.Param("id"), 10, strconv.IntSize)
	if err != nil || id == 0 || id > math.MaxInt64 {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "回測輪次識別碼必須是正整數"})
		return 0, false
	}

	return uint(id), true
}

// respondWithError answers a missing or foreign run the same way, so callers cannot probe which identifiers exist.
func (h *BacktestRunHandler) respondWithError(ginContext *gin.Context, err error) {
	if errors.Is(err, ErrBacktestRunNotFound) {
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, ErrBacktestRunAlreadyEnded) {
		ginContext.JSON(http.StatusConflict, gin.H{"message": err.Error()})
		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
}
