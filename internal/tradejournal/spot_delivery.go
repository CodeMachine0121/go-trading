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

type SpotTradeRecordController struct {
	spotTradeJournalApplication        *SpotTradeJournalApplication
	spotTradeLiveComparisonApplication *SpotTradeLiveComparisonApplication
}

func NewSpotTradeRecordController(
	spotTradeJournalApplication *SpotTradeJournalApplication,
	spotTradeLiveComparisonApplication *SpotTradeLiveComparisonApplication,
) *SpotTradeRecordController {
	return &SpotTradeRecordController{
		spotTradeJournalApplication:        spotTradeJournalApplication,
		spotTradeLiveComparisonApplication: spotTradeLiveComparisonApplication,
	}
}

func (recordController *SpotTradeRecordController) RecordTrade(ginContext *gin.Context) {
	var recordRequest SpotTradeRecordRequest
	if bindError := ginContext.ShouldBindJSON(&recordRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	recordDto, err := recordController.spotTradeJournalApplication.RecordTrade(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), recordRequest.ToWriteDto())
	if err != nil {
		recordController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusCreated, recordDto)
}

// ListTrades reads limit leniently: an unreadable limit falls back to the default rather than failing the list.
func (recordController *SpotTradeRecordController) ListTrades(ginContext *gin.Context) {
	limit, _ := strconv.Atoi(ginContext.Query("limit"))

	pageDto, err := recordController.spotTradeJournalApplication.ListTrades(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), SpotTradeListQueryDto{
			Status: ginContext.Query("status"),
			Symbol: ginContext.Query("symbol"),
			Market: ginContext.Query("market"),
			Period: ginContext.Query("period"),
			Limit:  limit,
		})
	if err != nil {
		recordController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, pageDto)
}

func (recordController *SpotTradeRecordController) GetStatistics(ginContext *gin.Context) {
	statisticsDto, err := recordController.spotTradeJournalApplication.GetStatistics(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), ginContext.Query("period"))
	if err != nil {
		recordController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, statisticsDto)
}

// PrepareJournalLink records nothing; it only reads what the link would fill in.
func (recordController *SpotTradeRecordController) PrepareJournalLink(ginContext *gin.Context) {
	prefillDto, err := recordController.spotTradeJournalApplication.PrepareJournalLink(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), ginContext.Param("identifier"))
	if err != nil {
		recordController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, prefillDto)
}

