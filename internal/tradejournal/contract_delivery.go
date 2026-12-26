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

type ContractTradeRecordController struct {
	contractTradeJournalApplication        *ContractTradeJournalApplication
	contractTradeLiveComparisonApplication *ContractTradeLiveComparisonApplication
}

func NewContractTradeRecordController(
	contractTradeJournalApplication *ContractTradeJournalApplication,
	contractTradeLiveComparisonApplication *ContractTradeLiveComparisonApplication,
) *ContractTradeRecordController {
	return &ContractTradeRecordController{
		contractTradeJournalApplication:        contractTradeJournalApplication,
		contractTradeLiveComparisonApplication: contractTradeLiveComparisonApplication,
	}
}

func (recordController *ContractTradeRecordController) RecordTrade(ginContext *gin.Context) {
	var recordRequest ContractTradeRecordRequest
	if bindError := ginContext.ShouldBindJSON(&recordRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	recordDto, err := recordController.contractTradeJournalApplication.RecordTrade(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), recordRequest.ToWriteDto())
	if err != nil {
		recordController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusCreated, recordDto)
}

// ListTrades reads limit leniently: an unreadable limit falls back to the default rather than failing the list.
func (recordController *ContractTradeRecordController) ListTrades(ginContext *gin.Context) {
	limit, _ := strconv.Atoi(ginContext.Query("limit"))

	pageDto, err := recordController.contractTradeJournalApplication.ListTrades(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), ContractTradeListQueryDto{
			Status: ginContext.Query("status"),
			Symbol: ginContext.Query("symbol"),
			Period: ginContext.Query("period"),
			Limit:  limit,
		})
	if err != nil {
		recordController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, pageDto)
}

func (recordController *ContractTradeRecordController) GetStatistics(ginContext *gin.Context) {
	statisticsDto, err := recordController.contractTradeJournalApplication.GetStatistics(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), ginContext.Query("period"))
	if err != nil {
		recordController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, statisticsDto)
}

// PrepareJournalLink records nothing; it only reads what the link would fill in.
func (recordController *ContractTradeRecordController) PrepareJournalLink(ginContext *gin.Context) {
	prefillDto, err := recordController.contractTradeJournalApplication.PrepareJournalLink(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), ginContext.Param("identifier"))
	if err != nil {
		recordController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, prefillDto)
}

