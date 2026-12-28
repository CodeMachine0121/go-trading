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

// ContractTradeRecordHandler serves /contract-trade-records, and the comparison of a strategy's contract trades with
// its replay.
type ContractTradeRecordHandler struct {
	contractTradeJournalUseCase        *ContractTradeJournalUseCase
	contractTradeLiveComparisonUseCase *ContractTradeLiveComparisonUseCase
}

func NewContractTradeRecordHandler(
	contractTradeJournalUseCase *ContractTradeJournalUseCase,
	contractTradeLiveComparisonUseCase *ContractTradeLiveComparisonUseCase,
) *ContractTradeRecordHandler {
	return &ContractTradeRecordHandler{
		contractTradeJournalUseCase:        contractTradeJournalUseCase,
		contractTradeLiveComparisonUseCase: contractTradeLiveComparisonUseCase,
	}
}

func (h *ContractTradeRecordHandler) RecordTrade(ginContext *gin.Context) {
	var recordRequest ContractTradeRecordRequest
	if err := ginContext.ShouldBindJSON(&recordRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	recordDto, err := h.contractTradeJournalUseCase.RecordTrade(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), recordRequest.ToWriteDto())
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusCreated, recordDto)
}

// ListTrades reads limit leniently: an unreadable limit falls back to the default rather than failing the list.
func (h *ContractTradeRecordHandler) ListTrades(ginContext *gin.Context) {
	limit, _ := strconv.Atoi(ginContext.Query("limit"))

	pageDto, err := h.contractTradeJournalUseCase.ListTrades(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), TradeListQueryDto{
			Status: ginContext.Query("status"),
			Symbol: ginContext.Query("symbol"),
			Period: ginContext.Query("period"),
			Limit:  limit,
		})
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, pageDto)
}

func (h *ContractTradeRecordHandler) GetStatistics(ginContext *gin.Context) {
	statisticsDto, err := h.contractTradeJournalUseCase.GetStatistics(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), ginContext.Query("period"))
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, statisticsDto)
}

// PrepareJournalLink records nothing; it only reads what the link would fill in.
func (h *ContractTradeRecordHandler) PrepareJournalLink(ginContext *gin.Context) {
	prefillDto, err := h.contractTradeJournalUseCase.PrepareJournalLink(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), ginContext.Param("identifier"))
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, prefillDto)
}

func (h *ContractTradeRecordHandler) GetTrade(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	recordDto, err := h.contractTradeJournalUseCase.GetTrade(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id)
	h.respondWithTrade(ginContext, recordDto, err)
}

