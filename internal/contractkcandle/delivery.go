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
	KCandles               IKCandleContractRepository
	SummaryDays            IKCandleContractSummaryDayRepository
	HistorySyncRuns        IKCandleContractHistorySyncRunRepository
	MarketData             IContractMarketDataProxy
	TradingSymbols         IContractTradingSymbolReader
	TradingSymbolRegistrar IContractTradingSymbolRegistrar
	// PositionStatistics is asked to fill in position statistics after a history sync.
	PositionStatistics *contractmarketdata.ContractPositionStatisticService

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
	// Service is shared with the contract bots, which quote the newest candle as the reference price.
	Service          *KCandleContractService
	Ingestion        *KCandleContractIngestionApplication
	IngestionService *ContractKCandleIngestionService
	// SummaryFlight is shared by the chart series, the indicators and the summary round, so that concurrent reads of a
	// day not merged yet merge it once.
	SummaryFlight *kcandle.KCandleSummaryFlight[KCandleContractSummaryDay]
}

// Register builds the feature once and registers its routes. Contracts stay apart from spot all the way from the venue
// to the store: the same code is a different product at each venue, and one shared table would let them overwrite each
// other.
func Register(router gin.IRouter, deps Deps) Feature {
	summaryFlight := kcandle.NewKCandleSummaryFlight[KCandleContractSummaryDay]()
	kCandleContractService := NewKCandleContractService(deps.KCandles, deps.SummaryDays, deps.TradingSymbolRegistrar,
		deps.Now, deps.Markets, deps.QueryMaxResults, summaryFlight)
	ingestionService := NewContractKCandleIngestionService(deps.KCandles, deps.HistorySyncRuns, deps.TradingSymbols,
		deps.MarketData, deps.Now, deps.Sleep, deps.Markets, deps.RoundCandleCount, deps.BackfillLookback,
		deps.PositionStatistics, deps.HistorySyncMaxConcurrentSyncs, deps.ReplicaName)
	feature := Feature{
		Service:          kCandleContractService,
		Ingestion:        NewKCandleContractIngestionApplication(ingestionService),
		IngestionService: ingestionService,
		SummaryFlight:    summaryFlight,
	}

	kCandleContractHandler := NewKCandleContractHandler(NewKCandleContractApplication(kCandleContractService))
	router.POST("/contract-k-candles", deps.RequiresSignIn, kCandleContractHandler.CreateKCandleContract)
	router.GET("/contract-k-candles", deps.RequiresSignIn, kCandleContractHandler.GetKCandleContractsInRange)
	router.GET("/contract-k-candles/series", deps.RequiresSignIn, kCandleContractHandler.GetKCandleContractSeries)
	router.POST("/contract-k-candles/backfill", deps.RequiresSignIn,
		NewKCandleContractBackfillHandler(feature.Ingestion).CatchUpSymbol)
	historySyncHandler := NewKCandleContractHistorySyncHandler(feature.Ingestion, deps.HistorySyncMaxLookbackDays)
	// Before :symbol/:openTime, which would otherwise take history for a symbol.
	router.POST("/contract-k-candles/history", deps.RequiresSignIn, historySyncHandler.StartSymbolHistorySync)
	router.GET("/contract-k-candles/history/:id", deps.RequiresSignIn, historySyncHandler.GetSymbolHistorySync)
	router.GET("/contract-k-candles/:symbol/:openTime", deps.RequiresSignIn, kCandleContractHandler.GetKCandleContract)
	router.PUT("/contract-k-candles/:symbol/:openTime", deps.RequiresSignIn,
		kCandleContractHandler.UpdateKCandleContract)
	router.DELETE("/contract-k-candles/:symbol/:openTime", deps.RequiresSignIn,
		kCandleContractHandler.DeleteKCandleContract)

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

type KCandleContractHandler struct {
	kCandleContractApplication *KCandleContractApplication
}

func NewKCandleContractHandler(
	kCandleContractApplication *KCandleContractApplication,
) *KCandleContractHandler {
	return &KCandleContractHandler{kCandleContractApplication: kCandleContractApplication}
}

// CreateKCandleContract handles POST /contract-k-candles.
func (kCandleContractHandler *KCandleContractHandler) CreateKCandleContract(
	ginContext *gin.Context,
) {
	var contractRequest KCandleContractRequest

	if bindError := ginContext.ShouldBindJSON(&contractRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})

		return
	}

	contractDto, saveError := kCandleContractHandler.kCandleContractApplication.
		SaveKCandleContract(ginContext.Request.Context(),
			contractRequest.ToWriteDto(contractRequest.Symbol, contractRequest.OpenTime))
	if saveError != nil {
		kCandleContractHandler.respondWithError(ginContext, saveError)

		return
	}

	ginContext.JSON(http.StatusOK, contractDto)
}

