package contractkcandle

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// KCandleContractRequest's body symbol and open time must match the path on update; the optional prices and trade count keep "left out" distinct from zero, and the domain refuses a missing one.
type KCandleContractRequest struct {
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
	TradeCount          *int64                                      `json:"tradeCount"`
	MarkOpen            submitteddecimal.OptionalSubmittedDecimalVo `json:"markOpen"`
	MarkHigh            submitteddecimal.OptionalSubmittedDecimalVo `json:"markHigh"`
	MarkLow             submitteddecimal.OptionalSubmittedDecimalVo `json:"markLow"`
	MarkClose           submitteddecimal.OptionalSubmittedDecimalVo `json:"markClose"`
	IndexOpen           submitteddecimal.OptionalSubmittedDecimalVo `json:"indexOpen"`
	IndexHigh           submitteddecimal.OptionalSubmittedDecimalVo `json:"indexHigh"`
	IndexLow            submitteddecimal.OptionalSubmittedDecimalVo `json:"indexLow"`
	IndexClose          submitteddecimal.OptionalSubmittedDecimalVo `json:"indexClose"`
	PremiumIndexOpen    submitteddecimal.OptionalSubmittedDecimalVo `json:"premiumIndexOpen"`
	PremiumIndexHigh    submitteddecimal.OptionalSubmittedDecimalVo `json:"premiumIndexHigh"`
	PremiumIndexLow     submitteddecimal.OptionalSubmittedDecimalVo `json:"premiumIndexLow"`
	PremiumIndexClose   submitteddecimal.OptionalSubmittedDecimalVo `json:"premiumIndexClose"`
}

// ToWriteDto takes the candle identity from the arguments rather than the body.
func (kCandleContractRequest KCandleContractRequest) ToWriteDto(
	symbol string, openTime time.Time,
) KCandleContractWriteDto {
	return KCandleContractWriteDto{
		Symbol:              symbol,
		OpenTime:            openTime,
		Open:                kCandleContractRequest.Open.ToDecimal(),
		High:                kCandleContractRequest.High.ToDecimal(),
		Low:                 kCandleContractRequest.Low.ToDecimal(),
		Close:               kCandleContractRequest.Close.ToDecimal(),
		Volume:              kCandleContractRequest.Volume.ToDecimal(),
		QuoteVolume:         kCandleContractRequest.QuoteVolume.ToNullDecimal(),
		TakerBuyBaseVolume:  kCandleContractRequest.TakerBuyBaseVolume.ToNullDecimal(),
		TakerBuyQuoteVolume: kCandleContractRequest.TakerBuyQuoteVolume.ToNullDecimal(),
		TradeCount:          kCandleContractRequest.TradeCount,
		MarkOpen:            kCandleContractRequest.MarkOpen.ToNullDecimal(),
		MarkHigh:            kCandleContractRequest.MarkHigh.ToNullDecimal(),
		MarkLow:             kCandleContractRequest.MarkLow.ToNullDecimal(),
		MarkClose:           kCandleContractRequest.MarkClose.ToNullDecimal(),
		IndexOpen:           kCandleContractRequest.IndexOpen.ToNullDecimal(),
		IndexHigh:           kCandleContractRequest.IndexHigh.ToNullDecimal(),
		IndexLow:            kCandleContractRequest.IndexLow.ToNullDecimal(),
		IndexClose:          kCandleContractRequest.IndexClose.ToNullDecimal(),
		PremiumIndexOpen:    kCandleContractRequest.PremiumIndexOpen.ToNullDecimal(),
		PremiumIndexHigh:    kCandleContractRequest.PremiumIndexHigh.ToNullDecimal(),
		PremiumIndexLow:     kCandleContractRequest.PremiumIndexLow.ToNullDecimal(),
		PremiumIndexClose:   kCandleContractRequest.PremiumIndexClose.ToNullDecimal(),
	}
}

type KCandleContractController struct {
	kCandleContractApplication *KCandleContractApplication
}

func NewKCandleContractController(
	kCandleContractApplication *KCandleContractApplication,
) *KCandleContractController {
	return &KCandleContractController{kCandleContractApplication: kCandleContractApplication}
}

// CreateKCandleContract handles POST /contract-k-candles.
func (kCandleContractController *KCandleContractController) CreateKCandleContract(
	ginContext *gin.Context,
) {
	var contractRequest KCandleContractRequest

	if bindError := ginContext.ShouldBindJSON(&contractRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})

		return
	}

	contractDto, saveError := kCandleContractController.kCandleContractApplication.
		SaveKCandleContract(ginContext.Request.Context(),
			contractRequest.ToWriteDto(contractRequest.Symbol, contractRequest.OpenTime))
	if saveError != nil {
		kCandleContractController.respondWithError(ginContext, saveError)

		return
	}

	ginContext.JSON(http.StatusOK, contractDto)
}

// GetKCandleContractsInRange handles GET /contract-k-candles.
func (kCandleContractController *KCandleContractController) GetKCandleContractsInRange(
	ginContext *gin.Context,
) {
	startTime, startTimeIsReadable := kCandleContractController.readTime(
		ginContext, "startTime", ginContext.Query("startTime"))
	if !startTimeIsReadable {
		return
	}

	endTime, endTimeIsReadable := kCandleContractController.readTime(
		ginContext, "endTime", ginContext.Query("endTime"))
	if !endTimeIsReadable {
		return
	}

	contractDtos, findError := kCandleContractController.kCandleContractApplication.
		GetKCandleContractsInRange(ginContext.Request.Context(), kcandle.KCandleQueryDto{
			Symbol:    ginContext.Query("symbol"),
			StartTime: startTime,
			EndTime:   endTime,
		})
	if findError != nil {
		kCandleContractController.respondWithError(ginContext, findError)

		return
	}

	ginContext.JSON(http.StatusOK, contractDtos)
}

