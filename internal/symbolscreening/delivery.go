package symbolscreening

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

// Deps is what the symbol screening feature needs of the rest of the program.
type Deps struct {
	// Profiles is built before the features: a strategy script asks it which profiles still use it.
	Profiles *SymbolScreeningProfileService

	Runs                   ISymbolScreeningRunRepository
	Candidates             ISymbolScreeningCandidateRepository
	KCandles               ISymbolScreeningKCandleRepository
	FundingRateSettlements ISymbolScreeningFundingRateSettlementRepository
	Transactions           ITransactionRepository

	ContractMarketData             contractkcandle.IContractMarketDataProxy
	ContractSymbolLookup           tradingsymbol.IContractSymbolLookupProxy
	ContractFundingRates           contractmarketdata.IContractFundingRateProxy
	ContractMaintenanceMarginTiers contractmarketdata.IContractMaintenanceMarginTierProxy
	ContractBacktests              *backtest.ContractBacktestService

	Now   func() time.Time
	Sleep func(time.Duration)
	// ReplicaName marks the runs this replica screens.
	ReplicaName             string
	MaximumCandidatesPerRun int
	// TimeAllowance bounds one run.
	TimeAllowance         time.Duration
	DefaultWarmupBarCount int
	RunRetention          time.Duration
	MarketDataRetention   time.Duration

	RequiresAdministrator gin.HandlerFunc
}

// Feature is what the symbol screening feature offers to the others.
type Feature struct {
	Application *SymbolScreeningApplication
	// RunService is the one the application uses: what a vanished replica left running is failed through it.
	RunService *SymbolScreeningRunService
}

// Register builds the feature once and registers its routes.
func Register(router gin.IRouter, deps Deps) Feature {
	marketDataService := NewSymbolScreeningMarketDataService(
		deps.KCandles,
		deps.FundingRateSettlements,
		deps.ContractMarketData,
		deps.ContractSymbolLookup,
		deps.ContractFundingRates,
		deps.ContractMaintenanceMarginTiers,
		deps.Now,
	)
	runService := NewSymbolScreeningRunService(
		deps.Runs,
		deps.Candidates,
		deps.Transactions,
		deps.Now,
		deps.Sleep,
		marketDataService,
		deps.ContractBacktests,
		deps.ReplicaName,
		deps.MaximumCandidatesPerRun,
		deps.TimeAllowance,
		deps.DefaultWarmupBarCount,
	)
	feature := Feature{
		Application: NewSymbolScreeningApplication(
			deps.Profiles, runService, marketDataService, deps.RunRetention, deps.MarketDataRetention),
		RunService: runService,
	}

	screeningHandler := NewSymbolScreeningHandler(feature.Application)
	router.GET("/symbol-screening-profiles", deps.RequiresAdministrator, screeningHandler.ListProfiles)
	router.POST("/symbol-screening-profiles", deps.RequiresAdministrator, screeningHandler.CreateProfile)
	router.GET("/symbol-screening-profiles/:id", deps.RequiresAdministrator, screeningHandler.GetProfile)
	router.PUT("/symbol-screening-profiles/:id", deps.RequiresAdministrator, screeningHandler.UpdateProfile)
	router.DELETE("/symbol-screening-profiles/:id", deps.RequiresAdministrator, screeningHandler.DeleteProfile)
	router.POST("/symbol-screening-runs", deps.RequiresAdministrator, screeningHandler.SubmitRun)
	router.GET("/symbol-screening-runs", deps.RequiresAdministrator, screeningHandler.ListRuns)
	router.GET("/symbol-screening-runs/:id", deps.RequiresAdministrator, screeningHandler.GetRun)
	router.POST("/symbol-screening-runs/:id/cancel", deps.RequiresAdministrator, screeningHandler.CancelRun)

	return feature
}

// SymbolScreeningHandler serves the administrator-only screening area: profiles and runs.
type SymbolScreeningHandler struct {
	screeningApplication *SymbolScreeningApplication
}

func NewSymbolScreeningHandler(screeningApplication *SymbolScreeningApplication) *SymbolScreeningHandler {
	return &SymbolScreeningHandler{screeningApplication: screeningApplication}
}

func (screeningHandler *SymbolScreeningHandler) ListProfiles(ginContext *gin.Context) {
	profileDtos, err := screeningHandler.screeningApplication.ListProfiles(
		ginContext.Request.Context(), user.CurrentUserID(ginContext))
	if err != nil {
		screeningHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, profileDtos)
}

