package kcandle

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// KCandleRequest's body symbol and open time must match the path on update.
type KCandleRequest struct {
	Symbol              string                                      `json:"symbol"`
	OpenTime            time.Time                                   `json:"openTime"`
	Open                submitteddecimal.SubmittedDecimalVo         `json:"open"`
	High                submitteddecimal.SubmittedDecimalVo         `json:"high"`
	Low                 submitteddecimal.SubmittedDecimalVo         `json:"low"`
	Close               submitteddecimal.SubmittedDecimalVo         `json:"close"`
	Volume              submitteddecimal.SubmittedDecimalVo         `json:"volume"`
	QuoteVolume         submitteddecimal.OptionalSubmittedDecimalVo `json:"quoteVolume"`
	TakerBuyBaseVolume  submitteddecimal.OptionalSubmittedDecimalVo `json:"takerBuyBaseVolume"`
	TakerBuyQuoteVolume submitteddecimal.OptionalSubmittedDecimalVo `json:"takerBuyQuoteVolume"`
}

// ToWriteDto takes the candle identity from the arguments rather than the body.
func (kCandleRequest KCandleRequest) ToWriteDto(symbol string, openTime time.Time) KCandleWriteDto {
	return KCandleWriteDto{
		Symbol:              symbol,
		OpenTime:            openTime,
		Open:                kCandleRequest.Open.ToDecimal(),
		High:                kCandleRequest.High.ToDecimal(),
		Low:                 kCandleRequest.Low.ToDecimal(),
		Close:               kCandleRequest.Close.ToDecimal(),
		Volume:              kCandleRequest.Volume.ToDecimal(),
		QuoteVolume:         kCandleRequest.QuoteVolume.ToNullDecimal(),
		TakerBuyBaseVolume:  kCandleRequest.TakerBuyBaseVolume.ToNullDecimal(),
		TakerBuyQuoteVolume: kCandleRequest.TakerBuyQuoteVolume.ToNullDecimal(),
	}
}

type KCandleController struct {
	kCandleApplication *KCandleApplication
}

func NewKCandleController(kCandleApplication *KCandleApplication) *KCandleController {
	return &KCandleController{kCandleApplication: kCandleApplication}
}