func (recordController *SpotTradeRecordController) GetTrade(ginContext *gin.Context) {
	id, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	recordDto, err := recordController.spotTradeJournalApplication.GetTrade(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	recordController.respondWithTrade(ginContext, recordDto, err)
}

func (recordController *SpotTradeRecordController) DeleteTrade(ginContext *gin.Context) {
	id, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	if err := recordController.spotTradeJournalApplication.DeleteTrade(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id); err != nil {
		recordController.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

func (recordController *SpotTradeRecordController) AddFill(ginContext *gin.Context) {
	id, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var fillRequest SpotTradeFillRequest
	if bindError := ginContext.ShouldBindJSON(&fillRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	recordDto, err := recordController.spotTradeJournalApplication.AddFill(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, fillRequest.ToWriteDto())
	recordController.respondWithTrade(ginContext, recordDto, err)
}

func (recordController *SpotTradeRecordController) AddFills(ginContext *gin.Context) {
	id, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var batchRequest SpotTradeFillBatchRequest
	if bindError := ginContext.ShouldBindJSON(&batchRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	recordDto, err := recordController.spotTradeJournalApplication.AddFills(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, batchRequest.ToWriteDtos())
	recordController.respondWithTrade(ginContext, recordDto, err)
}

func (recordController *SpotTradeRecordController) AmendFill(ginContext *gin.Context) {
	id, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}
	fillID, fillIDIsReadable := recordController.readID(ginContext, "fillId")
	if !fillIDIsReadable {
		return
	}

	var fillRequest SpotTradeFillRequest
	if bindError := ginContext.ShouldBindJSON(&fillRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	recordDto, err := recordController.spotTradeJournalApplication.AmendFill(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, fillID, fillRequest.ToWriteDto())
	recordController.respondWithTrade(ginContext, recordDto, err)
}

func (recordController *SpotTradeRecordController) RemoveFill(ginContext *gin.Context) {
	id, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}
	fillID, fillIDIsReadable := recordController.readID(ginContext, "fillId")
	if !fillIDIsReadable {
		return
	}

	recordDto, err := recordController.spotTradeJournalApplication.RemoveFill(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, fillID)
	recordController.respondWithTrade(ginContext, recordDto, err)
}

func (recordController *SpotTradeRecordController) AmendPlan(ginContext *gin.Context) {
	id, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var planRequest SpotTradePlanRequest
	if bindError := ginContext.ShouldBindJSON(&planRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	recordDto, err := recordController.spotTradeJournalApplication.AmendPlan(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, planRequest.ToWriteDto())
	recordController.respondWithTrade(ginContext, recordDto, err)
}

func (recordController *SpotTradeRecordController) AddNote(ginContext *gin.Context) {
	id, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var noteRequest SpotTradeNoteRequest
	if bindError := ginContext.ShouldBindJSON(&noteRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	recordDto, err := recordController.spotTradeJournalApplication.AddNote(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, noteRequest.Content)
	recordController.respondWithTrade(ginContext, recordDto, err)
}

func (recordController *SpotTradeRecordController) WriteReview(ginContext *gin.Context) {
	id, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var reviewRequest SpotTradeReviewRequest
	if bindError := ginContext.ShouldBindJSON(&reviewRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	recordDto, err := recordController.spotTradeJournalApplication.WriteReview(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, reviewRequest.ToWriteDto())
	recordController.respondWithTrade(ginContext, recordDto, err)
}

func (recordController *SpotTradeRecordController) AssignSetupTags(ginContext *gin.Context) {
	id, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var setupTagsRequest SpotTradeSetupTagsRequest
	if bindError := ginContext.ShouldBindJSON(&setupTagsRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	recordDto, err := recordController.spotTradeJournalApplication.AssignSetupTags(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, setupTagsRequest.SetupTagIDs)
	recordController.respondWithTrade(ginContext, recordDto, err)
}

func (recordController *SpotTradeRecordController) CompareWithBacktest(ginContext *gin.Context) {
	tradingStrategyID, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	comparisonDto, err := recordController.spotTradeLiveComparisonApplication.CompareWithBacktest(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), tradingStrategyID)
	if err != nil {
		recordController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, comparisonDto)
}

func (recordController *SpotTradeRecordController) respondWithTrade(
	ginContext *gin.Context, recordDto SpotTradeRecordDto, err error,
) {
	if err != nil {
		recordController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, recordDto)
}

// readID answers a bad request itself for zero, unreadable or wider-than-column identifiers; false means the response was already sent.
func (recordController *SpotTradeRecordController) readID(ginContext *gin.Context, name string) (uint, bool) {
	id, parseError := strconv.ParseUint(ginContext.Param(name), 10, strconv.IntSize)
	if parseError != nil || id == 0 || id > math.MaxInt64 {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "識別碼必須是正整數"})
		return 0, false
	}

	return uint(id), true
}

func (recordController *SpotTradeRecordController) respondWithError(ginContext *gin.Context, err error) {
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

func (recordRequest SpotTradeRecordRequest) ToWriteDto() SpotTradeRecordWriteDto {
	return SpotTradeRecordWriteDto{
		Symbol:                recordRequest.Symbol,
		FirstBuyFill:          recordRequest.FirstBuyFill.ToWriteDto(),
		Plan:                  recordRequest.Plan.ToWriteDto(),
		Leverage:              recordRequest.Leverage.ToNullDecimal(),
		Direction:             recordRequest.Direction,
		TradingStrategyID:     recordRequest.TradingStrategyID,
		SetupTagIDs:           recordRequest.SetupTagIDs,
		JournalLinkIdentifier: recordRequest.JournalLinkIdentifier,
		AdditionalFills:       SpotTradeFillBatchRequest{Fills: recordRequest.AdditionalFills}.ToWriteDtos(),
	}
}

// SpotTradeFillBatchRequest carries several fills that are stored together or not at all.
type SpotTradeFillBatchRequest struct {
	Fills []SpotTradeFillRequest `json:"fills"`
}

func (batchRequest SpotTradeFillBatchRequest) ToWriteDtos() []SpotTradeFillWriteDto {
	fillDtos := make([]SpotTradeFillWriteDto, 0, len(batchRequest.Fills))
	for _, fillRequest := range batchRequest.Fills {
		fillDtos = append(fillDtos, fillRequest.ToWriteDto())
	}

	return fillDtos
}

type SpotTradeFillRequest struct {
	Kind string `json:"kind"`
	// FilledAt left out means now.
	FilledAt *time.Time                          `json:"filledAt"`
	Price    submitteddecimal.SubmittedDecimalVo `json:"price"`
	Quantity submitteddecimal.SubmittedDecimalVo `json:"quantity"`
	// Fee left out or null is zero.
	Fee submitteddecimal.OptionalSubmittedDecimalVo `json:"fee"`
}

func (fillRequest SpotTradeFillRequest) ToWriteDto() SpotTradeFillWriteDto {
	return SpotTradeFillWriteDto{
		Kind:     fillRequest.Kind,
		FilledAt: fillRequest.FilledAt,
		Price:    fillRequest.Price.ToDecimal(),
		Quantity: fillRequest.Quantity.ToDecimal(),
		Fee:      fillRequest.Fee.ToNullDecimal(),
	}
}

type SpotTradePlanRequest struct {
	PlannedStopLossPrice   submitteddecimal.OptionalSubmittedDecimalVo `json:"plannedStopLossPrice"`
	PlannedTakeProfitPrice submitteddecimal.OptionalSubmittedDecimalVo `json:"plannedTakeProfitPrice"`
	EntryReason            string                                      `json:"entryReason"`
	Confidence             *int                                        `json:"confidence"`
}

func (planRequest SpotTradePlanRequest) ToWriteDto() SpotTradePlanWriteDto {
	return SpotTradePlanWriteDto{
		PlannedStopLossPrice:   planRequest.PlannedStopLossPrice.ToNullDecimal(),
		PlannedTakeProfitPrice: planRequest.PlannedTakeProfitPrice.ToNullDecimal(),
		EntryReason:            planRequest.EntryReason,
		Confidence:             planRequest.Confidence,
	}
}

type SpotTradeNoteRequest struct {
	Content string `json:"content"`
}

type SpotTradeReviewRequest struct {
	WentWell       string `json:"wentWell"`
	WentWrong      string `json:"wentWrong"`
	NextTime       string `json:"nextTime"`
	ExecutionScore int    `json:"executionScore"`
	MistakeTagIDs  []uint `json:"mistakeTagIds"`
}

func (reviewRequest SpotTradeReviewRequest) ToWriteDto() SpotTradeReviewWriteDto {
	return SpotTradeReviewWriteDto(reviewRequest)
}

type SpotTradeSetupTagsRequest struct {
	SetupTagIDs []uint `json:"setupTagIds"`
}
