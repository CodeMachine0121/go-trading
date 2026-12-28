package contractkcandle

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// Deps is what the contract K-candle feature needs of the rest of the program.
type Deps struct {
	KCandles               IContractKCandleRepository
	SummaryDays            IContractKCandleSummaryDayRepository
	HistorySyncRuns        IContractKCandleHistorySyncRunRepository
	MarketData             IContractMarketDataProxy
	TradingSymbols         IContractTradingSymbolReader
	TradingSymbolRegistrar IContractTradingSymbolRegistrar
	// PositionStatistics is asked to fill in position statistics after a history sync.
	PositionStatistics *contractmarketdata.ContractPositionStatisticUseCase

	Now     func() time.Time
	Sleep   func(time.Duration)
	Markets market.MarketCatalogDomain
	// ReplicaName marks the history syncs this replica runs.
	ReplicaName string

	QueryMaxResults               int
	RoundCandleCount              int
	BackfillLookback              time.Duration
	HistorySyncMaxLookbackDays    int
	HistorySyncMaxConcurrentSyncs int

	RequiresSignIn gin.HandlerFunc
}

// Feature is what the contract K-candle feature offers to the others.
type Feature struct {
	// UseCase is shared with the contract bots, which quote the newest candle as the reference price.
	UseCase   *ContractKCandleUseCase
	Ingestion *ContractKCandleIngestionUseCase
	// SummaryFlight is shared by the chart series, the indicators and the summary round, so that concurrent reads of a
	// day not merged yet merge it once.
	SummaryFlight *kcandle.KCandleSummaryFlight[ContractKCandleSummaryDay]
}

// Register builds the feature once and registers its routes. Contracts stay apart from spot all the way from the venue
// to the store: the same code is a different product at each venue, and one shared table would let them overwrite each
// other.
func Register(router gin.IRouter, deps Deps) Feature {
	summaryFlight := kcandle.NewKCandleSummaryFlight[ContractKCandleSummaryDay]()
	feature := Feature{
		UseCase: NewContractKCandleUseCase(deps.KCandles, deps.SummaryDays, deps.TradingSymbolRegistrar,
			deps.Now, deps.Markets, deps.QueryMaxResults, summaryFlight),
		Ingestion: NewContractKCandleIngestionUseCase(deps.KCandles, deps.HistorySyncRuns, deps.TradingSymbols,
			deps.MarketData, deps.Now, deps.Sleep, deps.Markets, deps.RoundCandleCount, deps.BackfillLookback,
			deps.PositionStatistics, deps.HistorySyncMaxConcurrentSyncs, deps.ReplicaName),
		SummaryFlight: summaryFlight,
	}

	contractKCandleHandler := NewContractKCandleHandler(feature.UseCase)
	router.POST("/contract-k-candles", deps.RequiresSignIn, contractKCandleHandler.CreateContractKCandle)
	router.GET("/contract-k-candles", deps.RequiresSignIn, contractKCandleHandler.GetContractKCandlesInRange)
	router.GET("/contract-k-candles/series", deps.RequiresSignIn, contractKCandleHandler.GetContractKCandleSeries)
	router.POST("/contract-k-candles/backfill", deps.RequiresSignIn,
		NewContractKCandleBackfillHandler(feature.Ingestion).CatchUpSymbol)
	historySyncHandler := NewContractKCandleHistorySyncHandler(feature.Ingestion, deps.HistorySyncMaxLookbackDays)
	// Before :symbol/:openTime, which would otherwise take history for a symbol.
	router.POST("/contract-k-candles/history", deps.RequiresSignIn, historySyncHandler.StartSymbolHistorySync)
	router.GET("/contract-k-candles/history/:id", deps.RequiresSignIn, historySyncHandler.GetSymbolHistorySync)
	router.GET("/contract-k-candles/:symbol/:openTime", deps.RequiresSignIn, contractKCandleHandler.GetContractKCandle)
	router.PUT("/contract-k-candles/:symbol/:openTime", deps.RequiresSignIn,
		contractKCandleHandler.UpdateContractKCandle)
	router.DELETE("/contract-k-candles/:symbol/:openTime", deps.RequiresSignIn,
		contractKCandleHandler.DeleteContractKCandle)

	return feature
}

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
func (contractKCandleRequest KCandleContractRequest) ToWriteDto(
	symbol string, openTime time.Time,
) ContractKCandleWriteDto {
	return ContractKCandleWriteDto{
		Symbol:              symbol,
		OpenTime:            openTime,
		Open:                contractKCandleRequest.Open.ToDecimal(),
		High:                contractKCandleRequest.High.ToDecimal(),
		Low:                 contractKCandleRequest.Low.ToDecimal(),
		Close:               contractKCandleRequest.Close.ToDecimal(),
		Volume:              contractKCandleRequest.Volume.ToDecimal(),
		QuoteVolume:         contractKCandleRequest.QuoteVolume.ToNullDecimal(),
		TakerBuyBaseVolume:  contractKCandleRequest.TakerBuyBaseVolume.ToNullDecimal(),
		TakerBuyQuoteVolume: contractKCandleRequest.TakerBuyQuoteVolume.ToNullDecimal(),
		TradeCount:          contractKCandleRequest.TradeCount,
		MarkOpen:            contractKCandleRequest.MarkOpen.ToNullDecimal(),
		MarkHigh:            contractKCandleRequest.MarkHigh.ToNullDecimal(),
		MarkLow:             contractKCandleRequest.MarkLow.ToNullDecimal(),
		MarkClose:           contractKCandleRequest.MarkClose.ToNullDecimal(),
		IndexOpen:           contractKCandleRequest.IndexOpen.ToNullDecimal(),
		IndexHigh:           contractKCandleRequest.IndexHigh.ToNullDecimal(),
		IndexLow:            contractKCandleRequest.IndexLow.ToNullDecimal(),
		IndexClose:          contractKCandleRequest.IndexClose.ToNullDecimal(),
		PremiumIndexOpen:    contractKCandleRequest.PremiumIndexOpen.ToNullDecimal(),
		PremiumIndexHigh:    contractKCandleRequest.PremiumIndexHigh.ToNullDecimal(),
		PremiumIndexLow:     contractKCandleRequest.PremiumIndexLow.ToNullDecimal(),
		PremiumIndexClose:   contractKCandleRequest.PremiumIndexClose.ToNullDecimal(),
	}
}

