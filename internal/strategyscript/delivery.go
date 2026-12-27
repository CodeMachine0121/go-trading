package strategyscript

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// Deps is what the strategy script feature needs of the rest of the program.
type Deps struct {
	// Access is the one way every script run resolves its identifier.
	Access           *StrategyScriptAccessUseCase
	StoredScripts    IStrategyScriptRepository
	PublishedScripts IPublishedStrategyScriptRepository

	// These say what still uses a script.
	StrategyBots      IStrategyBotReferenceReader
	TradingStrategies ITradingStrategyNameReader
	ScreeningProfiles ISymbolScreeningProfileNameReader

	Now            func() time.Time
	RequiresSignIn gin.HandlerFunc
}

// Feature is what the strategy script feature offers to the others.
type Feature struct {
	Application *StrategyScriptApplication
	Access      *StrategyScriptAccessUseCase
}

// Register builds the feature once and registers its routes.
func Register(router gin.IRouter, deps Deps) Feature {
	feature := Feature{
		Application: NewStrategyScriptApplication(
			NewStrategyScriptService(deps.StoredScripts), deps.StrategyBots, deps.TradingStrategies, deps.ScreeningProfiles),
		Access: deps.Access,
	}

	strategyScriptHandler := NewStrategyScriptHandler(feature.Application, feature.Access)
	router.POST("/strategy-scripts", deps.RequiresSignIn, strategyScriptHandler.CreateStrategyScript)
	router.GET("/strategy-scripts", deps.RequiresSignIn, strategyScriptHandler.ListAvailableStrategyScripts)
	router.GET("/strategy-scripts/:id", deps.RequiresSignIn, strategyScriptHandler.GetStrategyScript)
	router.PUT("/strategy-scripts/:id", deps.RequiresSignIn, strategyScriptHandler.UpdateStrategyScript)
	router.PUT("/strategy-scripts/:id/usage", deps.RequiresSignIn, strategyScriptHandler.SwitchStrategyScriptUsage)
	router.DELETE("/strategy-scripts/:id", deps.RequiresSignIn, strategyScriptHandler.DeleteStrategyScript)

	strategyScriptMarketplaceHandler := NewStrategyScriptMarketplaceHandler(NewStrategyScriptMarketplaceApplication(
		NewStrategyScriptMarketplaceService(deps.StoredScripts, deps.PublishedScripts, deps.Now)))
	router.POST("/strategy-scripts/:id/publication", deps.RequiresSignIn,
		strategyScriptMarketplaceHandler.PublishStrategyScript)
	router.DELETE("/strategy-scripts/:id/publication", deps.RequiresSignIn,
		strategyScriptMarketplaceHandler.WithdrawStrategyScript)
	router.GET("/marketplace/strategy-scripts", deps.RequiresSignIn, strategyScriptMarketplaceHandler.BrowseMarketplace)
	router.POST("/marketplace/strategy-scripts/:id/adoption", deps.RequiresSignIn,
		strategyScriptMarketplaceHandler.AdoptStrategyScript)

	return feature
}

// StrategyScriptRequest serves both save and full rewrite; the ID comes from the path, and candle interval and count belong to a calculation, not the script.
type StrategyScriptRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Script      string `json:"script"`
	ResultType  string `json:"resultType"`
	// MarketDataKind is kCandle (default on create) or contractKCandle; omitted on rewrite keeps the existing kind.
	MarketDataKind string `json:"marketDataKind"`
	// Usage is chart or calculation (default on create); a rewrite must leave it out, since usage is switched on its own.
	Usage      string                           `json:"usage"`
	Parameters []StrategyScriptParameterRequest `json:"parameters"`
}

// ToWriteDto takes the ID (zero means new) and the owner from the arguments, since the owner must come from the token, never the body.
func (strategyScriptRequest StrategyScriptRequest) ToWriteDto(id uint, ownerID uint) StrategyScriptWriteDto {
	// A list even when no parameter is declared.
	parameterWriteDtos := make([]StrategyScriptParameterWriteDto, 0, len(strategyScriptRequest.Parameters))
	for _, parameterRequest := range strategyScriptRequest.Parameters {
		parameterWriteDtos = append(parameterWriteDtos, parameterRequest.ToWriteDto())
	}

	return StrategyScriptWriteDto{
		ID:             id,
		OwnerID:        ownerID,
		Name:           strategyScriptRequest.Name,
		Description:    strategyScriptRequest.Description,
		Script:         strategyScriptRequest.Script,
		ResultType:     strategyScriptRequest.ResultType,
		MarketDataKind: strategyScriptRequest.MarketDataKind,
		Usage:          strategyScriptRequest.Usage,
		Parameters:     parameterWriteDtos,
	}
}

// StrategyScriptUsageRequest is the body of a usage switch; the script comes from the path.
type StrategyScriptUsageRequest struct {
	Usage string `json:"usage"`
}

type StrategyScriptHandler struct {
	strategyScriptApplication   *StrategyScriptApplication
	strategyScriptAccessUseCase *StrategyScriptAccessUseCase
}

func NewStrategyScriptHandler(
	strategyScriptApplication *StrategyScriptApplication, strategyScriptAccessUseCase *StrategyScriptAccessUseCase,
) *StrategyScriptHandler {
	return &StrategyScriptHandler{
		strategyScriptApplication:   strategyScriptApplication,
		strategyScriptAccessUseCase: strategyScriptAccessUseCase,
	}
}

