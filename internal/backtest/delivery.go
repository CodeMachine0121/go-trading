package backtest

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// Deps is what the backtest feature needs of the rest of the program.
type Deps struct {
	// Scripts and Strategies resolve what a replay runs.
	Scripts    *strategyscript.StrategyScriptAccessUseCase
	Strategies *tradingstrategy.TradingStrategyService

	KCandles       kcandle.IKCandleRepository
	TradingSymbols ITradingSymbolReader

	ContractKCandles               contractkcandle.IKCandleContractRepository
	ContractFundingRateSettlements contractmarketdata.IContractFundingRateSettlementRepository
	ContractPositionStatistics     contractmarketdata.IContractPositionStatisticRepository
	ContractTradingSymbols         IContractTradingSymbolReader
	ContractMaintenanceMarginTiers contractmarketdata.IContractMaintenanceMarginTierRepository
	ContractOrderFlow              *contractorderflow.ContractOrderFlowUseCase

	// SpotScripts and ContractScripts run in the compartments of the background work, apart from what a person waits for.
	SpotScripts     indicator.IIndicatorScriptProxy
	ContractScripts indicator.IContractIndicatorScriptProxy

	Runs         IBacktestRunRepository
	RunResults   IBacktestRunResultRepository
	Transactions ITransactionRepository

	Now     func() time.Time
	Sleep   func(time.Duration)
	Markets market.MarketCatalogDomain
	// ReplicaName marks the runs this replica works on.
	ReplicaName string

	MaxCandleCount        int
	DefaultWarmupBarCount int
	// OnDemandTimeAllowance bounds a replay someone waits for; RunTimeAllowance bounds one in the background.
	OnDemandTimeAllowance time.Duration
	RunTimeAllowance      time.Duration
	RunWorkerCount        int
	RunOwnerActiveLimit   int
	RunRetention          time.Duration
	// RunProgressWriteEveryBars and RunStatusCheckInterval say how often a run writes how far it is, and how often it
	// looks whether it was cancelled.
	RunProgressWriteEveryBars int
	RunStatusCheckInterval    time.Duration
	// ParameterSweepMaximumCellCount caps the trials of a walk-forward validation too.
	ParameterSweepMaximumCellCount int
	ParameterSweepTimeAllowance    time.Duration

	RequiresSignIn gin.HandlerFunc
}

// Feature is what the backtest feature offers to the others.
type Feature struct {
	// Runs is the one the routes use: the shutdown stops the reads that wait in it.
	Runs                    *BacktestRunApplication
	TradingStrategyBacktest *TradingStrategyBacktestApplication

	RunService          *BacktestRunService
	Service             *BacktestService
	ContractService     *ContractBacktestService
	SignalSourceService *BacktestSignalSourceService
}

// Register builds the feature once and registers its routes.
func Register(router gin.IRouter, deps Deps) Feature {
	backtestService := NewBacktestService(deps.KCandles, deps.SpotScripts, deps.Now, deps.TradingSymbols, deps.Markets,
		deps.MaxCandleCount, deps.DefaultWarmupBarCount)
	contractBacktestService := NewContractBacktestService(deps.ContractKCandles, deps.ContractFundingRateSettlements,
		deps.ContractPositionStatistics, deps.ContractTradingSymbols, deps.ContractMaintenanceMarginTiers,
		deps.ContractScripts, deps.ContractOrderFlow, deps.Now, deps.MaxCandleCount, deps.DefaultWarmupBarCount)
	parameterSweepService := NewBacktestParameterSweepService(
		backtestService, contractBacktestService, deps.ParameterSweepMaximumCellCount)
	walkForwardValidationService := NewBacktestWalkForwardValidationService(
		parameterSweepService, deps.Now, deps.ParameterSweepMaximumCellCount)
	portfolioService := NewBacktestPortfolioService(backtestService, deps.TradingSymbols, deps.Markets)
	runService := NewBacktestRunService(deps.Runs, deps.RunResults, deps.Transactions, deps.Now, deps.Sleep,
		backtestService, contractBacktestService, parameterSweepService, walkForwardValidationService, portfolioService,
		NewBacktestRunAdmissionDomain(deps.RunOwnerActiveLimit), deps.ReplicaName, deps.RunTimeAllowance,
		deps.ParameterSweepTimeAllowance, deps.RunProgressWriteEveryBars, deps.RunStatusCheckInterval)
	signalSourceService := NewBacktestSignalSourceService(deps.Scripts)
	feature := Feature{
		Runs: NewBacktestRunApplication(runService, deps.RunWorkerCount, deps.RunRetention),
		TradingStrategyBacktest: NewTradingStrategyBacktestApplication(deps.Strategies, signalSourceService,
			backtestService, contractBacktestService, runService, parameterSweepService, walkForwardValidationService,
			portfolioService, deps.OnDemandTimeAllowance),
		RunService:          runService,
		Service:             backtestService,
		ContractService:     contractBacktestService,
		SignalSourceService: signalSourceService,
	}

	backtestHandler := NewBacktestHandler(NewBacktestApplication(deps.Scripts, backtestService, contractBacktestService,
		runService, parameterSweepService, walkForwardValidationService, portfolioService))
	router.POST("/backtests", deps.RequiresSignIn, backtestHandler.SubmitBacktest)
	router.POST("/contract-backtests", deps.RequiresSignIn, backtestHandler.SubmitContractBacktest)

	backtestRunHandler := NewBacktestRunHandler(feature.Runs)
	router.GET("/backtest-runs", deps.RequiresSignIn, backtestRunHandler.ListRuns)
	router.GET("/backtest-runs/:id", deps.RequiresSignIn, backtestRunHandler.GetRun)
	router.POST("/backtest-runs/:id/cancel", deps.RequiresSignIn, backtestRunHandler.CancelRun)

	tradingStrategyBacktestHandler := NewTradingStrategyBacktestHandler(feature.TradingStrategyBacktest)
	router.POST("/trading-strategies/:id/backtests", deps.RequiresSignIn,
		tradingStrategyBacktestHandler.SubmitTradingStrategyBacktest)
	router.POST("/trading-strategies/:id/contract-backtests", deps.RequiresSignIn,
		tradingStrategyBacktestHandler.SubmitContractTradingStrategyBacktest)

	return feature
}