func (recordController *ContractTradeRecordController) GetTrade(ginContext *gin.Context) {
	id, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	recordDto, err := recordController.contractTradeJournalApplication.GetTrade(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	recordController.respondWithTrade(ginContext, recordDto, err)
}

func (recordController *ContractTradeRecordController) DeleteTrade(ginContext *gin.Context) {
	id, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	if err := recordController.contractTradeJournalApplication.DeleteTrade(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id); err != nil {
		recordController.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

func (recordController *ContractTradeRecordController) AddFill(ginContext *gin.Context) {
	id, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var fillRequest ContractTradeFillRequest
	if bindError := ginContext.ShouldBindJSON(&fillRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	recordDto, err := recordController.contractTradeJournalApplication.AddFill(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, fillRequest.ToWriteDto())
	recordController.respondWithTrade(ginContext, recordDto, err)
}

func (recordController *ContractTradeRecordController) AddFills(ginContext *gin.Context) {
	id, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var batchRequest ContractTradeFillBatchRequest
	if bindError := ginContext.ShouldBindJSON(&batchRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	recordDto, err := recordController.contractTradeJournalApplication.AddFills(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, batchRequest.ToWriteDtos())
	recordController.respondWithTrade(ginContext, recordDto, err)
}

func (recordController *ContractTradeRecordController) AmendFill(ginContext *gin.Context) {
	id, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}
	fillID, fillIDIsReadable := recordController.readID(ginContext, "fillId")
	if !fillIDIsReadable {
		return
	}

	var fillRequest ContractTradeFillRequest
	if bindError := ginContext.ShouldBindJSON(&fillRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	recordDto, err := recordController.contractTradeJournalApplication.AmendFill(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, fillID, fillRequest.ToWriteDto())
	recordController.respondWithTrade(ginContext, recordDto, err)
}

func (recordController *ContractTradeRecordController) RemoveFill(ginContext *gin.Context) {
	id, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}
	fillID, fillIDIsReadable := recordController.readID(ginContext, "fillId")
	if !fillIDIsReadable {
		return
	}

	recordDto, err := recordController.contractTradeJournalApplication.RemoveFill(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, fillID)
	recordController.respondWithTrade(ginContext, recordDto, err)
}

func (recordController *ContractTradeRecordController) AmendPlan(ginContext *gin.Context) {
	id, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var planRequest ContractTradePlanRequest
	if bindError := ginContext.ShouldBindJSON(&planRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	recordDto, err := recordController.contractTradeJournalApplication.AmendPlan(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, planRequest.ToWriteDto())
	recordController.respondWithTrade(ginContext, recordDto, err)
}

func (recordController *ContractTradeRecordController) AddNote(ginContext *gin.Context) {
	id, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var noteRequest ContractTradeNoteRequest
	if bindError := ginContext.ShouldBindJSON(&noteRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	recordDto, err := recordController.contractTradeJournalApplication.AddNote(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, noteRequest.Content)
	recordController.respondWithTrade(ginContext, recordDto, err)
}

func (recordController *ContractTradeRecordController) WriteReview(ginContext *gin.Context) {
	id, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var reviewRequest ContractTradeReviewRequest
	if bindError := ginContext.ShouldBindJSON(&reviewRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	recordDto, err := recordController.contractTradeJournalApplication.WriteReview(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, reviewRequest.ToWriteDto())
	recordController.respondWithTrade(ginContext, recordDto, err)
}

func (recordController *ContractTradeRecordController) AssignSetupTags(ginContext *gin.Context) {
	id, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var setupTagsRequest ContractTradeSetupTagsRequest
	if bindError := ginContext.ShouldBindJSON(&setupTagsRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	recordDto, err := recordController.contractTradeJournalApplication.AssignSetupTags(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, setupTagsRequest.SetupTagIDs)
	recordController.respondWithTrade(ginContext, recordDto, err)
}

func (recordController *ContractTradeRecordController) CompareWithBacktest(ginContext *gin.Context) {
	tradingStrategyID, idIsReadable := recordController.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	comparisonDto, err := recordController.contractTradeLiveComparisonApplication.CompareWithBacktest(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), tradingStrategyID)
	if err != nil {
		recordController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, comparisonDto)
}

func (recordController *ContractTradeRecordController) respondWithTrade(
	ginContext *gin.Context, recordDto ContractTradeRecordDto, err error,
) {
	if err != nil {
		recordController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, recordDto)
}

// readID answers a bad request itself for zero, unreadable or wider-than-column identifiers; false means the response was already sent.
func (recordController *ContractTradeRecordController) readID(ginContext *gin.Context, name string) (uint, bool) {
	id, parseError := strconv.ParseUint(ginContext.Param(name), 10, strconv.IntSize)
	if parseError != nil || id == 0 || id > math.MaxInt64 {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "識別碼必須是正整數"})
		return 0, false
	}

	return uint(id), true
}

func (recordController *ContractTradeRecordController) respondWithError(ginContext *gin.Context, err error) {
	if errors.Is(err, ErrContractTradeValidation) || errors.Is(err, ErrContractTradeLocked) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, ErrContractTradeNotFound) || errors.Is(err, ErrTradeTagNotFound) ||
		errors.Is(err, tradingstrategy.ErrTradingStrategyNotFound) || errors.Is(err, ErrJournalLinkNotFound) {
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}
	if openPositionError, isOpenPosition := errors.AsType[ContractTradeOpenPositionExistsError](err); isOpenPosition {
		body := gin.H{"message": err.Error()}
		if openPositionError.OpenTradeID != 0 {
			body["openTradeId"] = openPositionError.OpenTradeID
		}
		ginContext.JSON(http.StatusConflict, body)
		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
}

// ContractTradeRecordRequest names no owner, since the owner comes from the token.
type ContractTradeRecordRequest struct {
	Symbol    string `json:"symbol"`
	Direction string `json:"direction"`
	// Leverage left out means one.
	Leverage          submitteddecimal.SubmittedDecimalVo `json:"leverage"`
	FirstEntryFill    ContractTradeFillRequest            `json:"firstEntryFill"`
	Plan              ContractTradePlanRequest            `json:"plan"`
	TradingStrategyID *uint                               `json:"tradingStrategyId"`
	SetupTagIDs       []uint                              `json:"setupTagIds"`
	// JournalLinkIdentifier is the round a bot message's link named, when the trade started there.
	JournalLinkIdentifier string `json:"journalLinkIdentifier"`
	// AdditionalFills left out means the trade starts with its first fill alone.
	AdditionalFills []ContractTradeFillRequest `json:"additionalFills"`
}

func (recordRequest ContractTradeRecordRequest) ToWriteDto() ContractTradeRecordWriteDto {
	return ContractTradeRecordWriteDto{
		Symbol:                recordRequest.Symbol,
		Direction:             recordRequest.Direction,
		Leverage:              recordRequest.Leverage.ToDecimal(),
		FirstEntryFill:        recordRequest.FirstEntryFill.ToWriteDto(),
		Plan:                  recordRequest.Plan.ToWriteDto(),
		TradingStrategyID:     recordRequest.TradingStrategyID,
		SetupTagIDs:           recordRequest.SetupTagIDs,
		JournalLinkIdentifier: recordRequest.JournalLinkIdentifier,
		AdditionalFills:       ContractTradeFillBatchRequest{Fills: recordRequest.AdditionalFills}.ToWriteDtos(),
	}
}

// ContractTradeFillBatchRequest carries several fills that are stored together or not at all.
type ContractTradeFillBatchRequest struct {
	Fills []ContractTradeFillRequest `json:"fills"`
}

func (batchRequest ContractTradeFillBatchRequest) ToWriteDtos() []ContractTradeFillWriteDto {
	fillDtos := make([]ContractTradeFillWriteDto, 0, len(batchRequest.Fills))
	for _, fillRequest := range batchRequest.Fills {
		fillDtos = append(fillDtos, fillRequest.ToWriteDto())
	}

	return fillDtos
}

type ContractTradeFillRequest struct {
	Kind string `json:"kind"`
	// FilledAt left out means now.
	FilledAt  *time.Time                          `json:"filledAt"`
	Price     submitteddecimal.SubmittedDecimalVo `json:"price"`
	Quantity  submitteddecimal.SubmittedDecimalVo `json:"quantity"`
	Liquidity string                              `json:"liquidity"`
	// Fee left out or null is worked out from the person's fee rate.
	Fee submitteddecimal.OptionalSubmittedDecimalVo `json:"fee"`
}

func (fillRequest ContractTradeFillRequest) ToWriteDto() ContractTradeFillWriteDto {
	return ContractTradeFillWriteDto{
		Kind:      fillRequest.Kind,
		FilledAt:  fillRequest.FilledAt,
		Price:     fillRequest.Price.ToDecimal(),
		Quantity:  fillRequest.Quantity.ToDecimal(),
		Liquidity: fillRequest.Liquidity,
		Fee:       fillRequest.Fee.ToNullDecimal(),
	}
}

type ContractTradePlanRequest struct {
	PlannedStopLossPrice   submitteddecimal.OptionalSubmittedDecimalVo `json:"plannedStopLossPrice"`
	PlannedTakeProfitPrice submitteddecimal.OptionalSubmittedDecimalVo `json:"plannedTakeProfitPrice"`
	EntryReason            string                                      `json:"entryReason"`
	Confidence             *int                                        `json:"confidence"`
}

func (planRequest ContractTradePlanRequest) ToWriteDto() ContractTradePlanWriteDto {
	return ContractTradePlanWriteDto{
		PlannedStopLossPrice:   planRequest.PlannedStopLossPrice.ToNullDecimal(),
		PlannedTakeProfitPrice: planRequest.PlannedTakeProfitPrice.ToNullDecimal(),
		EntryReason:            planRequest.EntryReason,
		Confidence:             planRequest.Confidence,
	}
}

type ContractTradeNoteRequest struct {
	Content string `json:"content"`
}

type ContractTradeReviewRequest struct {
	WentWell       string `json:"wentWell"`
	WentWrong      string `json:"wentWrong"`
	NextTime       string `json:"nextTime"`
	ExecutionScore int    `json:"executionScore"`
	MistakeTagIDs  []uint `json:"mistakeTagIds"`
}

func (reviewRequest ContractTradeReviewRequest) ToWriteDto() ContractTradeReviewWriteDto {
	return ContractTradeReviewWriteDto(reviewRequest)
}

type ContractTradeSetupTagsRequest struct {
	SetupTagIDs []uint `json:"setupTagIds"`
}