type ContractKCandleHandler struct {
	contractKCandleUseCase *ContractKCandleUseCase
}

func NewContractKCandleHandler(
	contractKCandleUseCase *ContractKCandleUseCase,
) *ContractKCandleHandler {
	return &ContractKCandleHandler{contractKCandleUseCase: contractKCandleUseCase}
}

// CreateContractKCandle handles POST /contract-k-candles.
func (contractKCandleHandler *ContractKCandleHandler) CreateContractKCandle(
	ginContext *gin.Context,
) {
	var contractRequest KCandleContractRequest

	if bindError := ginContext.ShouldBindJSON(&contractRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})

		return
	}

	contractDto, saveError := contractKCandleHandler.contractKCandleUseCase.
		SaveContractKCandle(ginContext.Request.Context(),
			contractRequest.ToWriteDto(contractRequest.Symbol, contractRequest.OpenTime))
	if saveError != nil {
		contractKCandleHandler.respondWithError(ginContext, saveError)

		return
	}

	ginContext.JSON(http.StatusOK, contractDto)
}

// GetContractKCandlesInRange handles GET /contract-k-candles.
func (contractKCandleHandler *ContractKCandleHandler) GetContractKCandlesInRange(
	ginContext *gin.Context,
) {
	startTime, startTimeIsReadable := contractKCandleHandler.readTime(
		ginContext, "startTime", ginContext.Query("startTime"))
	if !startTimeIsReadable {
		return
	}

	endTime, endTimeIsReadable := contractKCandleHandler.readTime(
		ginContext, "endTime", ginContext.Query("endTime"))
	if !endTimeIsReadable {
		return
	}

	contractDtos, findError := contractKCandleHandler.contractKCandleUseCase.
		GetContractKCandlesInRange(ginContext.Request.Context(), kcandle.KCandleQueryDto{
			Symbol:    ginContext.Query("symbol"),
			StartTime: startTime,
			EndTime:   endTime,
		})
	if findError != nil {
		contractKCandleHandler.respondWithError(ginContext, findError)

		return
	}

	ginContext.JSON(http.StatusOK, contractDtos)
}