type BacktestHandler struct {
	backtestApplication *BacktestApplication
}

func NewBacktestHandler(backtestApplication *BacktestApplication) *BacktestHandler {
	return &BacktestHandler{backtestApplication: backtestApplication}
}

func (backtestHandler *BacktestHandler) SubmitBacktest(ginContext *gin.Context) {
	var backtestRequest BacktestRequest

	if bindError := ginContext.ShouldBindJSON(&backtestRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	runSubjectDomain, subjectError := strategyscript.NewRunSubjectDomain(
		backtestRequest.StrategyScriptID, backtestRequest.Script, "", backtestRequest.ToParameterWriteDtos())
	if subjectError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": subjectError.Error()})
		return
	}

	runDto, err := backtestHandler.backtestApplication.SubmitBacktest(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), runSubjectDomain,
		backtestRequest.ToRequestDto(), backtestRequest.ParameterSweep.ToDto(),
		backtestRequest.WalkForwardValidation.ToDto(), backtestRequest.Portfolio.ToDto())
	if err != nil {
		backtestHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusAccepted, runDto)
}

func (backtestHandler *BacktestHandler) SubmitContractBacktest(ginContext *gin.Context) {
	var contractBacktestRequest ContractBacktestRequest

	if bindError := ginContext.ShouldBindJSON(&contractBacktestRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	runSubjectDomain, subjectError := strategyscript.NewRunSubjectDomain(
		contractBacktestRequest.StrategyScriptID, contractBacktestRequest.Script, "",
		contractBacktestRequest.ToParameterWriteDtos())
	if subjectError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": subjectError.Error()})
		return
	}

	runDto, err := backtestHandler.backtestApplication.SubmitContractBacktest(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), runSubjectDomain,
		contractBacktestRequest.ToRequestDto(), contractBacktestRequest.ParameterSweep.ToDto(),
		contractBacktestRequest.WalkForwardValidation.ToDto())
	if err != nil {
		backtestHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusAccepted, runDto)
}

// respondWithError answers what can be refused before a run is queued; script failures surface later on the run itself.
func (backtestHandler *BacktestHandler) respondWithError(ginContext *gin.Context, err error) {
	// Missing, foreign and unpublished scripts all answer 404 so callers cannot probe which identifiers exist.
	if errors.Is(err, strategyscript.ErrStrategyScriptNotFound) {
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
	if fieldName, namesField := BacktestFieldName(err); namesField {
		ginContext.JSON(http.StatusBadRequest, gin.H{
			"message": err.Error(),
			"field":   fieldName,
		})
		return
	}
	if errors.Is(err, ErrBacktestValidation) || errors.Is(err, ErrParameterSweepInvalid) ||
		errors.Is(err, ErrWalkForwardValidationInvalid) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, strategyscript.ErrStrategyScriptMarketDataKindMismatch) ||
		errors.Is(err, strategyscript.ErrStrategyScriptUsageNotCalculation) ||
		errors.Is(err, strategyscript.ErrStrategyScriptValidation) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
}

// BacktestExecutionRequest is embedded in every backtest submit so all four read the same fields; contract submits bind them only to have them refused.
type BacktestExecutionRequest struct {
	// ExecutionMode is singlePosition (default) or dcaAccumulation.
	ExecutionMode string `json:"executionMode"`
	// AllowScaleIn left out is true when accumulating.
	AllowScaleIn     *bool                    `json:"allowScaleIn"`
	RecurringDeposit *RecurringDepositRequest `json:"recurringDeposit"`
	OrderSizing      *OrderSizingRequest      `json:"orderSizing"`
	// Portfolio, when given, replays this request over several symbols and reports them together.
	Portfolio *BacktestPortfolioRequest `json:"portfolio"`
}

