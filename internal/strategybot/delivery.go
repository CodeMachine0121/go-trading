package strategybot

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// Deps is what the strategy bot feature needs of the rest of the program.
type Deps struct {
	// Access is built before the features: lower ones ask it whether a bot still uses what they keep.
	Access     *StrategyBotAccessUseCase
	Bots       IStrategyBotRepository
	RunRecords IStrategyBotRunRecordRepository
	// MessageQueue and AutoOrders take what a round says and orders, in the round's own transaction.
	MessageQueue pendingmessage.IPendingMessageRepository
	AutoOrders   autoorder.IContractAutoOrderRepository
	Transactions ITransactionRepository
	Scripts      *strategyscript.StrategyScriptAccessUseCase
	Strategies   *tradingstrategy.TradingStrategyUseCase
	// JournalLinks invites a round's reader to record the trade it suggests.
	JournalLinks IJournalLinkOfferer

	TelegramDelivery *telegramdelivery.TelegramDeliveryUseCase
	TradingKeys      *binancetradingkey.BinanceTradingKeyUseCase
	PendingMessages  *pendingmessage.PendingMessageUseCase

	TradingSymbols       indicator.ITradingSymbolReader
	KCandleUseCase       *kcandle.KCandleUseCase
	KCandles             kcandle.IKCandleRepository
	KCandleSummaryDays   kcandle.IKCandleSummaryDayRepository
	KCandleSummaryFlight *kcandle.KCandleSummaryFlight[kcandle.KCandleSummaryDay]

	ContractKCandleUseCase         *contractkcandle.ContractKCandleUseCase
	ContractKCandles               contractkcandle.IContractKCandleRepository
	ContractKCandleSummaryDays     contractkcandle.IContractKCandleSummaryDayRepository
	ContractKCandleSummaryFlight   *kcandle.KCandleSummaryFlight[contractkcandle.ContractKCandleSummaryDay]
	ContractTradingSymbols         IContractTradingSymbolReader
	ContractMaintenanceMarginTiers contractmarketdata.IContractMaintenanceMarginTierRepository
	ContractFundingRateSettlements contractmarketdata.IContractFundingRateSettlementRepository
	ContractPositionStatistics     contractmarketdata.IContractPositionStatisticRepository
	ContractOrderFlow              *contractorderflow.ContractOrderFlowUseCase

	// SpotScripts and ContractScripts run in the compartments of the bots, apart from what a person waits for.
	SpotScripts     indicator.IIndicatorScriptProxy
	ContractScripts indicator.IContractIndicatorScriptProxy

	Now            func() time.Time
	Markets        market.MarketCatalogDomain
	MaxCandleCount int
	// ReplicaName marks the rounds this replica plays.
	ReplicaName         string
	MaxConcurrentRounds int
	RoundTimeout        time.Duration
	// OrderFlowPreparationAllowance bounds how long a contract round waits for its order flow.
	OrderFlowPreparationAllowance time.Duration

	RequiresSignIn gin.HandlerFunc
	// RequiresWebSignIn refuses a connector.
	RequiresWebSignIn gin.HandlerFunc
}

// Feature is what the strategy bot feature offers to the others.
type Feature struct {
	// Rounds is the one the run-now route uses: the scan plays its rounds through it too.
	Rounds *StrategyBotRoundUseCase
}