// GetKCandleContractsInRange handles GET /contract-k-candles.
func (kCandleContractHandler *KCandleContractHandler) GetKCandleContractsInRange(
	ginContext *gin.Context,
) {
	startTime, startTimeIsReadable := kCandleContractHandler.readTime(
		ginContext, "startTime", ginContext.Query("startTime"))
	if !startTimeIsReadable {
		return
	}

	endTime, endTimeIsReadable := kCandleContractHandler.readTime(
		ginContext, "endTime", ginContext.Query("endTime"))
	if !endTimeIsReadable {
		return
	}

	contractDtos, findError := kCandleContractHandler.kCandleContractApplication.
		GetKCandleContractsInRange(ginContext.Request.Context(), kcandle.KCandleQueryDto{
			Symbol:    ginContext.Query("symbol"),
			StartTime: startTime,
			EndTime:   endTime,
		})
	if findError != nil {
		kCandleContractHandler.respondWithError(ginContext, findError)

		return
	}

	ginContext.JSON(http.StatusOK, contractDtos)
}

// GetKCandleContractSeries handles GET /contract-k-candles/series with the same parameters as the spot series.
func (kCandleContractHandler *KCandleContractHandler) GetKCandleContractSeries(
	ginContext *gin.Context,
) {
	startTime, startTimeIsReadable := kCandleContractHandler.readTime(
		ginContext, "startTime", ginContext.Query("startTime"))
	if !startTimeIsReadable {
		return
	}

	endTime, endTimeIsReadable := kCandleContractHandler.readTime(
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

	seriesDto, findError := kCandleContractHandler.kCandleContractApplication.
		GetKCandleContractSeries(ginContext.Request.Context(), kcandle.KCandleSeriesQueryDto{
			Symbol:                 ginContext.Query("symbol"),
			StartTime:              startTime,
			EndTime:                endTime,
			Interval:               ginContext.Query("interval"),
			DisplayableCandleCount: displayableCandleCount,
		})
	if findError != nil {
		kCandleContractHandler.respondWithError(ginContext, findError)

		return
	}

	ginContext.JSON(http.StatusOK, seriesDto)
}

// GetKCandleContract handles GET /contract-k-candles/:symbol/:openTime.
func (kCandleContractHandler *KCandleContractHandler) GetKCandleContract(
	ginContext *gin.Context,
) {
	openTime, openTimeIsReadable := kCandleContractHandler.readTime(
		ginContext, "openTime", ginContext.Param("openTime"))
	if !openTimeIsReadable {
		return
	}

	contractDto, findError := kCandleContractHandler.kCandleContractApplication.
		GetKCandleContract(ginContext.Request.Context(), ginContext.Param("symbol"), openTime)
	if findError != nil {
		kCandleContractHandler.respondWithError(ginContext, findError)

		return
	}

	ginContext.JSON(http.StatusOK, contractDto)
}

// UpdateKCandleContract handles PUT /contract-k-candles/:symbol/:openTime.
func (kCandleContractHandler *KCandleContractHandler) UpdateKCandleContract(
	ginContext *gin.Context,
) {
	symbol := ginContext.Param("symbol")

	openTime, openTimeIsReadable := kCandleContractHandler.readTime(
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

	contractDto, updateError := kCandleContractHandler.kCandleContractApplication.
		UpdateKCandleContract(ginContext.Request.Context(),
			contractRequest.ToWriteDto(symbol, openTime))
	if updateError != nil {
		kCandleContractHandler.respondWithError(ginContext, updateError)

		return
	}

	ginContext.JSON(http.StatusOK, contractDto)
}

// DeleteKCandleContract handles DELETE /contract-k-candles/:symbol/:openTime; the same-named spot candle is untouched.
func (kCandleContractHandler *KCandleContractHandler) DeleteKCandleContract(
	ginContext *gin.Context,
) {
	openTime, openTimeIsReadable := kCandleContractHandler.readTime(
		ginContext, "openTime", ginContext.Param("openTime"))
	if !openTimeIsReadable {
		return
	}

	deleteError := kCandleContractHandler.kCandleContractApplication.DeleteKCandleContract(
		ginContext.Request.Context(), ginContext.Param("symbol"), openTime)
	if deleteError != nil {
		kCandleContractHandler.respondWithError(ginContext, deleteError)

		return
	}

	ginContext.Status(http.StatusNoContent)
}

// readTime answers a bad request itself when the RFC3339 time is unreadable; false means the response was already sent.
func (kCandleContractHandler *KCandleContractHandler) readTime(
	ginContext *gin.Context, name string, value string,
) (time.Time, bool) {
	parsedTime, parseError := time.Parse(time.RFC3339, value)
	if parseError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": name + " 必須為 RFC3339 格式的時間"})

		return time.Time{}, false
	}

	return parsedTime, true
}

func (kCandleContractHandler *KCandleContractHandler) respondWithError(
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
