package strategyscript

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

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
	return StrategyScriptWriteDto{
		ID:             id,
		OwnerID:        ownerID,
		Name:           strategyScriptRequest.Name,
		Description:    strategyScriptRequest.Description,
		Script:         strategyScriptRequest.Script,
		ResultType:     strategyScriptRequest.ResultType,
		MarketDataKind: strategyScriptRequest.MarketDataKind,
		Usage:          strategyScriptRequest.Usage,
		Parameters:     strategyScriptRequest.parameterWriteDtos(),
	}
}

// parameterWriteDtos always returns a list, empty rather than nil when no parameters are declared.
func (strategyScriptRequest StrategyScriptRequest) parameterWriteDtos() []StrategyScriptParameterWriteDto {
	parameterWriteDtos := make([]StrategyScriptParameterWriteDto, 0, len(strategyScriptRequest.Parameters))
	for _, parameterRequest := range strategyScriptRequest.Parameters {
		parameterWriteDtos = append(parameterWriteDtos, parameterRequest.ToWriteDto())
	}

	return parameterWriteDtos
}

// StrategyScriptUsageRequest is the body of a usage switch; the script comes from the path.
type StrategyScriptUsageRequest struct {
	Usage string `json:"usage"`
}

type StrategyScriptController struct {
	strategyScriptApplication *StrategyScriptApplication
}

func NewStrategyScriptController(strategyScriptApplication *StrategyScriptApplication) *StrategyScriptController {
	return &StrategyScriptController{strategyScriptApplication: strategyScriptApplication}
}

// CreateStrategyScript handles POST /strategy-scripts.
func (strategyScriptController *StrategyScriptController) CreateStrategyScript(ginContext *gin.Context) {
	var strategyScriptRequest StrategyScriptRequest

	if bindError := ginContext.ShouldBindJSON(&strategyScriptRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	strategyScriptDto, err := strategyScriptController.strategyScriptApplication.CreateStrategyScript(ginContext.Request.Context(),
		strategyScriptRequest.ToWriteDto(0, user.CurrentUserID(ginContext)))
	if err != nil {
		strategyScriptController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusCreated, strategyScriptDto)
}

// ListAvailableStrategyScripts handles GET /strategy-scripts, returning owned and adopted scripts as two lists since adopted ones carry no script.
func (strategyScriptController *StrategyScriptController) ListAvailableStrategyScripts(ginContext *gin.Context) {
	availableStrategyScriptsDto, err := strategyScriptController.strategyScriptApplication.ListAvailableStrategyScripts(
		ginContext.Request.Context(), user.CurrentUserID(ginContext))
	if err != nil {
		strategyScriptController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, availableStrategyScriptsDto)
}

// GetStrategyScript handles GET /strategy-scripts/:id for owners only; others read published scripts via the marketplace, without the script.
func (strategyScriptController *StrategyScriptController) GetStrategyScript(ginContext *gin.Context) {
	id, idIsReadable := strategyScriptController.readID(ginContext)
	if !idIsReadable {
		return
	}

	strategyScriptDto, err := strategyScriptController.strategyScriptApplication.GetStrategyScript(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	if err != nil {
		strategyScriptController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, strategyScriptDto)
}

// UpdateStrategyScript handles PUT /strategy-scripts/:id.
func (strategyScriptController *StrategyScriptController) UpdateStrategyScript(ginContext *gin.Context) {
	id, idIsReadable := strategyScriptController.readID(ginContext)
	if !idIsReadable {
		return
	}

	var strategyScriptRequest StrategyScriptRequest

	if bindError := ginContext.ShouldBindJSON(&strategyScriptRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	strategyScriptDto, err := strategyScriptController.strategyScriptApplication.UpdateStrategyScript(ginContext.Request.Context(),
		strategyScriptRequest.ToWriteDto(id, user.CurrentUserID(ginContext)))
	if err != nil {
		strategyScriptController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, strategyScriptDto)
}

// SwitchStrategyScriptUsage handles PUT /strategy-scripts/:id/usage; marketplace copies may switch too.
func (strategyScriptController *StrategyScriptController) SwitchStrategyScriptUsage(ginContext *gin.Context) {
	id, idIsReadable := strategyScriptController.readID(ginContext)
	if !idIsReadable {
		return
	}

	var usageRequest StrategyScriptUsageRequest

	if bindError := ginContext.ShouldBindJSON(&usageRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	strategyScriptDto, err := strategyScriptController.strategyScriptApplication.SwitchStrategyScriptUsage(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, usageRequest.Usage)
	if err != nil {
		strategyScriptController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, strategyScriptDto)
}

// DeleteStrategyScript handles DELETE /strategy-scripts/:id.
func (strategyScriptController *StrategyScriptController) DeleteStrategyScript(ginContext *gin.Context) {
	id, idIsReadable := strategyScriptController.readID(ginContext)
	if !idIsReadable {
		return
	}

	if err := strategyScriptController.strategyScriptApplication.DeleteStrategyScript(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id); err != nil {
		strategyScriptController.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

// readID answers a bad request itself for zero or IDs wider than the column (a wider read would wrap onto another script, an unchecked one would surface as a storage failure); false means the response was already sent.
func (strategyScriptController *StrategyScriptController) readID(ginContext *gin.Context) (uint, bool) {
	id, parseError := strconv.ParseUint(ginContext.Param("id"), 10, strconv.IntSize)
	if parseError != nil || id == 0 || id > math.MaxInt64 {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "策略腳本識別碼必須是正整數"})
		return 0, false
	}

	return uint(id), true
}

// respondWithError maps only the strategy script's own errors.
func (strategyScriptController *StrategyScriptController) respondWithError(ginContext *gin.Context, err error) {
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
