package indicator

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// Deps is what the indicator feature needs of the rest of the program.
type Deps struct {
	// Scripts resolves the identifier of every script run.
	Scripts        *strategyscript.StrategyScriptService
	TradingSymbols ITradingSymbolReader

	KCandles             kcandle.IKCandleRepository
	KCandleSummaryDays   kcandle.IKCandleSummaryDayRepository
	KCandleSummaryFlight *kcandle.KCandleSummaryFlight[kcandle.KCandleSummaryDay]

	ContractKCandles               contractkcandle.IKCandleContractRepository
	ContractKCandleSummaryDays     contractkcandle.IKCandleContractSummaryDayRepository
	ContractKCandleSummaryFlight   *kcandle.KCandleSummaryFlight[contractkcandle.KCandleContractSummaryDay]
	ContractFundingRateSettlements contractmarketdata.IContractFundingRateSettlementRepository
	ContractPositionStatistics     contractmarketdata.IContractPositionStatisticRepository
	ContractOrderFlow              *contractorderflow.ContractOrderFlowService

	// SpotScripts and ContractScripts run what a person waits for, in compartments kept apart from background work.
	SpotScripts     IIndicatorScriptProxy
	ContractScripts IContractIndicatorScriptProxy

	Now            func() time.Time
	Markets        market.MarketCatalogDomain
	MaxCandleCount int
	RequiresSignIn gin.HandlerFunc
}

// Feature is what the indicator feature offers to the others: the assistant calculates through it.
type Feature struct {
	Application *IndicatorCalculationApplication
}

// Register builds the feature once and registers its routes.
func Register(router gin.IRouter, deps Deps) Feature {
	feature := Feature{Application: NewIndicatorCalculationApplication(
		deps.Scripts,
		NewIndicatorCalculationService(deps.KCandles, deps.KCandleSummaryDays, deps.TradingSymbols, deps.SpotScripts,
			deps.Now, deps.Markets, deps.MaxCandleCount, deps.KCandleSummaryFlight),
		NewContractIndicatorCalculationService(deps.ContractKCandles, deps.ContractKCandleSummaryDays,
			deps.ContractFundingRateSettlements, deps.ContractPositionStatistics, deps.ContractScripts,
			deps.ContractOrderFlow, deps.Now, deps.Markets, deps.MaxCandleCount, deps.ContractKCandleSummaryFlight),
	)}

	indicatorCalculationHandler := NewIndicatorCalculationHandler(feature.Application)
	router.POST("/indicator-calculations", deps.RequiresSignIn, indicatorCalculationHandler.CalculateIndicator)
	router.POST("/contract-indicator-calculations", deps.RequiresSignIn,
		indicatorCalculationHandler.CalculateContractIndicator)

	return feature
}

// IndicatorCalculationRequest either names a strategy script (whose declared result type and parameters win) or carries an unsaved one, never both; EndTime defaults to now and AggregationInterval to one minute.
type IndicatorCalculationRequest struct {
	StrategyScriptID    uint      `json:"strategyScriptId"`
	Symbol              string    `json:"symbol"`
	AggregationInterval string    `json:"aggregationInterval"`
	StartTime           time.Time `json:"startTime"`
	EndTime             time.Time `json:"endTime"`
	// Read only when no strategy script is named.
	Script     string                                          `json:"script"`
	ResultType string                                          `json:"resultType"`
	Parameters []strategyscript.StrategyScriptParameterRequest `json:"parameters"`
	// Used for this run only and never written back to the script.
	ParameterValues []strategyscript.StrategyScriptParameterValueRequest `json:"parameterValues"`
}

func (indicatorCalculationRequest IndicatorCalculationRequest) ToParameterWriteDtos() []strategyscript.StrategyScriptParameterWriteDto {
	parameterWriteDtos := make([]strategyscript.StrategyScriptParameterWriteDto, 0, len(indicatorCalculationRequest.Parameters))
	for _, parameterRequest := range indicatorCalculationRequest.Parameters {
		parameterWriteDtos = append(parameterWriteDtos, parameterRequest.ToWriteDto())
	}

	return parameterWriteDtos
}

func (indicatorCalculationRequest IndicatorCalculationRequest) ToRequestDto() IndicatorCalculationRequestDto {
	return IndicatorCalculationRequestDto{
		Symbol:              indicatorCalculationRequest.Symbol,
		AggregationInterval: indicatorCalculationRequest.AggregationInterval,
		StartTime:           indicatorCalculationRequest.StartTime,
		EndTime:             indicatorCalculationRequest.EndTime,
		ParameterValues:     indicatorCalculationRequest.parameterValueDtos(),
	}
}

func (indicatorCalculationRequest IndicatorCalculationRequest) parameterValueDtos() []strategyscript.StrategyScriptParameterValueDto {
	parameterValueDtos := make([]strategyscript.StrategyScriptParameterValueDto, 0, len(indicatorCalculationRequest.ParameterValues))
	for _, valueRequest := range indicatorCalculationRequest.ParameterValues {
		parameterValueDtos = append(parameterValueDtos, valueRequest.ToValueDto())
	}

	return parameterValueDtos
}

