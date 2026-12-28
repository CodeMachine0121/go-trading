package tradejournal

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// SpotTradeRecordHandler serves /spot-trade-records, and the comparison of a strategy's spot trades with its replay.
type SpotTradeRecordHandler struct {
	spotTradeJournalUseCase        *SpotTradeJournalUseCase
	spotTradeLiveComparisonUseCase *SpotTradeLiveComparisonUseCase
}

func NewSpotTradeRecordHandler(
	spotTradeJournalUseCase *SpotTradeJournalUseCase,
	spotTradeLiveComparisonUseCase *SpotTradeLiveComparisonUseCase,
) *SpotTradeRecordHandler {
	return &SpotTradeRecordHandler{
		spotTradeJournalUseCase:        spotTradeJournalUseCase,
		spotTradeLiveComparisonUseCase: spotTradeLiveComparisonUseCase,
	}
}

func (h *SpotTradeRecordHandler) RecordTrade(ginContext *gin.Context) {
	var recordRequest SpotTradeRecordRequest
	if err := ginContext.ShouldBindJSON(&recordRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	recordDto, err := h.spotTradeJournalUseCase.RecordTrade(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), recordRequest.ToWriteDto())
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusCreated, recordDto)
}

// ListTrades reads limit leniently: an unreadable limit falls back to the default rather than failing the list.
func (h *SpotTradeRecordHandler) ListTrades(ginContext *gin.Context) {
	limit, _ := strconv.Atoi(ginContext.Query("limit"))

	pageDto, err := h.spotTradeJournalUseCase.ListTrades(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), TradeListQueryDto{
			Status: ginContext.Query("status"),
			Symbol: ginContext.Query("symbol"),
			Market: ginContext.Query("market"),
			Period: ginContext.Query("period"),
			Limit:  limit,
		})
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, pageDto)
}

func (h *SpotTradeRecordHandler) GetStatistics(ginContext *gin.Context) {
	statisticsDto, err := h.spotTradeJournalUseCase.GetStatistics(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), ginContext.Query("period"))
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, statisticsDto)
}

// PrepareJournalLink records nothing; it only reads what the link would fill in.
func (h *SpotTradeRecordHandler) PrepareJournalLink(ginContext *gin.Context) {
	prefillDto, err := h.spotTradeJournalUseCase.PrepareJournalLink(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), ginContext.Param("identifier"))
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, prefillDto)
}