// Register builds the feature once and registers its routes.
func Register(router gin.IRouter, deps Deps) Feature {
	feature := Feature{Rounds: NewStrategyBotRoundUseCase(
		deps.Access,
		NewStrategyBotRoundBookingUseCase(
			deps.Bots, deps.RunRecords, deps.MessageQueue, deps.AutoOrders, deps.Transactions, deps.Now),
		deps.Strategies,
		deps.Scripts,
		indicator.NewSpotIndicatorCalculationUseCase(deps.KCandles, deps.KCandleSummaryDays, deps.TradingSymbols,
			deps.SpotScripts, deps.Now, deps.Markets, deps.MaxCandleCount, deps.KCandleSummaryFlight),
		indicator.NewContractIndicatorCalculationUseCase(deps.ContractKCandles, deps.ContractKCandleSummaryDays,
			deps.ContractFundingRateSettlements, deps.ContractPositionStatistics, deps.ContractScripts,
			deps.ContractOrderFlow, deps.Now, deps.Markets, deps.MaxCandleCount, deps.ContractKCandleSummaryFlight),
		deps.KCandleUseCase,
		deps.ContractKCandleUseCase,
		deps.ContractTradingSymbols,
		deps.ContractMaintenanceMarginTiers,
		deps.ContractFundingRateSettlements,
		deps.JournalLinks,
		deps.Now,
		deps.ReplicaName,
		deps.MaxConcurrentRounds,
		deps.RoundTimeout,
		deps.OrderFlowPreparationAllowance,
	)}

	strategyBotHandler := NewStrategyBotHandler(
		NewStrategyBotUseCase(
			deps.Access, deps.Bots, deps.RunRecords, deps.ContractTradingSymbols, deps.ContractMaintenanceMarginTiers,
			deps.AutoOrders, deps.Transactions, deps.Strategies, deps.TelegramDelivery, deps.TradingKeys,
			deps.PendingMessages, deps.Now),
		feature.Rounds)
	router.POST("/strategy-bots", deps.RequiresSignIn, strategyBotHandler.Create)
	router.GET("/strategy-bots", deps.RequiresSignIn, strategyBotHandler.List)
	router.GET("/strategy-bots/:id", deps.RequiresSignIn, strategyBotHandler.Get)
	router.PUT("/strategy-bots/:id", deps.RequiresSignIn, strategyBotHandler.Update)
	router.DELETE("/strategy-bots/:id", deps.RequiresSignIn, strategyBotHandler.Delete)
	// Power is an idempotent subresource; named /power rather than /run to avoid confusion with /runs.
	router.POST("/strategy-bots/:id/power", deps.RequiresSignIn, strategyBotHandler.Start)
	router.DELETE("/strategy-bots/:id/power", deps.RequiresSignIn, strategyBotHandler.Stop)
	router.GET("/strategy-bots/:id/runs", deps.RequiresSignIn, strategyBotHandler.ListRunRecords)
	// Runs a round at once, by exactly the same path as a scheduled one.
	router.POST("/strategy-bots/:id/runs", deps.RequiresSignIn, strategyBotHandler.RunRoundNow)
	// Letting a bot use real money must be pressed by the person, never by a connector.
	router.POST("/strategy-bots/:id/auto-order", deps.RequiresWebSignIn, strategyBotHandler.EnableAutoOrder)
	router.DELETE("/strategy-bots/:id/auto-order", deps.RequiresWebSignIn, strategyBotHandler.DisableAutoOrder)

	return feature
}

// StrategyBotHandler serves /strategy-bots; a bot is seen by its owner only.
type StrategyBotHandler struct {
	strategyBotUseCase *StrategyBotUseCase
	// Used only by the run-now route, which deliberately shares the scheduled scan's path so a manual round behaves
	// exactly like an automatic one.
	strategyBotRoundUseCase *StrategyBotRoundUseCase
}

func NewStrategyBotHandler(
	strategyBotUseCase *StrategyBotUseCase,
	strategyBotRoundUseCase *StrategyBotRoundUseCase,
) *StrategyBotHandler {
	return &StrategyBotHandler{
		strategyBotUseCase:      strategyBotUseCase,
		strategyBotRoundUseCase: strategyBotRoundUseCase,
	}
}

// Create handles POST /strategy-bots.
func (h *StrategyBotHandler) Create(ginContext *gin.Context) {
	var strategyBotRequest StrategyBotRequest

	if err := ginContext.ShouldBindJSON(&strategyBotRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	strategyBotDto, err := h.strategyBotUseCase.Create(
		ginContext.Request.Context(),
		user.CurrentUserID(ginContext),
		strategyBotRequest.ToWriteDto(0))
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusCreated, strategyBotDto)
}