type IndicatorCalculationHandler struct {
	indicatorCalculationApplication *IndicatorCalculationApplication
}

func NewIndicatorCalculationHandler(
	indicatorCalculationApplication *IndicatorCalculationApplication,
) *IndicatorCalculationHandler {
	return &IndicatorCalculationHandler{
		indicatorCalculationApplication: indicatorCalculationApplication,
	}
}

// CalculateIndicator handles POST /indicator-calculations.
func (indicatorCalculationHandler *IndicatorCalculationHandler) CalculateIndicator(
	ginContext *gin.Context,
) {
	indicatorCalculationHandler.calculate(ginContext, indicatorCalculationHandler.indicatorCalculationApplication.CalculateIndicator)
}

// CalculateContractIndicator handles POST /contract-indicator-calculations with the same body and answers as the spot route, over contract bars.
func (indicatorCalculationHandler *IndicatorCalculationHandler) CalculateContractIndicator(
	ginContext *gin.Context,
) {
	indicatorCalculationHandler.calculate(
		ginContext, indicatorCalculationHandler.indicatorCalculationApplication.CalculateContractIndicator)
}

func (indicatorCalculationHandler *IndicatorCalculationHandler) calculate(
	ginContext *gin.Context,
	runCalculation func(
		executionContext context.Context,
		viewerID uint,
		runSubjectDomain strategyscript.RunSubjectDomain,
		requestDto IndicatorCalculationRequestDto,
	) (IndicatorCalculationResultDto, error),
) {
	var indicatorCalculationRequest IndicatorCalculationRequest

	if bindError := ginContext.ShouldBindJSON(&indicatorCalculationRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	runSubjectDomain, subjectError := strategyscript.NewRunSubjectDomain(
		indicatorCalculationRequest.StrategyScriptID,
		indicatorCalculationRequest.Script,
		indicatorCalculationRequest.ResultType,
		indicatorCalculationRequest.ToParameterWriteDtos())
	if subjectError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": subjectError.Error()})
		return
	}

	resultDto, err := runCalculation(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), runSubjectDomain,
		indicatorCalculationRequest.ToRequestDto())
	if err != nil {
		indicatorCalculationHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, resultDto)
}

// respondWithError must check each specific failure before the general validation one, since they all wrap it and would otherwise lose their actionable values.
func (indicatorCalculationHandler *IndicatorCalculationHandler) respondWithError(
	ginContext *gin.Context, err error,
) {
	// Missing, foreign and unpublished scripts all answer 404 so callers cannot probe which identifiers exist.
	if errors.Is(err, strategyscript.ErrStrategyScriptNotFound) {
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, strategyscript.ErrStrategyScriptMarketDataKindMismatch) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, ErrIndicatorCalculationCandleCountExceeded) {
		ginContext.JSON(http.StatusBadRequest, gin.H{
			"message": err.Error(),
			// The stretch is blamed because shortening it (or a coarser interval) is the way out.
			"field": "startTime",
		})
		return
	}
	// No finer or coarser interval puts trading into a closed market, so this is flagged as a value to send the person to pick an open time.
	if errors.Is(err, ErrObservationWindowHoldsNoTrading) {
		ginContext.JSON(http.StatusBadRequest, gin.H{
			"message":                         err.Error(),
			"observationWindowHoldsNoTrading": true,
		})
		return
	}
	// The opposite remedy from the above (finer interval or more history); both counts travel as values so callers can act on them.
	if availableCandleCount, minimumCandleCount, isTooThin := CandleCoverageShortfall(
		err); isTooThin {
		ginContext.JSON(http.StatusBadRequest, gin.H{
			"message":              err.Error(),
			"availableCandleCount": availableCandleCount,
			"minimumCandleCount":   minimumCandleCount,
		})
		return
	}
	// Asking for too much order flow is the caller's to fix (a shorter stretch, a wider price step), not the venue's.
	if errors.Is(err, contractorderflow.ErrContractOrderFlowRefused) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, ErrIndicatorCalculationValidation) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	// An undeclared parameter is the caller's mistake; falling through would misreport it as a gateway failure.
	if parameterName, isUndeclared := UndeclaredParameterName(err); isUndeclared {
		ginContext.JSON(http.StatusBadRequest, gin.H{
			"message":       err.Error(),
			"parameterName": parameterName,
		})
		return
	}
	if errors.Is(err, ErrIndicatorScriptCompartmentsBusy) {
		ginContext.JSON(http.StatusServiceUnavailable, gin.H{
			"message":          err.Error(),
			"compartmentsBusy": true,
		})
		return
	}
	if errors.Is(err, strategyscript.ErrIndicatorScriptFailed) {
		ginContext.JSON(http.StatusUnprocessableEntity, gin.H{"message": err.Error()})
		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
}