// CreateStrategyScript handles POST /strategy-scripts.
func (strategyScriptHandler *StrategyScriptHandler) CreateStrategyScript(ginContext *gin.Context) {
	var strategyScriptRequest StrategyScriptRequest

	if bindError := ginContext.ShouldBindJSON(&strategyScriptRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	strategyScriptDto, err := strategyScriptHandler.strategyScriptApplication.CreateStrategyScript(ginContext.Request.Context(),
		strategyScriptRequest.ToWriteDto(0, user.CurrentUserID(ginContext)))
	if err != nil {
		strategyScriptHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusCreated, strategyScriptDto)
}

// ListAvailableStrategyScripts handles GET /strategy-scripts, returning owned and adopted scripts as two lists since adopted ones carry no script.
func (strategyScriptHandler *StrategyScriptHandler) ListAvailableStrategyScripts(ginContext *gin.Context) {
	availableStrategyScriptsDto, err := strategyScriptHandler.strategyScriptApplication.ListAvailableStrategyScripts(
		ginContext.Request.Context(), user.CurrentUserID(ginContext))
	if err != nil {
		strategyScriptHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, availableStrategyScriptsDto)
}

// GetStrategyScript handles GET /strategy-scripts/:id for owners only; others read published scripts via the marketplace, without the script.
func (strategyScriptHandler *StrategyScriptHandler) GetStrategyScript(ginContext *gin.Context) {
	id, idIsReadable := strategyScriptHandler.readID(ginContext)
	if !idIsReadable {
		return
	}

	strategyScriptDto, err := strategyScriptHandler.strategyScriptAccessUseCase.GetStrategyScript(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	if err != nil {
		strategyScriptHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, strategyScriptDto)
}

// UpdateStrategyScript handles PUT /strategy-scripts/:id.
func (strategyScriptHandler *StrategyScriptHandler) UpdateStrategyScript(ginContext *gin.Context) {
	id, idIsReadable := strategyScriptHandler.readID(ginContext)
	if !idIsReadable {
		return
	}

	var strategyScriptRequest StrategyScriptRequest

	if bindError := ginContext.ShouldBindJSON(&strategyScriptRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	strategyScriptDto, err := strategyScriptHandler.strategyScriptApplication.UpdateStrategyScript(ginContext.Request.Context(),
		strategyScriptRequest.ToWriteDto(id, user.CurrentUserID(ginContext)))
	if err != nil {
		strategyScriptHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, strategyScriptDto)
}

// SwitchStrategyScriptUsage handles PUT /strategy-scripts/:id/usage; marketplace copies may switch too.
func (strategyScriptHandler *StrategyScriptHandler) SwitchStrategyScriptUsage(ginContext *gin.Context) {
	id, idIsReadable := strategyScriptHandler.readID(ginContext)
	if !idIsReadable {
		return
	}

	var usageRequest StrategyScriptUsageRequest

	if bindError := ginContext.ShouldBindJSON(&usageRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	strategyScriptDto, err := strategyScriptHandler.strategyScriptApplication.SwitchStrategyScriptUsage(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, usageRequest.Usage)
	if err != nil {
		strategyScriptHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, strategyScriptDto)
}

// DeleteStrategyScript handles DELETE /strategy-scripts/:id.
func (strategyScriptHandler *StrategyScriptHandler) DeleteStrategyScript(ginContext *gin.Context) {
	id, idIsReadable := strategyScriptHandler.readID(ginContext)
	if !idIsReadable {
		return
	}

	if err := strategyScriptHandler.strategyScriptApplication.DeleteStrategyScript(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id); err != nil {
		strategyScriptHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

// readID answers a bad request itself for zero or IDs wider than the column (a wider read would wrap onto another script, an unchecked one would surface as a storage failure); false means the response was already sent.
func (strategyScriptHandler *StrategyScriptHandler) readID(ginContext *gin.Context) (uint, bool) {
	id, parseError := strconv.ParseUint(ginContext.Param("id"), 10, strconv.IntSize)
	if parseError != nil || id == 0 || id > math.MaxInt64 {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "策略腳本識別碼必須是正整數"})
		return 0, false
	}

	return uint(id), true
}

// respondWithError maps only the strategy script's own errors.
func (strategyScriptHandler *StrategyScriptHandler) respondWithError(ginContext *gin.Context, err error) {
	if errors.Is(err, ErrStrategyScriptValidation) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	// A named reason, so a screen or plugin can point at switching usage instead of rewriting.
	if errors.Is(err, ErrStrategyScriptUsageNotRewritable) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error(), "reason": "strategyScriptUsageNotRewritable"})
		return
	}
	if errors.Is(err, ErrStrategyScriptUsageInUse) {
		ginContext.JSON(http.StatusConflict, gin.H{"message": err.Error(), "reason": "strategyScriptUsageInUse"})
		return
	}
	if errors.Is(err, ErrStrategyScriptNotFound) {
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, ErrStrategyScriptNameConflict) ||
		errors.Is(err, ErrStrategyScriptBotRunning) ||
		errors.Is(err, ErrStrategyScriptFromMarketplace) {
		ginContext.JSON(http.StatusConflict, gin.H{"message": err.Error()})
		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
}
