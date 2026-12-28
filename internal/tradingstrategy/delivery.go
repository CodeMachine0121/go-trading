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
	// UseCase is the one the rest of the program reads trading strategies through too.
	UseCase        *TradingStrategyUseCase
	RequiresSignIn gin.HandlerFunc
}

// Register registers the routes of the feature.
func Register(router gin.IRouter, deps Deps) {
	tradingStrategyHandler := NewTradingStrategyHandler(deps.UseCase)
	router.POST("/trading-strategies", deps.RequiresSignIn, tradingStrategyHandler.Create)
	router.GET("/trading-strategies", deps.RequiresSignIn, tradingStrategyHandler.List)
	router.GET("/trading-strategies/:id", deps.RequiresSignIn, tradingStrategyHandler.Get)
	router.PUT("/trading-strategies/:id", deps.RequiresSignIn, tradingStrategyHandler.Update)
	router.DELETE("/trading-strategies/:id", deps.RequiresSignIn, tradingStrategyHandler.Delete)
}

// TradingStrategyRequest serves create and full rewrite; the ID and owner never come from the body, and it holds rules
// only, no bot settings.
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

// TradingStrategySignalSourceRequest is one script a strategy listens to, under the label its condition uses.
type TradingStrategySignalSourceRequest struct {
	Label               string                             `json:"label"`
	StrategyScriptID    uint                               `json:"strategyScriptId"`
	AggregationInterval string                             `json:"aggregationInterval"`
	ParameterValues     []StrategyBotParameterValueRequest `json:"parameterValues"`
}

// StrategyBotParameterValueRequest sets one input of a source's script.
type StrategyBotParameterValueRequest struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
}

// TradingStrategyConditionRequest arrives nested (a comparison or an operator-joined group), matching how conditions
// are built.
type TradingStrategyConditionRequest struct {
	Operator    string                            `json:"operator"`
	Conditions  []TradingStrategyConditionRequest `json:"conditions"`
	SourceLabel string                            `json:"sourceLabel"`
	Signal      string                            `json:"signal"`
}

// ToWriteDto takes the strategy ID from the argument (zero means new); the owner is set by the application.
func (t TradingStrategyRequest) ToWriteDto(id uint) TradingStrategyWriteDto {
	signalSources := make([]TradingStrategySignalSourceWriteDto, 0, len(t.SignalSources))
	for _, signalSource := range t.SignalSources {
		signalSources = append(signalSources, signalSource.ToWriteDto())
	}

	return TradingStrategyWriteDto{
		ID:                  id,
		Name:                t.Name,
		DeclaredTradingMode: t.TradingMode,
		MarketDataKind:      t.MarketDataKind,
		SignalSources:       signalSources,
		BuyCondition:        t.BuyCondition.ToDto(),
		SellCondition:       t.SellCondition.ToDto(),
	}
}

// ToWriteDto leaves what the script declares to the use case, which reads it from the script itself.
func (t TradingStrategySignalSourceRequest) ToWriteDto() TradingStrategySignalSourceWriteDto {
	parameterValues := make([]strategyscript.StrategyScriptParameterValueDto, 0, len(t.ParameterValues))
	for _, parameterValue := range t.ParameterValues {
		parameterValues = append(parameterValues, strategyscript.StrategyScriptParameterValueDto{
			Name:  parameterValue.Name,
			Value: parameterValue.Value,
		})
	}

	return TradingStrategySignalSourceWriteDto{
		Label:               t.Label,
		StrategyScriptID:    t.StrategyScriptID,
		AggregationInterval: t.AggregationInterval,
		ParameterValues:     parameterValues,
	}
}

func (t TradingStrategyConditionRequest) ToDto() TradingStrategyConditionDto {
	conditionDtos := make(
		[]TradingStrategyConditionDto, 0, len(t.Conditions))
	for _, condition := range t.Conditions {
		conditionDtos = append(conditionDtos, condition.ToDto())
	}

	return TradingStrategyConditionDto{
		Operator:    t.Operator,
		Conditions:  conditionDtos,
		SourceLabel: t.SourceLabel,
		Signal:      t.Signal,
	}
}

// TradingStrategyHandler serves /trading-strategies; a strategy is seen by its owner only.
type TradingStrategyHandler struct {
	tradingStrategyUseCase *TradingStrategyUseCase
}

func NewTradingStrategyHandler(
	tradingStrategyUseCase *TradingStrategyUseCase,
) *TradingStrategyHandler {
	return &TradingStrategyHandler{tradingStrategyUseCase: tradingStrategyUseCase}
}

// Create handles POST /trading-strategies.
func (h *TradingStrategyHandler) Create(
	ginContext *gin.Context,
) {
	var tradingStrategyRequest TradingStrategyRequest

	if err := ginContext.ShouldBindJSON(&tradingStrategyRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	tradingStrategyDto, err := h.tradingStrategyUseCase.Create(
		ginContext.Request.Context(),
		user.CurrentUserID(ginContext),
		tradingStrategyRequest.ToWriteDto(0))
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusCreated, tradingStrategyDto)
}

// List handles GET /trading-strategies.
func (h *TradingStrategyHandler) List(
	ginContext *gin.Context,
) {
	tradingStrategyDtos, err := h.tradingStrategyUseCase.List(
		ginContext.Request.Context(), user.CurrentUserID(ginContext))
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, tradingStrategyDtos)
}

// Get handles GET /trading-strategies/:id, and serves owners only.
func (h *TradingStrategyHandler) Get(
	ginContext *gin.Context,
) {
	id, idIsReadable := h.readID(ginContext)
	if !idIsReadable {
		return
	}

	tradingStrategyDto, err := h.tradingStrategyUseCase.Get(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, tradingStrategyDto)
}

// Update handles PUT /trading-strategies/:id.
func (h *TradingStrategyHandler) Update(
	ginContext *gin.Context,
) {
	id, idIsReadable := h.readID(ginContext)
	if !idIsReadable {
		return
	}

	var tradingStrategyRequest TradingStrategyRequest

	if err := ginContext.ShouldBindJSON(&tradingStrategyRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	tradingStrategyDto, err := h.tradingStrategyUseCase.Update(
		ginContext.Request.Context(),
		user.CurrentUserID(ginContext),
		tradingStrategyRequest.ToWriteDto(id))
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, tradingStrategyDto)
}

// Delete handles DELETE /trading-strategies/:id.
func (h *TradingStrategyHandler) Delete(
	ginContext *gin.Context,
) {
	id, idIsReadable := h.readID(ginContext)
	if !idIsReadable {
		return
	}

	if err := h.tradingStrategyUseCase.Delete(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id); err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

func (h *TradingStrategyHandler) readID(
	ginContext *gin.Context,
) (uint, bool) {
	id, err := strconv.ParseUint(ginContext.Param("id"), 10, strconv.IntSize)
	if err != nil || id == 0 || id > math.MaxInt64 {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "交易策略識別碼必須是正整數"})
		return 0, false
	}

	return uint(id), true
}

// respondWithError maps a domain error onto the status code that reports it.
// An invisible strategy script answers as this feature's own not-found so its existence is not revealed; rewrites
// blocked by a running bot and deletes blocked by any bot are 409 conflicts.
func (h *TradingStrategyHandler) respondWithError(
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
