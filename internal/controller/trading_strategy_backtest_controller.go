package controller

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/controller/models"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

type TradingStrategyBacktestController struct {
	tradingStrategyBacktestApplication *application.TradingStrategyBacktestApplication
}

func NewTradingStrategyBacktestController(
	tradingStrategyBacktestApplication *application.TradingStrategyBacktestApplication,
) *TradingStrategyBacktestController {
	return &TradingStrategyBacktestController{
		tradingStrategyBacktestApplication: tradingStrategyBacktestApplication,
	}
}

func (controller *TradingStrategyBacktestController) SubmitTradingStrategyBacktest(
	ginContext *gin.Context,
) {
	tradingStrategyID, idIsReadable := controller.readID(ginContext)
	if !idIsReadable {
		return
	}

	var request models.TradingStrategyBacktestRequest

	if bindError := ginContext.ShouldBindJSON(&request); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	runDto, err := controller.tradingStrategyBacktestApplication.SubmitTradingStrategyBacktest(
		ginContext.Request.Context(),
		user.CurrentUserID(ginContext),
		tradingStrategyID,
		request.ToRequestDto(),
		request.ParameterSweep.ToDto(),
		request.WalkForwardValidation.ToDto(),
		request.Portfolio.ToDto())
	if err != nil {
		controller.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusAccepted, runDto)
}

func (controller *TradingStrategyBacktestController) SubmitContractTradingStrategyBacktest(
	ginContext *gin.Context,
) {
	tradingStrategyID, idIsReadable := controller.readID(ginContext)
	if !idIsReadable {
		return
	}

	var request models.ContractTradingStrategyBacktestRequest

	if bindError := ginContext.ShouldBindJSON(&request); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	runDto, err := controller.tradingStrategyBacktestApplication.SubmitContractTradingStrategyBacktest(
		ginContext.Request.Context(),
		user.CurrentUserID(ginContext),
		tradingStrategyID,
		request.ToRequestDto(),
		request.ParameterSweep.ToDto(),
		request.WalkForwardValidation.ToDto())
	if err != nil {
		controller.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusAccepted, runDto)
}

func (controller *TradingStrategyBacktestController) readID(ginContext *gin.Context) (uint, bool) {
	id, parseError := strconv.ParseUint(ginContext.Param("id"), 10, strconv.IntSize)
	if parseError != nil || id == 0 || id > math.MaxInt64 {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "交易策略識別碼必須是正整數"})
		return 0, false
	}

	return uint(id), true
}

// respondWithError answers exactly as a single strategy script submit does, so the same refusal reads the same on both routes.
func (controller *TradingStrategyBacktestController) respondWithError(
	ginContext *gin.Context, err error,
) {
	// Missing and foreign strategies, and unreadable scripts named by a source, all answer the same 404.
	if errors.Is(err, tradingstrategy.ErrTradingStrategyNotFound) ||
		errors.Is(err, strategyscript.ErrStrategyScriptNotFound) {
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}
	if ownerActiveLimit, limitReached := domains.BacktestRunOwnerLimit(err); limitReached {
		ginContext.JSON(http.StatusTooManyRequests, gin.H{
			"message":          err.Error(),
			"ownerActiveLimit": ownerActiveLimit,
		})
		return
	}
	// The field name travels as a value so callers need not parse the message.
	if fieldName, namesField := domains.BacktestFieldName(err); namesField {
		ginContext.JSON(http.StatusBadRequest, gin.H{
			"message": err.Error(),
			"field":   fieldName,
		})
		return
	}
	if errors.Is(err, domains.ErrBacktestValidation) ||
		errors.Is(err, domains.ErrParameterSweepInvalid) ||
		errors.Is(err, domains.ErrWalkForwardValidationInvalid) ||
		errors.Is(err, strategyscript.ErrStrategyScriptNotYours) ||
		errors.Is(err, strategyscript.ErrStrategyScriptUsageNotCalculation) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
}