func (request BacktestExecutionRequest) ToExecutionDto() BacktestExecutionDto {
	return BacktestExecutionDto{
		ExecutionMode:    request.ExecutionMode,
		AllowScaleIn:     request.AllowScaleIn,
		RecurringDeposit: request.RecurringDeposit.ToDto(),
		OrderSizing:      request.OrderSizing.ToDto(),
	}
}

// BacktestRequest either names a strategy script or carries an unsaved one, never both; it declares no value kind since a replay reads signals.
type BacktestRequest struct {
	StrategyScriptID uint   `json:"strategyScriptId"`
	Symbol           string `json:"symbol"`
	// Read only when no strategy script is named.
	Script              string                                          `json:"script"`
	Parameters          []strategyscript.StrategyScriptParameterRequest `json:"parameters"`
	AggregationInterval string                                          `json:"aggregationInterval"`
	StartTime           time.Time                                       `json:"startTime"`
	EndTime             time.Time                                       `json:"endTime"`
	// Used for this replay only and never written back.
	ParameterValues []strategyscript.StrategyScriptParameterValueRequest `json:"parameterValues"`
	InitialCapital  submitteddecimal.SubmittedDecimalVo                  `json:"initialCapital"`
	// Staking everything needs no PositionSizingValue.
	PositionSizingMode  string                              `json:"positionSizingMode"`
	PositionSizingValue submitteddecimal.SubmittedDecimalVo `json:"positionSizingValue"`
	// Anything other than spot is refused rather than silently treated as spot.
	TradingMode string `json:"tradingMode"`
	// Both empty means no simulated exits.
	StopLossPercentage   submitteddecimal.SubmittedDecimalVo `json:"stopLossPercentage"`
	TakeProfitPercentage submitteddecimal.SubmittedDecimalVo `json:"takeProfitPercentage"`
	// Only carried to refuse borrowing: empty, zero and one mean fully paid, anything above one is refused.
	Leverage submitteddecimal.SubmittedDecimalVo `json:"leverage"`
	// Carried only to be refused, since nothing here borrows.
	MaintenanceMarginRate submitteddecimal.SubmittedDecimalVo `json:"maintenanceMarginRate"`
	// Percentages of traded notional; both empty means free trading, and an empty exit cost equals the entry cost.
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

func (backtestRequest BacktestRequest) ToParameterWriteDtos() []strategyscript.StrategyScriptParameterWriteDto {
	parameterWriteDtos := make([]strategyscript.StrategyScriptParameterWriteDto, 0, len(backtestRequest.Parameters))
	for _, parameterRequest := range backtestRequest.Parameters {
		parameterWriteDtos = append(parameterWriteDtos, parameterRequest.ToWriteDto())
	}

	return parameterWriteDtos
}

func (backtestRequest BacktestRequest) ToRequestDto() BacktestRequestDto {
	return BacktestRequestDto{
		Symbol:               backtestRequest.Symbol,
		AggregationInterval:  backtestRequest.AggregationInterval,
		StartTime:            backtestRequest.StartTime,
		EndTime:              backtestRequest.EndTime,
		ParameterValues:      backtestRequest.parameterValueDtos(),
		InitialCapital:       backtestRequest.InitialCapital.ToDecimal(),
		PositionSizingMode:   backtestRequest.PositionSizingMode,
		PositionSizingValue:  backtestRequest.PositionSizingValue.ToDecimal(),
		TradingMode:          backtestRequest.TradingMode,
		StopLossPercentage:   backtestRequest.StopLossPercentage.ToDecimal(),
		TakeProfitPercentage: backtestRequest.TakeProfitPercentage.ToDecimal(),

		Leverage:              backtestRequest.Leverage.ToDecimal(),
		MaintenanceMarginRate: backtestRequest.MaintenanceMarginRate.ToDecimal(),

		EntryCostPercentage: backtestRequest.EntryCostPercentage.ToDecimal(),
		ExitCostPercentage:  backtestRequest.ExitCostPercentage.ToDecimal(),
		SlippagePercentage:  backtestRequest.SlippagePercentage.ToDecimal(),
		FillTiming:          backtestRequest.FillTiming,
		ValidationStartTime: backtestRequest.ValidationStartTime,
		Execution:           backtestRequest.ToExecutionDto(),
	}
}

func (backtestRequest BacktestRequest) parameterValueDtos() []strategyscript.StrategyScriptParameterValueDto {
	parameterValueDtos := make([]strategyscript.StrategyScriptParameterValueDto, 0, len(backtestRequest.ParameterValues))
	for _, valueRequest := range backtestRequest.ParameterValues {
		parameterValueDtos = append(parameterValueDtos, valueRequest.ToValueDto())
	}

	return parameterValueDtos
}