// CreateKCandle handles POST /k-candles.
func (kCandleController *KCandleController) CreateKCandle(ginContext *gin.Context) {
	var kCandleRequest KCandleRequest

	if bindError := ginContext.ShouldBindJSON(&kCandleRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	kCandleDto, err := kCandleController.kCandleApplication.SaveKCandle(ginContext.Request.Context(),
		kCandleRequest.ToWriteDto(kCandleRequest.Symbol, kCandleRequest.OpenTime))
	if err != nil {
		kCandleController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, kCandleDto)
}

// GetKCandlesInRange handles GET /k-candles.
func (kCandleController *KCandleController) GetKCandlesInRange(ginContext *gin.Context) {
	startTime, startTimeIsReadable := kCandleController.readTime(
		ginContext, "startTime", ginContext.Query("startTime"))
	if !startTimeIsReadable {
		return
	}

	endTime, endTimeIsReadable := kCandleController.readTime(ginContext, "endTime", ginContext.Query("endTime"))
	if !endTimeIsReadable {
		return
	}

	kCandleDtos, err := kCandleController.kCandleApplication.GetKCandlesInRange(ginContext.Request.Context(), KCandleQueryDto{
		Symbol:    ginContext.Query("symbol"),
		StartTime: startTime,
		EndTime:   endTime,
	})
	if err != nil {
		kCandleController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, kCandleDtos)
}

// GetKCandleSeries handles GET /k-candles/series.
func (kCandleController *KCandleController) GetKCandleSeries(ginContext *gin.Context) {
	startTime, startTimeIsReadable := kCandleController.readTime(
		ginContext, "startTime", ginContext.Query("startTime"))
	if !startTimeIsReadable {
		return
	}

	endTime, endTimeIsReadable := kCandleController.readTime(ginContext, "endTime", ginContext.Query("endTime"))
	if !endTimeIsReadable {
		return
	}

	displayableCandleCount, countIsReadable := kCandleController.readDisplayableCandleCount(ginContext)
	if !countIsReadable {
		return
	}

	kCandleSeriesDto, err := kCandleController.kCandleApplication.GetKCandleSeries(ginContext.Request.Context(), KCandleSeriesQueryDto{
		Symbol:                 ginContext.Query("symbol"),
		StartTime:              startTime,
		EndTime:                endTime,
		Interval:               ginContext.Query("interval"),
		DisplayableCandleCount: displayableCandleCount,
	})
	if err != nil {
		kCandleController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, kCandleSeriesDto)
}

// GetKCandle handles GET /k-candles/:symbol/:openTime.
func (kCandleController *KCandleController) GetKCandle(ginContext *gin.Context) {
	openTime, openTimeIsReadable := kCandleController.readTime(
		ginContext, "openTime", ginContext.Param("openTime"))
	if !openTimeIsReadable {
		return
	}

	kCandleDto, err := kCandleController.kCandleApplication.GetKCandle(ginContext.Request.Context(), ginContext.Param("symbol"), openTime)
	if err != nil {
		kCandleController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, kCandleDto)
}

// UpdateKCandle handles PUT /k-candles/:symbol/:openTime.
func (kCandleController *KCandleController) UpdateKCandle(ginContext *gin.Context) {
	symbol := ginContext.Param("symbol")

	openTime, openTimeIsReadable := kCandleController.readTime(
		ginContext, "openTime", ginContext.Param("openTime"))
	if !openTimeIsReadable {
		return
	}

	var kCandleRequest KCandleRequest

	if bindError := ginContext.ShouldBindJSON(&kCandleRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	movesSymbol := kCandleRequest.Symbol != "" && kCandleRequest.Symbol != symbol
	movesOpenTime := !kCandleRequest.OpenTime.IsZero() && !kCandleRequest.OpenTime.Equal(openTime)
	if movesSymbol || movesOpenTime {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "不得更換交易標的與起始時間"})
		return
	}

	kCandleDto, err := kCandleController.kCandleApplication.UpdateKCandle(ginContext.Request.Context(),
		kCandleRequest.ToWriteDto(symbol, openTime))
	if err != nil {
		kCandleController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, kCandleDto)
}

// DeleteKCandle handles DELETE /k-candles/:symbol/:openTime.
func (kCandleController *KCandleController) DeleteKCandle(ginContext *gin.Context) {
	openTime, openTimeIsReadable := kCandleController.readTime(
		ginContext, "openTime", ginContext.Param("openTime"))
	if !openTimeIsReadable {
		return
	}

	if err := kCandleController.kCandleApplication.DeleteKCandle(ginContext.Request.Context(), ginContext.Param("symbol"), openTime); err != nil {
		kCandleController.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

// readTime answers a bad request itself when the RFC3339 time is unreadable; false means the response was already sent.
func (kCandleController *KCandleController) readTime(
	ginContext *gin.Context, name string, value string,
) (time.Time, bool) {
	parsedTime, parseError := time.Parse(time.RFC3339, value)
	if parseError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": name + " 必須為 RFC3339 格式的時間"})
		return time.Time{}, false
	}

	return parsedTime, true
}

func (kCandleController *KCandleController) respondWithError(ginContext *gin.Context, err error) {
	if errors.Is(err, ErrKCandleValidation) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, ErrKCandleNotFound) {
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
}

// readDisplayableCandleCount returns nil when absent and rejects a non-integer here; a zero or negative number is left for the query's own validation.
func (kCandleController *KCandleController) readDisplayableCandleCount(
	ginContext *gin.Context,
) (*int, bool) {
	declaredCount := ginContext.Query("displayableCandleCount")
	if declaredCount == "" {
		return nil, true
	}

	displayableCandleCount, parseError := strconv.Atoi(declaredCount)
	if parseError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{
			"message": "displayableCandleCount 必須是整數",
			"field":   "displayableCandleCount",
		})

		return nil, false
	}

	return &displayableCandleCount, true
}