// List handles GET /strategy-bots, optionally filtered by the marketDataKind query.
func (h *StrategyBotHandler) List(ginContext *gin.Context) {
	strategyBotDtos, err := h.strategyBotUseCase.List(
		ginContext.Request.Context(), user.CurrentUserID(ginContext),
		ginContext.Query("marketDataKind"))
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, strategyBotDtos)
}

// Get handles GET /strategy-bots/:id, and serves owners only.
func (h *StrategyBotHandler) Get(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext)
	if !idIsReadable {
		return
	}

	strategyBotDto, err := h.strategyBotUseCase.Get(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, strategyBotDto)
}

// Update handles PUT /strategy-bots/:id.
func (h *StrategyBotHandler) Update(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext)
	if !idIsReadable {
		return
	}

	var strategyBotRequest StrategyBotRequest

	if err := ginContext.ShouldBindJSON(&strategyBotRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	strategyBotDto, err := h.strategyBotUseCase.Update(
		ginContext.Request.Context(),
		user.CurrentUserID(ginContext),
		strategyBotRequest.ToWriteDto(id))
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, strategyBotDto)
}

// Delete handles DELETE /strategy-bots/:id, running or not.
func (h *StrategyBotHandler) Delete(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext)
	if !idIsReadable {
		return
	}

	if err := h.strategyBotUseCase.Delete(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id); err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

// Start handles POST /strategy-bots/:id/power.
// Start and stop create and delete one subresource, so repeating either is harmless.
func (h *StrategyBotHandler) Start(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext)
	if !idIsReadable {
		return
	}

	strategyBotDto, err := h.strategyBotUseCase.Start(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, strategyBotDto)
}

// Stop handles DELETE /strategy-bots/:id/power.
func (h *StrategyBotHandler) Stop(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext)
	if !idIsReadable {
		return
	}

	strategyBotDto, err := h.strategyBotUseCase.Stop(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, strategyBotDto)
}

// readID answers a bad request itself for zero, unreadable or wider-than-column IDs (a wider read would wrap onto
// another bot); false means the response was already sent.
func (h *StrategyBotHandler) readID(ginContext *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(ginContext.Param("id"), 10, strconv.IntSize)
	if err != nil || id == 0 || id > math.MaxInt64 {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "機器人識別碼必須是正整數"})
		return 0, false
	}

	return uint(id), true
}

// respondWithError maps a domain error onto the status code that reports it.
// An invisible strategy script answers as this feature's own not-found, so the response never reveals whether the
// script exists.
func (h *StrategyBotHandler) respondWithError(
	ginContext *gin.Context, err error,
) {
	if errors.Is(err, ErrStrategyBotValidation) ||
		errors.Is(err, ErrStrategyBotDeliveryNotConfigured) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, ErrStrategyBotNotFound) ||
		errors.Is(err, tradingstrategy.ErrTradingStrategyNotFound) ||
		errors.Is(err, strategyscript.ErrStrategyScriptNotFound) {
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}
	// 409 with a named reason: something on the owner's side is in the way, nothing the caller sent is wrong, and the
	// front end links each reason to a different fix.
	for autoOrderRefusal, reason := range map[error]string{
		ErrStrategyBotAutoOrderKeyNotConfigured:         "binanceTradingKeyNotConfigured",
		ErrStrategyBotAutoOrderMarketNotCovered:         "tradableMarketNotCovered",
		ErrStrategyBotAutoOrderKeyChanged:               "binanceTradingKeyChanged",
		ErrStrategyBotAutoOrderEntryOutstanding:         "autoOrderEntryOutstanding",
		ErrStrategyBotWatchedSymbolHoldsPosition:        "watchedSymbolHoldsPosition",
		ErrStrategyBotWatchedSymbolAutoOrderOutstanding: "watchedSymbolAutoOrderOutstanding",
		ErrStrategyBotTradingDirectionAutoOrderOn:       "tradingDirectionAutoOrderOn",
	} {
		if errors.Is(err, autoOrderRefusal) {
			ginContext.JSON(http.StatusConflict, gin.H{"message": err.Error(), "reason": reason})
			return
		}
	}
	if errors.Is(err, ErrStrategyBotNameConflict) ||
		errors.Is(err, ErrStrategyBotRunning) ||
		errors.Is(err, ErrStrategyBotAlreadyRunningARound) ||
		errors.Is(err, ErrStrategyBotRunningLimitReached) {
		ginContext.JSON(http.StatusConflict, gin.H{"message": err.Error()})
		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
}