func (screeningHandler *SymbolScreeningHandler) GetProfile(ginContext *gin.Context) {
	id, idIsReadable := screeningHandler.readID(ginContext)
	if !idIsReadable {
		return
	}

	profileDto, err := screeningHandler.screeningApplication.GetProfile(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	if err != nil {
		screeningHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, profileDto)
}

func (screeningHandler *SymbolScreeningHandler) CreateProfile(ginContext *gin.Context) {
	var profileRequest SymbolScreeningProfileRequest
	if bindError := ginContext.ShouldBindJSON(&profileRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "篩選設定的格式不正確"})
		return
	}

	profileDto, err := screeningHandler.screeningApplication.CreateProfile(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), profileRequest.ToWriteDto())
	if err != nil {
		screeningHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusCreated, profileDto)
}

func (screeningHandler *SymbolScreeningHandler) UpdateProfile(ginContext *gin.Context) {
	id, idIsReadable := screeningHandler.readID(ginContext)
	if !idIsReadable {
		return
	}
	var profileRequest SymbolScreeningProfileRequest
	if bindError := ginContext.ShouldBindJSON(&profileRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "篩選設定的格式不正確"})
		return
	}

	profileDto, err := screeningHandler.screeningApplication.UpdateProfile(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, profileRequest.ToWriteDto())
	if err != nil {
		screeningHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, profileDto)
}

func (screeningHandler *SymbolScreeningHandler) DeleteProfile(ginContext *gin.Context) {
	id, idIsReadable := screeningHandler.readID(ginContext)
	if !idIsReadable {
		return
	}

	if err := screeningHandler.screeningApplication.DeleteProfile(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id); err != nil {
		screeningHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

// SubmitRun answers 202 with the queued run; screening happens in the background.
func (screeningHandler *SymbolScreeningHandler) SubmitRun(ginContext *gin.Context) {
	var runRequest SymbolScreeningRunRequest
	if bindError := ginContext.ShouldBindJSON(&runRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "篩選要求的格式不正確"})
		return
	}

	runDto, err := screeningHandler.screeningApplication.SubmitRun(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), runRequest.ToSubmissionDto())
	if err != nil {
		screeningHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusAccepted, runDto)
}

func (screeningHandler *SymbolScreeningHandler) ListRuns(ginContext *gin.Context) {
	limit, _ := strconv.Atoi(ginContext.Query("limit"))

	pageDto, err := screeningHandler.screeningApplication.ListRuns(
		ginContext.Request.Context(), user.CurrentUserID(ginContext),
		SymbolScreeningRunListQueryDto{Status: ginContext.Query("status"), Limit: limit})
	if err != nil {
		screeningHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, pageDto)
}

func (screeningHandler *SymbolScreeningHandler) GetRun(ginContext *gin.Context) {
	id, idIsReadable := screeningHandler.readID(ginContext)
	if !idIsReadable {
		return
	}
	waitSeconds, _ := strconv.Atoi(ginContext.Query("waitSeconds"))

	detailDto, err := screeningHandler.screeningApplication.GetRun(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, time.Duration(waitSeconds)*time.Second)
	if err != nil {
		screeningHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, detailDto)
}

func (screeningHandler *SymbolScreeningHandler) CancelRun(ginContext *gin.Context) {
	id, idIsReadable := screeningHandler.readID(ginContext)
	if !idIsReadable {
		return
	}

	runDto, err := screeningHandler.screeningApplication.CancelRun(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	if err != nil {
		screeningHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, runDto)
}

func (screeningHandler *SymbolScreeningHandler) readID(ginContext *gin.Context) (uint, bool) {
	id, parseError := strconv.ParseUint(ginContext.Param("id"), 10, strconv.IntSize)
	if parseError != nil || id == 0 || id > math.MaxInt64 {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "識別碼必須是正整數"})
		return 0, false
	}

	return uint(id), true
}

// respondWithError answers a missing and a foreign profile or run the same way, so identifiers cannot be probed.
func (screeningHandler *SymbolScreeningHandler) respondWithError(ginContext *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrSymbolScreeningProfileNotFound), errors.Is(err, ErrSymbolScreeningRunNotFound):
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
	case errors.Is(err, strategyscript.ErrStrategyScriptNotFound):
		ginContext.JSON(http.StatusNotFound, gin.H{"message": "找不到這支策略腳本"})
	case errors.Is(err, ErrSymbolScreeningProfileNameTaken), errors.Is(err, ErrSymbolScreeningProfileInUse),
		errors.Is(err, ErrSymbolScreeningRunAlreadyEnded):
		ginContext.JSON(http.StatusConflict, gin.H{"message": err.Error()})
	case errors.Is(err, ErrSymbolScreeningRunAlreadyActive):
		ginContext.JSON(http.StatusTooManyRequests, gin.H{"message": err.Error()})
	case errors.Is(err, ErrSymbolScreeningValidation), errors.Is(err, strategyscript.ErrStrategyScriptNotYours):
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
	default:
		ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
	}
}
