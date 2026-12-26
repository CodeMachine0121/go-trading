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

type BacktestRunHandler struct {
	backtestRunApplication *BacktestRunApplication
}

func NewBacktestRunHandler(backtestRunApplication *BacktestRunApplication) *BacktestRunHandler {
	return &BacktestRunHandler{backtestRunApplication: backtestRunApplication}
}

// ListRuns handles GET /backtest-runs; limit and the two source filters are read leniently, falling back rather than failing.
func (backtestRunHandler *BacktestRunHandler) ListRuns(ginContext *gin.Context) {
	limit, _ := strconv.Atoi(ginContext.Query("limit"))
	strategyScriptID, _ := strconv.ParseUint(ginContext.Query("strategyScriptId"), 10, strconv.IntSize)
	tradingStrategyID, _ := strconv.ParseUint(ginContext.Query("tradingStrategyId"), 10, strconv.IntSize)

	pageDto, err := backtestRunHandler.backtestRunApplication.ListRuns(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), BacktestRunListQueryDto{
			Status:            ginContext.Query("status"),
			StrategyScriptID:  uint(strategyScriptID),
			TradingStrategyID: uint(tradingStrategyID),
			Limit:             limit,
		})
	if err != nil {
		backtestRunHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, pageDto)
}

func (backtestRunHandler *BacktestRunHandler) GetRun(ginContext *gin.Context) {
	id, idIsReadable := backtestRunHandler.readID(ginContext)
	if !idIsReadable {
		return
	}
	waitSeconds, _ := strconv.Atoi(ginContext.Query("waitSeconds"))

	detailDto, err := backtestRunHandler.backtestRunApplication.GetRun(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id,
		time.Duration(waitSeconds)*time.Second)
	if err != nil {
		backtestRunHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, detailDto)
}

func (backtestRunHandler *BacktestRunHandler) CancelRun(ginContext *gin.Context) {
	id, idIsReadable := backtestRunHandler.readID(ginContext)
	if !idIsReadable {
		return
	}

	runDto, err := backtestRunHandler.backtestRunApplication.CancelRun(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	if err != nil {
		backtestRunHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, runDto)
}

func (backtestRunHandler *BacktestRunHandler) readID(ginContext *gin.Context) (uint, bool) {
	id, parseError := strconv.ParseUint(ginContext.Param("id"), 10, strconv.IntSize)
	if parseError != nil || id == 0 || id > math.MaxInt64 {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "回測輪次識別碼必須是正整數"})
		return 0, false
	}

	return uint(id), true
}

// respondWithError answers a missing or foreign run the same way, so callers cannot probe which identifiers exist.
func (backtestRunHandler *BacktestRunHandler) respondWithError(ginContext *gin.Context, err error) {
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