// EnableAutoOrder handles POST /strategy-bots/:id/auto-order; switching on an already-on bot is not a failure.
func (h *StrategyBotHandler) EnableAutoOrder(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext)
	if !idIsReadable {
		return
	}

	strategyBotDto, err := h.strategyBotUseCase.EnableAutoOrder(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, strategyBotDto)
}

// DisableAutoOrder handles DELETE /strategy-bots/:id/auto-order; it never needs a key.
func (h *StrategyBotHandler) DisableAutoOrder(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext)
	if !idIsReadable {
		return
	}

	strategyBotDto, err := h.strategyBotUseCase.DisableAutoOrder(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, strategyBotDto)
}

// RunRoundNow handles POST /strategy-bots/:id/runs: run one round right now.
// Answers with the updated bot rather than the round, which is visible in the run history.
func (h *StrategyBotHandler) RunRoundNow(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext)
	if !idIsReadable {
		return
	}

	strategyBotDto, err := h.strategyBotRoundUseCase.RunRoundNow(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, strategyBotDto)
}

// ListRunRecords handles GET /strategy-bots/:id/runs: what this bot has been doing, optionally narrowed by the symbol
// query to one symbol.
func (h *StrategyBotHandler) ListRunRecords(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext)
	if !idIsReadable {
		return
	}

	runRecordDtos, err := h.strategyBotUseCase.ListRunRecords(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, ginContext.Query("symbol"))
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, runRecordDtos)
}

// StrategyBotRequest serves create and full rewrite; the ID and owner never come from the body, and rules are
// referenced by trading strategy rather than embedded.
type StrategyBotRequest struct {
	Name string `json:"name"`
	// Symbols is the complete list of symbols the bot watches, 1 to 10; on rewrite, symbols left out are removed and
	// new ones added.
	Symbols []string `json:"symbols"`
	// MarketDataKind is kCandle (default on create) or contractKCandle; omitted on rewrite keeps the existing kind, and
	// naming the other kind is refused.
	MarketDataKind         string `json:"marketDataKind"`
	TradingStrategyID      uint   `json:"tradingStrategyId"`
	TriggerIntervalMinutes int    `json:"triggerIntervalMinutes"`
	// May be omitted entirely, in which case the bot sends its plain message.
	PositionPlan PositionPlanRequest `json:"positionPlan"`
	// AutoOrderEntrySlippageTolerancePercentage is in percent, 0 to 5; omitted means 0.1 on create and unchanged on
	// rewrite.
	AutoOrderEntrySlippageTolerancePercentage submitteddecimal.OptionalSubmittedDecimalVo `json:"autoOrderEntrySlippageTolerancePercentage"`
	// TradingDirections are long and/or short, contract bots only; omitted means both on create and unchanged on
	// rewrite, an empty list is refused.
	TradingDirections *[]string `json:"tradingDirections"`
	// Notifications switch each conclusion's round message; each left out keeps its default on create and its stored
	// setting on rewrite.
	Notifications StrategyBotNotificationsRequest `json:"notifications"`
}

// StrategyBotNotificationsRequest leaves out what the caller did not say.
type StrategyBotNotificationsRequest struct {
	Buy  *bool `json:"buy"`
	Sell *bool `json:"sell"`
	Hold *bool `json:"hold"`
}

