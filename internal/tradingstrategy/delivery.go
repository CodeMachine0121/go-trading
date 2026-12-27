package tradingstrategy

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// Deps is what the trading strategy feature needs of the rest of the program.
type Deps struct {
	// Strategies is the one service the rest of the program reads trading strategies through too.
	Strategies *TradingStrategyService
	// Scripts resolves the strategy script each signal source names.
	Scripts *strategyscript.StrategyScriptAccessUseCase
	// StrategyBots says which bots still follow a trading strategy.
	StrategyBots   IStrategyBotReferenceReader
	RequiresSignIn gin.HandlerFunc
}

// Feature is what the trading strategy feature offers to the others.
type Feature struct {
	Application *TradingStrategyApplication
	Service     *TradingStrategyService
}

// Register builds the feature once and registers its routes.
func Register(router gin.IRouter, deps Deps) Feature {
	feature := Feature{
		Application: NewTradingStrategyApplication(deps.Strategies, deps.Scripts, deps.StrategyBots),
		Service:     deps.Strategies,
	}

	tradingStrategyHandler := NewTradingStrategyHandler(feature.Application)
	router.POST("/trading-strategies", deps.RequiresSignIn, tradingStrategyHandler.CreateTradingStrategy)
	router.GET("/trading-strategies", deps.RequiresSignIn, tradingStrategyHandler.ListTradingStrategies)
	router.GET("/trading-strategies/:id", deps.RequiresSignIn, tradingStrategyHandler.GetTradingStrategy)
	router.PUT("/trading-strategies/:id", deps.RequiresSignIn, tradingStrategyHandler.UpdateTradingStrategy)
	router.DELETE("/trading-strategies/:id", deps.RequiresSignIn, tradingStrategyHandler.DeleteTradingStrategy)

	return feature
}

// TradingStrategyRequest serves create and full rewrite; the ID and owner never come from the body, and it holds rules only, no bot settings.
type TradingStrategyRequest struct {
	Name string `json:"name"`
	// MarketDataKind is kCandle (default) or contractKCandle, fixed at creation.
	MarketDataKind string `json:"marketDataKind"`
	// TradingMode is read only to be refused: the direction is the bot's or the replay's to say.
	TradingMode   string                               `json:"tradingMode"`
	SignalSources []TradingStrategySignalSourceRequest `json:"signalSources"`
	BuyCondition  TradingStrategyConditionRequest      `json:"buyCondition"`
	SellCondition TradingStrategyConditionRequest      `json:"sellCondition"`
}

type TradingStrategySignalSourceRequest struct {
	Label               string                             `json:"label"`
	StrategyScriptID    uint                               `json:"strategyScriptId"`
	AggregationInterval string                             `json:"aggregationInterval"`
	ParameterValues     []StrategyBotParameterValueRequest `json:"parameterValues"`
}

type StrategyBotParameterValueRequest struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
}

// TradingStrategyConditionRequest arrives nested (a comparison or an operator-joined group), matching how conditions are built.
type TradingStrategyConditionRequest struct {
	Operator    string                            `json:"operator"`
	Conditions  []TradingStrategyConditionRequest `json:"conditions"`
	SourceLabel string                            `json:"sourceLabel"`
	Signal      string                            `json:"signal"`
}

// ToWriteDto takes the strategy ID from the argument (zero means new); the owner is set by the application.
func (tradingStrategyRequest TradingStrategyRequest) ToWriteDto(id uint) TradingStrategyWriteDto {
	signalSources := make([]TradingStrategySignalSourceWriteDto, 0, len(tradingStrategyRequest.SignalSources))
	for _, signalSource := range tradingStrategyRequest.SignalSources {
		signalSources = append(signalSources, signalSource.ToWriteDto())
	}

	return TradingStrategyWriteDto{
		ID:                  id,
		Name:                tradingStrategyRequest.Name,
		DeclaredTradingMode: tradingStrategyRequest.TradingMode,
		MarketDataKind:      tradingStrategyRequest.MarketDataKind,
		SignalSources:       signalSources,
		BuyCondition:        tradingStrategyRequest.BuyCondition.ToDto(),
		SellCondition:       tradingStrategyRequest.SellCondition.ToDto(),
	}
}

// ToWriteDto leaves what the script declares to the use case, which reads it from the script itself.
func (signalSourceRequest TradingStrategySignalSourceRequest) ToWriteDto() TradingStrategySignalSourceWriteDto {
	parameterValues := make([]strategyscript.StrategyScriptParameterValueDto, 0, len(signalSourceRequest.ParameterValues))
	for _, parameterValue := range signalSourceRequest.ParameterValues {
		parameterValues = append(parameterValues, strategyscript.StrategyScriptParameterValueDto{
			Name:  parameterValue.Name,
			Value: parameterValue.Value,
		})
	}

	return TradingStrategySignalSourceWriteDto{
		Label:               signalSourceRequest.Label,
		StrategyScriptID:    signalSourceRequest.StrategyScriptID,
		AggregationInterval: signalSourceRequest.AggregationInterval,
		ParameterValues:     parameterValues,
	}
}

