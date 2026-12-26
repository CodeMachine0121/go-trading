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

type TradeJournalSettingHandler struct {
	tradeJournalSettingApplication *TradeJournalSettingApplication
}

func NewTradeJournalSettingHandler(
	tradeJournalSettingApplication *TradeJournalSettingApplication,
) *TradeJournalSettingHandler {
	return &TradeJournalSettingHandler{tradeJournalSettingApplication: tradeJournalSettingApplication}
}

func (settingHandler *TradeJournalSettingHandler) GetSetting(ginContext *gin.Context) {
	settingDto, err := settingHandler.tradeJournalSettingApplication.GetSetting(
		ginContext.Request.Context(), user.CurrentUserID(ginContext))
	if err != nil {
		settingHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, settingDto)
}

func (settingHandler *TradeJournalSettingHandler) SaveFeeRates(ginContext *gin.Context) {
	var settingRequest TradeJournalSettingRequest
	if bindError := ginContext.ShouldBindJSON(&settingRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	settingDto, err := settingHandler.tradeJournalSettingApplication.SaveFeeRates(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), settingRequest.ToWriteDto())
	if err != nil {
		settingHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, settingDto)
}

func (settingHandler *TradeJournalSettingHandler) ListTags(ginContext *gin.Context) {
	tagDtos, err := settingHandler.tradeJournalSettingApplication.ListTags(
		ginContext.Request.Context(), user.CurrentUserID(ginContext))
	if err != nil {
		settingHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, tagDtos)
}

func (settingHandler *TradeJournalSettingHandler) CreateTag(ginContext *gin.Context) {
	var tagRequest TradeTagRequest
	if bindError := ginContext.ShouldBindJSON(&tagRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	tagDto, err := settingHandler.tradeJournalSettingApplication.CreateTag(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), tagRequest.ToWriteDto())
	if err != nil {
		settingHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusCreated, tagDto)
}

func (settingHandler *TradeJournalSettingHandler) RenameTag(ginContext *gin.Context) {
	id, idIsReadable := settingHandler.readID(ginContext)
	if !idIsReadable {
		return
	}

	var renameRequest TradeTagRenameRequest
	if bindError := ginContext.ShouldBindJSON(&renameRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	tagDto, err := settingHandler.tradeJournalSettingApplication.RenameTag(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id, renameRequest.Name)
	if err != nil {
		settingHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, tagDto)
}

func (settingHandler *TradeJournalSettingHandler) DeleteTag(ginContext *gin.Context) {
	id, idIsReadable := settingHandler.readID(ginContext)
	if !idIsReadable {
		return
	}

	if err := settingHandler.tradeJournalSettingApplication.DeleteTag(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), id); err != nil {
		settingHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

func (settingHandler *TradeJournalSettingHandler) readID(ginContext *gin.Context) (uint, bool) {
	id, parseError := strconv.ParseUint(ginContext.Param("id"), 10, strconv.IntSize)
	if parseError != nil || id == 0 || id > math.MaxInt64 {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "標籤識別碼必須是正整數"})
		return 0, false
	}

	return uint(id), true
}

func (settingHandler *TradeJournalSettingHandler) respondWithError(ginContext *gin.Context, err error) {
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

func (settingRequest TradeJournalSettingRequest) ToWriteDto() TradeJournalSettingWriteDto {
	return TradeJournalSettingWriteDto{
		MakerFeeRate: settingRequest.MakerFeeRate.ToNullDecimal(),
		TakerFeeRate: settingRequest.TakerFeeRate.ToNullDecimal(),
	}
}

type TradeTagRequest struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

func (tagRequest TradeTagRequest) ToWriteDto() TradeTagWriteDto {
	return TradeTagWriteDto(tagRequest)
}

type TradeTagRenameRequest struct {
	Name string `json:"name"`
}
