package backtest

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

type TradingStrategyBacktestHandler struct {
	tradingStrategyBacktestApplication *TradingStrategyBacktestApplication
}

func NewTradingStrategyBacktestHandler(
	tradingStrategyBacktestApplication *TradingStrategyBacktestApplication,
) *TradingStrategyBacktestHandler {
	return &TradingStrategyBacktestHandler{
		tradingStrategyBacktestApplication: tradingStrategyBacktestApplication,
	}
}

func (controller *TradingStrategyBacktestHandler) SubmitTradingStrategyBacktest(
	ginContext *gin.Context,
) {
	tradingStrategyID, idIsReadable := controller.readID(ginContext)
	if !idIsReadable {
		return
	}

	var request TradingStrategyBacktestRequest

	if bindError := ginContext.ShouldBindJSON(&request); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	runDto, err := controller.tradingStrategyBacktestApplication.SubmitTradingStrategyBacktest(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), request.ToSubmissionDto(tradingStrategyID))
	if err != nil {
		controller.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusAccepted, runDto)
}

func (controller *TradingStrategyBacktestHandler) SubmitContractTradingStrategyBacktest(
	ginContext *gin.Context,
) {
	tradingStrategyID, idIsReadable := controller.readID(ginContext)
	if !idIsReadable {
		return
	}

	var request ContractTradingStrategyBacktestRequest

	if bindError := ginContext.ShouldBindJSON(&request); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	runDto, err := controller.tradingStrategyBacktestApplication.SubmitContractTradingStrategyBacktest(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), request.ToSubmissionDto(tradingStrategyID))
	if err != nil {
		controller.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusAccepted, runDto)
}

func (controller *TradingStrategyBacktestHandler) readID(ginContext *gin.Context) (uint, bool) {
	id, parseError := strconv.ParseUint(ginContext.Param("id"), 10, strconv.IntSize)
	if parseError != nil || id == 0 || id > math.MaxInt64 {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "交易策略識別碼必須是正整數"})
		return 0, false
	}

	return uint(id), true
}

// respondWithError answers exactly as a single strategy script submit does, so the same refusal reads the same on both routes.
func (controller *TradingStrategyBacktestHandler) respondWithError(
	ginContext *gin.Context, err error,
) {
	// Missing and foreign strategies, and unreadable scripts named by a source, all answer the same 404.
	if errors.Is(err, tradingstrategy.ErrTradingStrategyNotFound) ||
		errors.Is(err, strategyscript.ErrStrategyScriptNotFound) {
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}
	if ownerActiveLimit, limitReached := BacktestRunOwnerLimit(err); limitReached {
		ginContext.JSON(http.StatusTooManyRequests, gin.H{
			"message":          err.Error(),
			"ownerActiveLimit": ownerActiveLimit,
		})
		return
	}
	// The field name travels as a value so callers need not parse the message.
	if fieldName, namesField := BacktestFieldName(err); namesField {
		ginContext.JSON(http.StatusBadRequest, gin.H{
			"message": err.Error(),
			"field":   fieldName,
		})
		return
	}
	if errors.Is(err, ErrBacktestValidation) ||
		errors.Is(err, ErrParameterSweepInvalid) ||
		errors.Is(err, ErrWalkForwardValidationInvalid) ||
		errors.Is(err, strategyscript.ErrStrategyScriptNotYours) ||
		errors.Is(err, strategyscript.ErrStrategyScriptUsageNotCalculation) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
}