// GetKCandleContractSeries handles GET /contract-k-candles/series with the same parameters as the spot series.
func (kCandleContractController *KCandleContractController) GetKCandleContractSeries(
	ginContext *gin.Context,
) {
	startTime, startTimeIsReadable := kCandleContractController.readTime(
		ginContext, "startTime", ginContext.Query("startTime"))
	if !startTimeIsReadable {
		return
	}

	endTime, endTimeIsReadable := kCandleContractController.readTime(
		ginContext, "endTime", ginContext.Query("endTime"))
	if !endTimeIsReadable {
		return
	}

	displayableCandleCount := (*int)(nil)
	if declaredCount := ginContext.Query("displayableCandleCount"); declaredCount != "" {
		parsedCount, parseError := strconv.Atoi(declaredCount)
		if parseError != nil {
			ginContext.JSON(http.StatusBadRequest, gin.H{
				"message": "displayableCandleCount 必須是整數",
				"field":   "displayableCandleCount",
			})

			return
		}
		displayableCandleCount = &parsedCount
	}

	seriesDto, findError := kCandleContractController.kCandleContractApplication.
		GetKCandleContractSeries(ginContext.Request.Context(), kcandle.KCandleSeriesQueryDto{
			Symbol:                 ginContext.Query("symbol"),
			StartTime:              startTime,
			EndTime:                endTime,
			Interval:               ginContext.Query("interval"),
			DisplayableCandleCount: displayableCandleCount,
		})
	if findError != nil {
		kCandleContractController.respondWithError(ginContext, findError)

		return
	}

	ginContext.JSON(http.StatusOK, seriesDto)
}

// GetKCandleContract handles GET /contract-k-candles/:symbol/:openTime.
func (kCandleContractController *KCandleContractController) GetKCandleContract(
	ginContext *gin.Context,
) {
	openTime, openTimeIsReadable := kCandleContractController.readTime(
		ginContext, "openTime", ginContext.Param("openTime"))
	if !openTimeIsReadable {
		return
	}

	contractDto, findError := kCandleContractController.kCandleContractApplication.
		GetKCandleContract(ginContext.Request.Context(), ginContext.Param("symbol"), openTime)
	if findError != nil {
		kCandleContractController.respondWithError(ginContext, findError)

		return
	}

	ginContext.JSON(http.StatusOK, contractDto)
}

// UpdateKCandleContract handles PUT /contract-k-candles/:symbol/:openTime.
func (kCandleContractController *KCandleContractController) UpdateKCandleContract(
	ginContext *gin.Context,
) {
	symbol := ginContext.Param("symbol")

	openTime, openTimeIsReadable := kCandleContractController.readTime(
		ginContext, "openTime", ginContext.Param("openTime"))
	if !openTimeIsReadable {
		return
	}

	var contractRequest KCandleContractRequest

	if bindError := ginContext.ShouldBindJSON(&contractRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})

		return
	}

	movesSymbol := contractRequest.Symbol != "" && contractRequest.Symbol != symbol
	movesOpenTime := !contractRequest.OpenTime.IsZero() && !contractRequest.OpenTime.Equal(openTime)
	if movesSymbol || movesOpenTime {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "不得更換交易標的與起始時間"})

		return
	}

	contractDto, updateError := kCandleContractController.kCandleContractApplication.
		UpdateKCandleContract(ginContext.Request.Context(),
			contractRequest.ToWriteDto(symbol, openTime))
	if updateError != nil {
		kCandleContractController.respondWithError(ginContext, updateError)

		return
	}

	ginContext.JSON(http.StatusOK, contractDto)
}

// DeleteKCandleContract handles DELETE /contract-k-candles/:symbol/:openTime; the same-named spot candle is untouched.
func (kCandleContractController *KCandleContractController) DeleteKCandleContract(
	ginContext *gin.Context,
) {
	openTime, openTimeIsReadable := kCandleContractController.readTime(
		ginContext, "openTime", ginContext.Param("openTime"))
	if !openTimeIsReadable {
		return
	}

	deleteError := kCandleContractController.kCandleContractApplication.DeleteKCandleContract(
		ginContext.Request.Context(), ginContext.Param("symbol"), openTime)
	if deleteError != nil {
		kCandleContractController.respondWithError(ginContext, deleteError)

		return
	}

	ginContext.Status(http.StatusNoContent)
}

// readTime answers a bad request itself when the RFC3339 time is unreadable; false means the response was already sent.
func (kCandleContractController *KCandleContractController) readTime(
	ginContext *gin.Context, name string, value string,
) (time.Time, bool) {
	parsedTime, parseError := time.Parse(time.RFC3339, value)
	if parseError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": name + " 必須為 RFC3339 格式的時間"})

		return time.Time{}, false
	}

	return parsedTime, true
}

func (kCandleContractController *KCandleContractController) respondWithError(
	ginContext *gin.Context, respondedError error,
) {
	if errors.Is(respondedError, ErrKCandleContractValidation) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": respondedError.Error()})

		return
	}
	if errors.Is(respondedError, ErrKCandleContractNotFound) {
		ginContext.JSON(http.StatusNotFound, gin.H{"message": respondedError.Error()})

		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": respondedError.Error()})
}