func (h *ContractTradeRecordHandler) DeleteTrade(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	if err := h.contractTradeJournalUseCase.DeleteTrade(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id); err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

func (h *ContractTradeRecordHandler) AddFill(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var fillRequest ContractTradeFillRequest
	if err := ginContext.ShouldBindJSON(&fillRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	recordDto, err := h.contractTradeJournalUseCase.AddFill(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, fillRequest.ToWriteDto())
	h.respondWithTrade(ginContext, recordDto, err)
}

func (h *ContractTradeRecordHandler) AddFills(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var batchRequest ContractTradeFillBatchRequest
	if err := ginContext.ShouldBindJSON(&batchRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	recordDto, err := h.contractTradeJournalUseCase.AddFills(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, batchRequest.ToWriteDtos())
	h.respondWithTrade(ginContext, recordDto, err)
}

func (h *ContractTradeRecordHandler) AmendFill(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}
	fillID, fillIDIsReadable := h.readID(ginContext, "fillId")
	if !fillIDIsReadable {
		return
	}

	var fillRequest ContractTradeFillRequest
	if err := ginContext.ShouldBindJSON(&fillRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	recordDto, err := h.contractTradeJournalUseCase.AmendFill(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, fillID, fillRequest.ToWriteDto())
	h.respondWithTrade(ginContext, recordDto, err)
}

func (h *ContractTradeRecordHandler) RemoveFill(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}
	fillID, fillIDIsReadable := h.readID(ginContext, "fillId")
	if !fillIDIsReadable {
		return
	}

	recordDto, err := h.contractTradeJournalUseCase.RemoveFill(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, fillID)
	h.respondWithTrade(ginContext, recordDto, err)
}

func (h *ContractTradeRecordHandler) AmendPlan(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var planRequest ContractTradePlanRequest
	if err := ginContext.ShouldBindJSON(&planRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	recordDto, err := h.contractTradeJournalUseCase.AmendPlan(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, planRequest.ToWriteDto())
	h.respondWithTrade(ginContext, recordDto, err)
}

func (h *ContractTradeRecordHandler) AddNote(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var noteRequest ContractTradeNoteRequest
	if err := ginContext.ShouldBindJSON(&noteRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	recordDto, err := h.contractTradeJournalUseCase.AddNote(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, noteRequest.Content)
	h.respondWithTrade(ginContext, recordDto, err)
}

func (h *ContractTradeRecordHandler) WriteReview(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var reviewRequest ContractTradeReviewRequest
	if err := ginContext.ShouldBindJSON(&reviewRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	recordDto, err := h.contractTradeJournalUseCase.WriteReview(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, reviewRequest.ToWriteDto())
	h.respondWithTrade(ginContext, recordDto, err)
}

func (h *ContractTradeRecordHandler) AssignSetupTags(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	var setupTagsRequest ContractTradeSetupTagsRequest
	if err := ginContext.ShouldBindJSON(&setupTagsRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	recordDto, err := h.contractTradeJournalUseCase.AssignSetupTags(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, setupTagsRequest.SetupTagIDs)
	h.respondWithTrade(ginContext, recordDto, err)
}

func (h *ContractTradeRecordHandler) CompareWithBacktest(ginContext *gin.Context) {
	tradingStrategyID, idIsReadable := h.readID(ginContext, "id")
	if !idIsReadable {
		return
	}

	comparisonDto, err := h.contractTradeLiveComparisonUseCase.CompareWithBacktest(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), tradingStrategyID)
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, comparisonDto)
}

func (h *ContractTradeRecordHandler) respondWithTrade(
	ginContext *gin.Context, recordDto ContractTradeRecordDto, err error,
) {
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, recordDto)
}

// readID answers a bad request itself for zero, unreadable or wider-than-column identifiers; false means the response
// was already sent.
func (h *ContractTradeRecordHandler) readID(ginContext *gin.Context, name string) (uint, bool) {
	id, err := strconv.ParseUint(ginContext.Param(name), 10, strconv.IntSize)
	if err != nil || id == 0 || id > math.MaxInt64 {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "識別碼必須是正整數"})
		return 0, false
	}

	return uint(id), true
}

func (h *ContractTradeRecordHandler) respondWithError(ginContext *gin.Context, err error) {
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

func (c ContractTradeRecordRequest) ToWriteDto() ContractTradeRecordWriteDto {
	return ContractTradeRecordWriteDto{
		Symbol:                c.Symbol,
		Direction:             c.Direction,
		Leverage:              c.Leverage.ToDecimal(),
		FirstEntryFill:        c.FirstEntryFill.ToWriteDto(),
		Plan:                  c.Plan.ToWriteDto(),
		TradingStrategyID:     c.TradingStrategyID,
		SetupTagIDs:           c.SetupTagIDs,
		JournalLinkIdentifier: c.JournalLinkIdentifier,
		AdditionalFills:       ContractTradeFillBatchRequest{Fills: c.AdditionalFills}.ToWriteDtos(),
	}
}

// ContractTradeFillBatchRequest carries several fills that are stored together or not at all.
type ContractTradeFillBatchRequest struct {
	Fills []ContractTradeFillRequest `json:"fills"`
}

func (c ContractTradeFillBatchRequest) ToWriteDtos() []ContractTradeFillWriteDto {
	fillDtos := make([]ContractTradeFillWriteDto, 0, len(c.Fills))
	for _, fillRequest := range c.Fills {
		fillDtos = append(fillDtos, fillRequest.ToWriteDto())
	}

	return fillDtos
}

// ContractTradeFillRequest is one entry or exit of a contract trade.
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

func (c ContractTradeFillRequest) ToWriteDto() ContractTradeFillWriteDto {
	return ContractTradeFillWriteDto{
		Kind:      c.Kind,
		FilledAt:  c.FilledAt,
		Price:     c.Price.ToDecimal(),
		Quantity:  c.Quantity.ToDecimal(),
		Liquidity: c.Liquidity,
		Fee:       c.Fee.ToNullDecimal(),
	}
}

// ContractTradePlanRequest is what the person meant to do; it replaces the whole plan.
type ContractTradePlanRequest struct {
	PlannedStopLossPrice   submitteddecimal.OptionalSubmittedDecimalVo `json:"plannedStopLossPrice"`
	PlannedTakeProfitPrice submitteddecimal.OptionalSubmittedDecimalVo `json:"plannedTakeProfitPrice"`
	EntryReason            string                                      `json:"entryReason"`
	Confidence             *int                                        `json:"confidence"`
}

func (c ContractTradePlanRequest) ToWriteDto() TradePlanWriteDto {
	return TradePlanWriteDto{
		PlannedStopLossPrice:   c.PlannedStopLossPrice.ToNullDecimal(),
		PlannedTakeProfitPrice: c.PlannedTakeProfitPrice.ToNullDecimal(),
		EntryReason:            c.EntryReason,
		Confidence:             c.Confidence,
	}
}

// ContractTradeNoteRequest is a remark added while the trade goes on; notes are only ever added.
type ContractTradeNoteRequest struct {
	Content string `json:"content"`
}

// ContractTradeReviewRequest is how the person looks back on a closed trade.
type ContractTradeReviewRequest struct {
	WentWell       string `json:"wentWell"`
	WentWrong      string `json:"wentWrong"`
	NextTime       string `json:"nextTime"`
	ExecutionScore int    `json:"executionScore"`
	MistakeTagIDs  []uint `json:"mistakeTagIds"`
}

func (c ContractTradeReviewRequest) ToWriteDto() TradeReviewWriteDto {
	return TradeReviewWriteDto(c)
}

// ContractTradeSetupTagsRequest replaces the setup tags of a trade.
type ContractTradeSetupTagsRequest struct {
	SetupTagIDs []uint `json:"setupTagIds"`
}