// ContractTradingStrategyBacktestRequest takes the strategy from the path; its sources, conditions and trading mode come from the strategy itself.
type ContractTradingStrategyBacktestRequest struct {
	Symbol               string                              `json:"symbol"`
	StartTime            time.Time                           `json:"startTime"`
	EndTime              time.Time                           `json:"endTime"`
	InitialCapital       submitteddecimal.SubmittedDecimalVo `json:"initialCapital"`
	PositionSizingMode   string                              `json:"positionSizingMode"`
	PositionSizingValue  submitteddecimal.SubmittedDecimalVo `json:"positionSizingValue"`
	StopLossPercentage   submitteddecimal.SubmittedDecimalVo `json:"stopLossPercentage"`
	TakeProfitPercentage submitteddecimal.SubmittedDecimalVo `json:"takeProfitPercentage"`
	EntryCostPercentage  submitteddecimal.SubmittedDecimalVo `json:"entryCostPercentage"`
	ExitCostPercentage   submitteddecimal.SubmittedDecimalVo `json:"exitCostPercentage"`
	// FillTiming is close (default, the signalling bar's close) or nextOpen (the next bar's open).
	FillTiming string `json:"fillTiming"`
	// ValidationStartTime, when given, splits the replay into in-sample and validation parts, each starting from the initial capital.
	ValidationStartTime time.Time                           `json:"validationStartTime"`
	Leverage            submitteddecimal.SubmittedDecimalVo `json:"leverage"`
	SlippagePercentage  submitteddecimal.SubmittedDecimalVo `json:"slippagePercentage"`
	// TradingMode is longShort (blank), longOnly or shortOnly: the directions this replay faces.
	TradingMode string `json:"tradingMode"`
	// MaintenanceMarginRate is carried only to be refused: the symbol's ladder says it.
	MaintenanceMarginRate submitteddecimal.SubmittedDecimalVo `json:"maintenanceMarginRate"`
	// ParameterSweep, when given, replays this request once per combination of its axes.
	ParameterSweep *ParameterSweepRequest `json:"parameterSweep"`
	// WalkForwardValidation, when given with a sweep, rolls that sweep through windows instead of running it once.
	WalkForwardValidation *WalkForwardValidationRequest `json:"walkForwardValidation"`
	BacktestExecutionRequest
}

func (request ContractTradingStrategyBacktestRequest) ToSubmissionDto(
	tradingStrategyID uint,
) ContractTradingStrategyBacktestSubmissionDto {
	return ContractTradingStrategyBacktestSubmissionDto{
		TradingStrategyID:     tradingStrategyID,
		Request:               request.ToRequestDto(),
		ParameterSweep:        request.ParameterSweep.ToDto(),
		WalkForwardValidation: request.WalkForwardValidation.ToDto(),
	}
}

func (request ContractTradingStrategyBacktestRequest) ToRequestDto() ContractTradingStrategyBacktestRequestDto {
	return ContractTradingStrategyBacktestRequestDto{
		Symbol:                request.Symbol,
		StartTime:             request.StartTime,
		EndTime:               request.EndTime,
		InitialCapital:        request.InitialCapital.ToDecimal(),
		PositionSizingMode:    request.PositionSizingMode,
		PositionSizingValue:   request.PositionSizingValue.ToDecimal(),
		StopLossPercentage:    request.StopLossPercentage.ToDecimal(),
		TakeProfitPercentage:  request.TakeProfitPercentage.ToDecimal(),
		EntryCostPercentage:   request.EntryCostPercentage.ToDecimal(),
		ExitCostPercentage:    request.ExitCostPercentage.ToDecimal(),
		FillTiming:            request.FillTiming,
		ValidationStartTime:   request.ValidationStartTime,
		Leverage:              request.Leverage.ToDecimal(),
		SlippagePercentage:    request.SlippagePercentage.ToDecimal(),
		TradingMode:           request.TradingMode,
		MaintenanceMarginRate: request.MaintenanceMarginRate.ToDecimal(),
		Execution:             request.ToExecutionDto(),
		Portfolio:             request.Portfolio.ToDto(),
	}
}

