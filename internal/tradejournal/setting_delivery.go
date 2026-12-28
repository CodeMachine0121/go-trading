package tradejournal

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// TradeJournalSettingHandler serves /users/me/trade-journal-settings and /users/me/trade-tags.
type TradeJournalSettingHandler struct {
	tradeJournalSettingUseCase *TradeJournalSettingUseCase
}

func NewTradeJournalSettingHandler(
	tradeJournalSettingUseCase *TradeJournalSettingUseCase,
) *TradeJournalSettingHandler {
	return &TradeJournalSettingHandler{tradeJournalSettingUseCase: tradeJournalSettingUseCase}
}

func (h *TradeJournalSettingHandler) GetSetting(ginContext *gin.Context) {
	settingDto, err := h.tradeJournalSettingUseCase.GetSetting(
		ginContext.Request.Context(), user.CurrentUserID(ginContext))
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, settingDto)
}

func (h *TradeJournalSettingHandler) SaveFeeRates(ginContext *gin.Context) {
	var settingRequest TradeJournalSettingRequest
	if err := ginContext.ShouldBindJSON(&settingRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	settingDto, err := h.tradeJournalSettingUseCase.SaveFeeRates(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), settingRequest.ToWriteDto())
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, settingDto)
}

func (h *TradeJournalSettingHandler) ListTags(ginContext *gin.Context) {
	tagDtos, err := h.tradeJournalSettingUseCase.ListTags(
		ginContext.Request.Context(), user.CurrentUserID(ginContext))
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, tagDtos)
}

func (h *TradeJournalSettingHandler) CreateTag(ginContext *gin.Context) {
	var tagRequest TradeTagRequest
	if err := ginContext.ShouldBindJSON(&tagRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	tagDto, err := h.tradeJournalSettingUseCase.CreateTag(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), tagRequest.ToWriteDto())
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusCreated, tagDto)
}

func (h *TradeJournalSettingHandler) RenameTag(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext)
	if !idIsReadable {
		return
	}

	var renameRequest TradeTagRenameRequest
	if err := ginContext.ShouldBindJSON(&renameRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})
		return
	}

	tagDto, err := h.tradeJournalSettingUseCase.RenameTag(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, renameRequest.Name)
	if err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, tagDto)
}

func (h *TradeJournalSettingHandler) DeleteTag(ginContext *gin.Context) {
	id, idIsReadable := h.readID(ginContext)
	if !idIsReadable {
		return
	}

	if err := h.tradeJournalSettingUseCase.DeleteTag(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id); err != nil {
		h.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

func (h *TradeJournalSettingHandler) readID(ginContext *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(ginContext.Param("id"), 10, strconv.IntSize)
	if err != nil || id == 0 || id > math.MaxInt64 {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "標籤識別碼必須是正整數"})
		return 0, false
	}

	return uint(id), true
}

func (h *TradeJournalSettingHandler) respondWithError(ginContext *gin.Context, err error) {
	if errors.Is(err, ErrTradeJournalSettingValidation) || errors.Is(err, ErrTradeTagValidation) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, ErrTradeTagNotFound) {
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, ErrTradeTagNameConflict) || errors.Is(err, ErrTradeTagInUse) {
		ginContext.JSON(http.StatusConflict, gin.H{"message": err.Error()})
		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
}

// TradeJournalSettingRequest rates are percentages; null clears a rate.
type TradeJournalSettingRequest struct {
	MakerFeeRate submitteddecimal.OptionalSubmittedDecimalVo `json:"makerFeeRate"`
	TakerFeeRate submitteddecimal.OptionalSubmittedDecimalVo `json:"takerFeeRate"`
}

func (t TradeJournalSettingRequest) ToWriteDto() TradeJournalSettingWriteDto {
	return TradeJournalSettingWriteDto{
		MakerFeeRate: t.MakerFeeRate.ToNullDecimal(),
		TakerFeeRate: t.TakerFeeRate.ToNullDecimal(),
	}
}

// TradeTagRequest is a new tag; its kind cannot be changed afterwards.
type TradeTagRequest struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

func (t TradeTagRequest) ToWriteDto() TradeTagWriteDto {
	return TradeTagWriteDto(t)
}

// TradeTagRenameRequest gives a tag another name; trades that carry it follow.
type TradeTagRenameRequest struct {
	Name string `json:"name"`
}