// GetContractKCandleSeries handles GET /contract-k-candles/series with the same parameters as the spot series.
func (contractKCandleHandler *ContractKCandleHandler) GetContractKCandleSeries(
	ginContext *gin.Context,
) {
	startTime, startTimeIsReadable := contractKCandleHandler.readTime(
		ginContext, "startTime", ginContext.Query("startTime"))
	if !startTimeIsReadable {
		return
	}

	endTime, endTimeIsReadable := contractKCandleHandler.readTime(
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

	seriesDto, findError := contractKCandleHandler.contractKCandleUseCase.
		GetContractKCandleSeries(ginContext.Request.Context(), kcandle.KCandleSeriesQueryDto{
			Symbol:                 ginContext.Query("symbol"),
			StartTime:              startTime,
			EndTime:                endTime,
			Interval:               ginContext.Query("interval"),
			DisplayableCandleCount: displayableCandleCount,
		})
	if findError != nil {
		contractKCandleHandler.respondWithError(ginContext, findError)

		return
	}

	ginContext.JSON(http.StatusOK, seriesDto)
}

// GetContractKCandle handles GET /contract-k-candles/:symbol/:openTime.
func (contractKCandleHandler *ContractKCandleHandler) GetContractKCandle(
	ginContext *gin.Context,
) {
	openTime, openTimeIsReadable := contractKCandleHandler.readTime(
		ginContext, "openTime", ginContext.Param("openTime"))
	if !openTimeIsReadable {
		return
	}

	contractDto, findError := contractKCandleHandler.contractKCandleUseCase.
		GetContractKCandle(ginContext.Request.Context(), ginContext.Param("symbol"), openTime)
	if findError != nil {
		contractKCandleHandler.respondWithError(ginContext, findError)

		return
	}

	ginContext.JSON(http.StatusOK, contractDto)
}

// UpdateContractKCandle handles PUT /contract-k-candles/:symbol/:openTime.
func (contractKCandleHandler *ContractKCandleHandler) UpdateContractKCandle(
	ginContext *gin.Context,
) {
	symbol := ginContext.Param("symbol")

	openTime, openTimeIsReadable := contractKCandleHandler.readTime(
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

	contractDto, updateError := contractKCandleHandler.contractKCandleUseCase.
		UpdateContractKCandle(ginContext.Request.Context(),
			contractRequest.ToWriteDto(symbol, openTime))
	if updateError != nil {
		contractKCandleHandler.respondWithError(ginContext, updateError)

		return
	}

	ginContext.JSON(http.StatusOK, contractDto)
}

// DeleteContractKCandle handles DELETE /contract-k-candles/:symbol/:openTime; the same-named spot candle is untouched.
func (contractKCandleHandler *ContractKCandleHandler) DeleteContractKCandle(
	ginContext *gin.Context,
) {
	openTime, openTimeIsReadable := contractKCandleHandler.readTime(
		ginContext, "openTime", ginContext.Param("openTime"))
	if !openTimeIsReadable {
		return
	}

	deleteError := contractKCandleHandler.contractKCandleUseCase.DeleteContractKCandle(
		ginContext.Request.Context(), ginContext.Param("symbol"), openTime)
	if deleteError != nil {
		contractKCandleHandler.respondWithError(ginContext, deleteError)

		return
	}

	ginContext.Status(http.StatusNoContent)
}

// readTime answers a bad request itself when the RFC3339 time is unreadable; false means the response was already sent.
func (contractKCandleHandler *ContractKCandleHandler) readTime(
	ginContext *gin.Context, name string, value string,
) (time.Time, bool) {
	parsedTime, parseError := time.Parse(time.RFC3339, value)
	if parseError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": name + " 必須為 RFC3339 格式的時間"})

		return time.Time{}, false
	}

	return parsedTime, true
}

func (contractKCandleHandler *ContractKCandleHandler) respondWithError(
	ginContext *gin.Context, respondedError error,
) {
	if errors.Is(respondedError, ErrContractKCandleValidation) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": respondedError.Error()})

		return
	}
	if errors.Is(respondedError, ErrContractKCandleNotFound) {
		ginContext.JSON(http.StatusNotFound, gin.H{"message": respondedError.Error()})

		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": respondedError.Error()})
}