func (tradingStrategyConditionRequest TradingStrategyConditionRequest) ToDto() TradingStrategyConditionDto {
	conditionDtos := make(
		[]TradingStrategyConditionDto, 0, len(tradingStrategyConditionRequest.Conditions))
	for _, condition := range tradingStrategyConditionRequest.Conditions {
		conditionDtos = append(conditionDtos, condition.ToDto())
	}

	return TradingStrategyConditionDto{
		Operator:    tradingStrategyConditionRequest.Operator,
		Conditions:  conditionDtos,
		SourceLabel: tradingStrategyConditionRequest.SourceLabel,
		Signal:      tradingStrategyConditionRequest.Signal,
	}
}

type TradingStrategyHandler struct {
	tradingStrategyApplication *TradingStrategyApplication
}

func NewTradingStrategyHandler(
	tradingStrategyApplication *TradingStrategyApplication,
) *TradingStrategyHandler {
	return &TradingStrategyHandler{tradingStrategyApplication: tradingStrategyApplication}
}

// CreateTradingStrategy handles POST /trading-strategies.
func (tradingStrategyHandler *TradingStrategyHandler) CreateTradingStrategy(
	ginContext *gin.Context,
) {
	var tradingStrategyRequest TradingStrategyRequest

	if bindError := ginContext.ShouldBindJSON(&tradingStrategyRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	tradingStrategyDto, err := tradingStrategyHandler.tradingStrategyApplication.CreateTradingStrategy(
		ginContext.Request.Context(),
		user.CurrentUserID(ginContext),
		tradingStrategyRequest.ToWriteDto(0))
	if err != nil {
		tradingStrategyHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusCreated, tradingStrategyDto)
}

// ListTradingStrategies handles GET /trading-strategies.
func (tradingStrategyHandler *TradingStrategyHandler) ListTradingStrategies(
	ginContext *gin.Context,
) {
	tradingStrategyDtos, err := tradingStrategyHandler.tradingStrategyApplication.ListTradingStrategies(
		ginContext.Request.Context(), user.CurrentUserID(ginContext))
	if err != nil {
		tradingStrategyHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, tradingStrategyDtos)
}

// GetTradingStrategy handles GET /trading-strategies/:id, and serves owners only.
func (tradingStrategyHandler *TradingStrategyHandler) GetTradingStrategy(
	ginContext *gin.Context,
) {
	id, idIsReadable := tradingStrategyHandler.readID(ginContext)
	if !idIsReadable {
		return
	}

	tradingStrategyDto, err := tradingStrategyHandler.tradingStrategyApplication.GetTradingStrategy(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	if err != nil {
		tradingStrategyHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, tradingStrategyDto)
}

// UpdateTradingStrategy handles PUT /trading-strategies/:id.
func (tradingStrategyHandler *TradingStrategyHandler) UpdateTradingStrategy(
	ginContext *gin.Context,
) {
	id, idIsReadable := tradingStrategyHandler.readID(ginContext)
	if !idIsReadable {
		return
	}

	var tradingStrategyRequest TradingStrategyRequest

	if bindError := ginContext.ShouldBindJSON(&tradingStrategyRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	tradingStrategyDto, err := tradingStrategyHandler.tradingStrategyApplication.UpdateTradingStrategy(
		ginContext.Request.Context(),
		user.CurrentUserID(ginContext),
		tradingStrategyRequest.ToWriteDto(id))
	if err != nil {
		tradingStrategyHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, tradingStrategyDto)
}

// DeleteTradingStrategy handles DELETE /trading-strategies/:id.
func (tradingStrategyHandler *TradingStrategyHandler) DeleteTradingStrategy(
	ginContext *gin.Context,
) {
	id, idIsReadable := tradingStrategyHandler.readID(ginContext)
	if !idIsReadable {
		return
	}

	if err := tradingStrategyHandler.tradingStrategyApplication.DeleteTradingStrategy(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id); err != nil {
		tradingStrategyHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

func (tradingStrategyHandler *TradingStrategyHandler) readID(
	ginContext *gin.Context,
) (uint, bool) {
	id, parseError := strconv.ParseUint(ginContext.Param("id"), 10, strconv.IntSize)
	if parseError != nil || id == 0 || id > math.MaxInt64 {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "交易策略識別碼必須是正整數"})
		return 0, false
	}

	return uint(id), true
}

// respondWithError maps a domain error onto the status code that reports it.
// An invisible strategy script answers as this feature's own not-found so its existence is not revealed; rewrites blocked by a running bot and deletes blocked by any bot are 409 conflicts.
func (tradingStrategyHandler *TradingStrategyHandler) respondWithError(
	ginContext *gin.Context, err error,
) {
	if errors.Is(err, ErrTradingStrategyValidation) ||
		errors.Is(err, strategyscript.ErrStrategyScriptNotYours) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, ErrTradingStrategyNotFound) ||
		errors.Is(err, strategyscript.ErrStrategyScriptNotFound) {
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, ErrTradingStrategyNameConflict) ||
		errors.Is(err, ErrTradingStrategyBotRunning) ||
		errors.Is(err, ErrTradingStrategyInUse) {
		ginContext.JSON(http.StatusConflict, gin.H{"message": err.Error()})
		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
}