// TradingStrategyBacktestRequest takes the strategy from the path and carries no interval or script, since the strategy already defines both.
type TradingStrategyBacktestRequest struct {
	Symbol string `json:"symbol"`
	// Carried only to be refused; an undeclared field would be silently dropped and yield a spot report.
	TradingMode    string                              `json:"tradingMode"`
	StartTime      time.Time                           `json:"startTime"`
	EndTime        time.Time                           `json:"endTime"`
	InitialCapital submitteddecimal.SubmittedDecimalVo `json:"initialCapital"`
	// Staking everything needs no PositionSizingValue.
	PositionSizingMode  string                              `json:"positionSizingMode"`
	PositionSizingValue submitteddecimal.SubmittedDecimalVo `json:"positionSizingValue"`
	// Asked for per run because the strategy has no opinion on exit distances.
	StopLossPercentage   submitteddecimal.SubmittedDecimalVo `json:"stopLossPercentage"`
	TakeProfitPercentage submitteddecimal.SubmittedDecimalVo `json:"takeProfitPercentage"`
	// Only carried to refuse borrowing: empty, zero and one mean fully paid, anything above one is refused.
	Leverage submitteddecimal.SubmittedDecimalVo `json:"leverage"`
	// Carried only to be refused; an undeclared field would be silently dropped.
	MaintenanceMarginRate submitteddecimal.SubmittedDecimalVo `json:"maintenanceMarginRate"`
	// Asked for per run because trading costs depend on the owner's broker, not the strategy.
	EntryCostPercentage submitteddecimal.SubmittedDecimalVo `json:"entryCostPercentage"`
	ExitCostPercentage  submitteddecimal.SubmittedDecimalVo `json:"exitCostPercentage"`
	// SlippagePercentage moves every fill against the trader by this many percent; empty means none.
	SlippagePercentage submitteddecimal.SubmittedDecimalVo `json:"slippagePercentage"`
	// FillTiming is close (default, the signalling bar's close) or nextOpen (the next bar's open).
	FillTiming string `json:"fillTiming"`
	// ValidationStartTime, when given, splits the replay into in-sample and validation parts, each starting from the initial capital.
	ValidationStartTime time.Time `json:"validationStartTime"`
	// ParameterSweep, when given, replays this request once per combination of its axes.
	ParameterSweep *ParameterSweepRequest `json:"parameterSweep"`
	// WalkForwardValidation, when given with a sweep, rolls that sweep through windows instead of running it once.
	WalkForwardValidation *WalkForwardValidationRequest `json:"walkForwardValidation"`
	BacktestExecutionRequest
}

// ToRequestDto omits signal sources, conditions and trading mode, which come from the strategy named by the path.
func (request TradingStrategyBacktestRequest) ToSubmissionDto(
	tradingStrategyID uint,
) TradingStrategyBacktestSubmissionDto {
	return TradingStrategyBacktestSubmissionDto{
		TradingStrategyID:     tradingStrategyID,
		Request:               request.ToRequestDto(),
		ParameterSweep:        request.ParameterSweep.ToDto(),
		WalkForwardValidation: request.WalkForwardValidation.ToDto(),
		Portfolio:             request.Portfolio.ToDto(),
	}
}

func (request TradingStrategyBacktestRequest) ToRequestDto() TradingStrategyBacktestRequestDto {
	return TradingStrategyBacktestRequestDto{
		Symbol:               request.Symbol,
		TradingMode:          request.TradingMode,
		StartTime:            request.StartTime,
		EndTime:              request.EndTime,
		InitialCapital:       request.InitialCapital.ToDecimal(),
		PositionSizingMode:   request.PositionSizingMode,
		PositionSizingValue:  request.PositionSizingValue.ToDecimal(),
		StopLossPercentage:   request.StopLossPercentage.ToDecimal(),
		TakeProfitPercentage: request.TakeProfitPercentage.ToDecimal(),

		Leverage:              request.Leverage.ToDecimal(),
		MaintenanceMarginRate: request.MaintenanceMarginRate.ToDecimal(),

		EntryCostPercentage: request.EntryCostPercentage.ToDecimal(),
		ExitCostPercentage:  request.ExitCostPercentage.ToDecimal(),
		SlippagePercentage:  request.SlippagePercentage.ToDecimal(),
		FillTiming:          request.FillTiming,
		ValidationStartTime: request.ValidationStartTime,
		Execution:           request.ToExecutionDto(),
	}
}