func (h *SpotTradeRecordHandler) GetTrade(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	recordDto, err := h.spotTradeJournalUseCase.GetTrade(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	h.respondWithTrade(ginContext, recordDto, err)
}

func (h *SpotTradeRecordHandler) DeleteTrade(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	if err := h.spotTradeJournalUseCase.DeleteTrade(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id); err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

func (h *SpotTradeRecordHandler) AddFill(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var fillRequest SpotTradeFillRequest
	if err := ginContext.ShouldBindJSON(&fillRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	recordDto, err := h.spotTradeJournalUseCase.AddFill(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, fillRequest.ToWriteDto())
	h.respondWithTrade(ginContext, recordDto, err)
}

func (h *SpotTradeRecordHandler) AddFills(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var batchRequest SpotTradeFillBatchRequest
	if err := ginContext.ShouldBindJSON(&batchRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	recordDto, err := h.spotTradeJournalUseCase.AddFills(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, batchRequest.ToWriteDtos())
	h.respondWithTrade(ginContext, recordDto, err)
}

func (h *SpotTradeRecordHandler) AmendFill(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}
	fillID, fillIDIsReadable := h.readID(ginContext, "fillId")
	if !fillIDIsReadable {
		return
	}

	var fillRequest SpotTradeFillRequest
	if err := ginContext.ShouldBindJSON(&fillRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	recordDto, err := h.spotTradeJournalUseCase.AmendFill(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, fillID, fillRequest.ToWriteDto())
	h.respondWithTrade(ginContext, recordDto, err)
}

func (h *SpotTradeRecordHandler) RemoveFill(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}
	fillID, fillIDIsReadable := h.readID(ginContext, "fillId")
	if !fillIDIsReadable {
		return
	}

	recordDto, err := h.spotTradeJournalUseCase.RemoveFill(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, fillID)
	h.respondWithTrade(ginContext, recordDto, err)
}

func (h *SpotTradeRecordHandler) AmendPlan(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var planRequest SpotTradePlanRequest
	if err := ginContext.ShouldBindJSON(&planRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	recordDto, err := h.spotTradeJournalUseCase.AmendPlan(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, planRequest.ToWriteDto())
	h.respondWithTrade(ginContext, recordDto, err)
}

func (h *SpotTradeRecordHandler) AddNote(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var noteRequest SpotTradeNoteRequest
	if err := ginContext.ShouldBindJSON(&noteRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	recordDto, err := h.spotTradeJournalUseCase.AddNote(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, noteRequest.Content)
	h.respondWithTrade(ginContext, recordDto, err)
}

func (h *SpotTradeRecordHandler) WriteReview(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var reviewRequest SpotTradeReviewRequest
	if err := ginContext.ShouldBindJSON(&reviewRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	recordDto, err := h.spotTradeJournalUseCase.WriteReview(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, reviewRequest.ToWriteDto())
	h.respondWithTrade(ginContext, recordDto, err)
}

func (h *SpotTradeRecordHandler) AssignSetupTags(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var setupTagsRequest SpotTradeSetupTagsRequest
	if err := ginContext.ShouldBindJSON(&setupTagsRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	recordDto, err := h.spotTradeJournalUseCase.AssignSetupTags(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, setupTagsRequest.SetupTagIDs)
	h.respondWithTrade(ginContext, recordDto, err)
}

func (h *SpotTradeRecordHandler) CompareWithBacktest(ginContext *gin.Context) {
	tradingStrategyID, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	comparisonDto, err := h.spotTradeLiveComparisonUseCase.CompareWithBacktest(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), tradingStrategyID)
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, comparisonDto)
}

func (h *SpotTradeRecordHandler) respondWithTrade(
	ginContext *gin.Context, recordDto SpotTradeRecordDto, err error,
) {
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, recordDto)
}

// readID answers a bad request itself for zero, unreadable or wider-than-column identifiers; false means the response
// was already sent.
func (h *SpotTradeRecordHandler) readID(ginContext *gin.Context, name string) (uint, bool) {
	id, err := strconv.ParseUint(ginContext.Param(name), 10, strconv.IntSize)
	if err != nil || id == 0 || id > math.MaxInt64 {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "識別碼必須是正整數"})
		return 0, false
	}

	return uint(id), true
}

func (h *SpotTradeRecordHandler) respondWithError(ginContext *gin.Context, err error) {
	if errors.Is(err, ErrSpotTradeValidation) || errors.Is(err, ErrSpotTradeLocked) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, ErrSpotTradeNotFound) || errors.Is(err, ErrTradeTagNotFound) ||
		errors.Is(err, tradingstrategy.ErrTradingStrategyNotFound) || errors.Is(err, ErrJournalLinkNotFound) {
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}
	if openHoldingError, isOpenHolding := errors.AsType[SpotTradeOpenHoldingExistsError](err); isOpenHolding {
		body := gin.H{"message": err.Error()}
		if openHoldingError.OpenTradeID != 0 {
			body["openTradeId"] = openHoldingError.OpenTradeID
		}
		ginContext.JSON(http.StatusConflict, body)
		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
}

// SpotTradeRecordRequest names no owner, since the owner comes from the token.
type SpotTradeRecordRequest struct {
	Symbol       string               `json:"symbol"`
	FirstBuyFill SpotTradeFillRequest `json:"firstBuyFill"`
	Plan         SpotTradePlanRequest `json:"plan"`
	// Leverage and Direction are read only so a spot trade that names either can be refused.
	Leverage          submitteddecimal.OptionalSubmittedDecimalVo `json:"leverage"`
	Direction         string                                      `json:"direction"`
	TradingStrategyID *uint                                       `json:"tradingStrategyId"`
	SetupTagIDs       []uint                                      `json:"setupTagIds"`
	// JournalLinkIdentifier is the round a bot message's link named, when the trade started there.
	JournalLinkIdentifier string `json:"journalLinkIdentifier"`
	// AdditionalFills left out means the trade starts with its first fill alone.
	AdditionalFills []SpotTradeFillRequest `json:"additionalFills"`
}

func (s SpotTradeRecordRequest) ToWriteDto() SpotTradeRecordWriteDto {
	return SpotTradeRecordWriteDto{
		Symbol:                s.Symbol,
		FirstBuyFill:          s.FirstBuyFill.ToWriteDto(),
		Plan:                  s.Plan.ToWriteDto(),
		Leverage:              s.Leverage.ToNullDecimal(),
		Direction:             s.Direction,
		TradingStrategyID:     s.TradingStrategyID,
		SetupTagIDs:           s.SetupTagIDs,
		JournalLinkIdentifier: s.JournalLinkIdentifier,
		AdditionalFills:       SpotTradeFillBatchRequest{Fills: s.AdditionalFills}.ToWriteDtos(),
	}
}

// SpotTradeFillBatchRequest carries several fills that are stored together or not at all.
type SpotTradeFillBatchRequest struct {
	Fills []SpotTradeFillRequest `json:"fills"`
}

func (s SpotTradeFillBatchRequest) ToWriteDtos() []SpotTradeFillWriteDto {
	fillDtos := make([]SpotTradeFillWriteDto, 0, len(s.Fills))
	for _, fillRequest := range s.Fills {
		fillDtos = append(fillDtos, fillRequest.ToWriteDto())
	}

	return fillDtos
}

// SpotTradeFillRequest is one buy or sell of a spot trade.
type SpotTradeFillRequest struct {
	Kind string `json:"kind"`
	// FilledAt left out means now.
	FilledAt *time.Time                          `json:"filledAt"`
	Price    submitteddecimal.SubmittedDecimalVo `json:"price"`
	Quantity submitteddecimal.SubmittedDecimalVo `json:"quantity"`
	// Fee left out or null is zero.
	Fee submitteddecimal.OptionalSubmittedDecimalVo `json:"fee"`
}

func (s SpotTradeFillRequest) ToWriteDto() SpotTradeFillWriteDto {
	return SpotTradeFillWriteDto{
		Kind:     s.Kind,
		FilledAt: s.FilledAt,
		Price:    s.Price.ToDecimal(),
		Quantity: s.Quantity.ToDecimal(),
		Fee:      s.Fee.ToNullDecimal(),
	}
}

// SpotTradePlanRequest is what the person meant to do; it replaces the whole plan.
type SpotTradePlanRequest struct {
	PlannedStopLossPrice   submitteddecimal.OptionalSubmittedDecimalVo `json:"plannedStopLossPrice"`
	PlannedTakeProfitPrice submitteddecimal.OptionalSubmittedDecimalVo `json:"plannedTakeProfitPrice"`
	EntryReason            string                                      `json:"entryReason"`
	Confidence             *int                                        `json:"confidence"`
}

func (s SpotTradePlanRequest) ToWriteDto() TradePlanWriteDto {
	return TradePlanWriteDto{
		PlannedStopLossPrice:   s.PlannedStopLossPrice.ToNullDecimal(),
		PlannedTakeProfitPrice: s.PlannedTakeProfitPrice.ToNullDecimal(),
		EntryReason:            s.EntryReason,
		Confidence:             s.Confidence,
	}
}

// SpotTradeNoteRequest is a remark added while the trade goes on; notes are only ever added.
type SpotTradeNoteRequest struct {
	Content string `json:"content"`
}

// SpotTradeReviewRequest is how the person looks back on a closed trade.
type SpotTradeReviewRequest struct {
	WentWell       string `json:"wentWell"`
	WentWrong      string `json:"wentWrong"`
	NextTime       string `json:"nextTime"`
	ExecutionScore int    `json:"executionScore"`
	MistakeTagIDs  []uint `json:"mistakeTagIds"`
}

func (s SpotTradeReviewRequest) ToWriteDto() TradeReviewWriteDto {
	return TradeReviewWriteDto(s)
}

// SpotTradeSetupTagsRequest replaces the setup tags of a trade.
type SpotTradeSetupTagsRequest struct {
	SetupTagIDs []uint `json:"setupTagIds"`
}