// PositionPlanRequest is how a bot sizes and protects what it suggests.
type PositionPlanRequest struct {
	// Capital is the bot's total, shared among its watched symbols; on a contract bot it is margin, and the notional is
	// margin × leverage.
	Capital     submitteddecimal.SubmittedDecimalVo `json:"capital"`
	SizingMode  string                              `json:"sizingMode"`
	SizingValue submitteddecimal.SubmittedDecimalVo `json:"sizingValue"`
	// Leverage applies to contract bots; on a spot bot it is read only so borrowing can be refused.
	Leverage             submitteddecimal.SubmittedDecimalVo `json:"leverage"`
	StopLossPercentage   submitteddecimal.SubmittedDecimalVo `json:"stopLossPercentage"`
	TakeProfitPercentage submitteddecimal.SubmittedDecimalVo `json:"takeProfitPercentage"`
	// CapitalAllocations is optional: given, it names every watched symbol once; left out or empty, the capital is
	// split equally (or, on rewrite with unchanged symbols, kept as stored).
	CapitalAllocations []CapitalAllocationRequest `json:"capitalAllocations"`
}

// CapitalAllocationRequest gives one watched symbol its share of the capital.
type CapitalAllocationRequest struct {
	Symbol string `json:"symbol"`
	// AllocationPercentage is this symbol's share of the capital in percent: above 0, at most 100, two decimal places
	// at most.
	AllocationPercentage submitteddecimal.SubmittedDecimalVo `json:"allocationPercentage"`
}

func (c CapitalAllocationRequest) ToDto() StrategyBotCapitalAllocationDto {
	return StrategyBotCapitalAllocationDto{
		Symbol:               c.Symbol,
		AllocationPercentage: c.AllocationPercentage.ToDecimal(),
	}
}

// ToSettingsDto passes the stored figures on untouched for the domain to interpret; declared leverage is carried
// separately because its handling depends on bot kind.
func (p PositionPlanRequest) ToSettingsDto() PositionPlanSettingsDto {
	return PositionPlanSettingsDto{
		Capital:              p.Capital.ToDecimal(),
		SizingMode:           p.SizingMode,
		SizingValue:          p.SizingValue.ToDecimal(),
		StopLossPercentage:   p.StopLossPercentage.ToDecimal(),
		TakeProfitPercentage: p.TakeProfitPercentage.ToDecimal(),
	}
}

// ToWriteDto takes the bot ID from the argument (zero means new); the owner is set by the use case.
func (s StrategyBotRequest) ToWriteDto(id uint) StrategyBotWriteDto {
	capitalAllocations := make([]StrategyBotCapitalAllocationDto, 0, len(s.PositionPlan.CapitalAllocations))
	for _, capitalAllocationRequest := range s.PositionPlan.CapitalAllocations {
		capitalAllocations = append(capitalAllocations, capitalAllocationRequest.ToDto())
	}

	return StrategyBotWriteDto{
		ID:                     id,
		Name:                   s.Name,
		Symbols:                s.Symbols,
		MarketDataKind:         s.MarketDataKind,
		TradingStrategyID:      s.TradingStrategyID,
		TriggerIntervalMinutes: s.TriggerIntervalMinutes,
		PositionPlan:           s.PositionPlan.ToSettingsDto(),
		CapitalAllocations:     capitalAllocations,
		DeclaredLeverage:       s.PositionPlan.Leverage.ToDecimal(),
		AutoOrderEntrySlippageTolerancePercentage: s.AutoOrderEntrySlippageTolerancePercentage.ToNullDecimal(),
		TradingDirections:                         s.TradingDirections,
		Notifications: StrategyBotNotificationsWriteDto{
			Buy:  s.Notifications.Buy,
			Sell: s.Notifications.Sell,
			Hold: s.Notifications.Hold,
		},
	}
}
