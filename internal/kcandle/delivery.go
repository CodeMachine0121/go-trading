package kcandle

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// Deps is what the K-candle feature needs of the rest of the program.
type Deps struct {
	KCandles               IKCandleRepository
	SummaryDays            IKCandleSummaryDayRepository
	HistorySyncRuns        IKCandleHistorySyncRunRepository
	MarketData             IMarketDataProxy
	TradingSymbols         ITradingSymbolReader
	TradingSymbolRegistrar ITradingSymbolRegistrar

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

// Feature is what the K-candle feature offers to the others.
type Feature struct {
	Application *KCandleApplication
	Service     *KCandleService
	// Ingestion and IngestionService are the ones the routes use: a market presumed closed today has to be so for the
	// background round too.
	Ingestion        *KCandleIngestionApplication
	IngestionService *KCandleIngestionService
	// SummaryFlight is shared by the chart series, the indicators and the summary round, so that concurrent reads of a
	// day not merged yet merge it once.
	SummaryFlight *KCandleSummaryFlight[KCandleSummaryDay]
}

// Register builds the feature once and registers its routes.
func Register(router gin.IRouter, deps Deps) Feature {
	summaryFlight := NewKCandleSummaryFlight[KCandleSummaryDay]()
	kCandleService := NewKCandleService(deps.KCandles, deps.SummaryDays, deps.TradingSymbols,
		deps.TradingSymbolRegistrar, deps.Now, deps.Markets, deps.QueryMaxResults, summaryFlight)
	ingestionService := NewKCandleIngestionService(deps.KCandles, deps.HistorySyncRuns, deps.TradingSymbols,
		deps.MarketData, deps.Now, deps.Sleep, deps.Markets, deps.RoundCandleCount, deps.BackfillLookback,
		deps.HistorySyncMaxConcurrentSyncs, deps.ReplicaName)
	feature := Feature{
		Application:      NewKCandleApplication(kCandleService),
		Service:          kCandleService,
		Ingestion:        NewKCandleIngestionApplication(ingestionService),
		IngestionService: ingestionService,
		SummaryFlight:    summaryFlight,
	}

	kCandleHandler := NewKCandleHandler(feature.Application)
	router.POST("/k-candles", deps.RequiresSignIn, kCandleHandler.CreateKCandle)
	router.GET("/k-candles", deps.RequiresSignIn, kCandleHandler.GetKCandlesInRange)
	router.GET("/k-candles/series", deps.RequiresSignIn, kCandleHandler.GetKCandleSeries)
	router.GET("/k-candles/:symbol/:openTime", deps.RequiresSignIn, kCandleHandler.GetKCandle)
	router.PUT("/k-candles/:symbol/:openTime", deps.RequiresSignIn, kCandleHandler.UpdateKCandle)
	router.DELETE("/k-candles/:symbol/:openTime", deps.RequiresSignIn, kCandleHandler.DeleteKCandle)

	router.POST("/k-candles/backfill", deps.RequiresSignIn,
		NewKCandleBackfillHandler(feature.Ingestion).CatchUpSymbol)

	// A history sync answers 202 with its run at once, for a long stretch takes thousands of requests; the second route
	// tells how far it got.
	historySyncHandler := NewKCandleHistorySyncHandler(feature.Ingestion, deps.HistorySyncMaxLookbackDays)
	router.POST("/k-candles/history", deps.RequiresSignIn, historySyncHandler.StartSymbolHistorySync)
	router.GET("/k-candles/history/:id", deps.RequiresSignIn, historySyncHandler.GetSymbolHistorySync)

	return feature
}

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

type KCandleHandler struct {
	kCandleApplication *KCandleApplication
}

func NewKCandleHandler(kCandleApplication *KCandleApplication) *KCandleHandler {
	return &KCandleHandler{kCandleApplication: kCandleApplication}
}

// CreateKCandle handles POST /k-candles.
func (kCandleHandler *KCandleHandler) CreateKCandle(ginContext *gin.Context) {
	var kCandleRequest KCandleRequest

	if bindError := ginContext.ShouldBindJSON(&kCandleRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	kCandleDto, err := kCandleHandler.kCandleApplication.SaveKCandle(ginContext.Request.Context(),
		kCandleRequest.ToWriteDto(kCandleRequest.Symbol, kCandleRequest.OpenTime))
	if err != nil {
		kCandleHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, kCandleDto)
}

// GetKCandlesInRange handles GET /k-candles.
func (kCandleHandler *KCandleHandler) GetKCandlesInRange(ginContext *gin.Context) {
	startTime, startTimeIsReadable := kCandleHandler.readTime(
		ginContext, "startTime", ginContext.Query("startTime"))
	if !startTimeIsReadable {
		return
	}

	endTime, endTimeIsReadable := kCandleHandler.readTime(ginContext, "endTime", ginContext.Query("endTime"))
	if !endTimeIsReadable {
		return
	}

	kCandleDtos, err := kCandleHandler.kCandleApplication.GetKCandlesInRange(ginContext.Request.Context(), KCandleQueryDto{
		Symbol:    ginContext.Query("symbol"),
		StartTime: startTime,
		EndTime:   endTime,
	})
	if err != nil {
		kCandleHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, kCandleDtos)
}

// GetKCandleSeries handles GET /k-candles/series.
func (kCandleHandler *KCandleHandler) GetKCandleSeries(ginContext *gin.Context) {
	startTime, startTimeIsReadable := kCandleHandler.readTime(
		ginContext, "startTime", ginContext.Query("startTime"))
	if !startTimeIsReadable {
		return
	}

	endTime, endTimeIsReadable := kCandleHandler.readTime(ginContext, "endTime", ginContext.Query("endTime"))
	if !endTimeIsReadable {
		return
	}

	displayableCandleCount, countIsReadable := kCandleHandler.readDisplayableCandleCount(ginContext)
	if !countIsReadable {
		return
	}

	kCandleSeriesDto, err := kCandleHandler.kCandleApplication.GetKCandleSeries(ginContext.Request.Context(), KCandleSeriesQueryDto{
		Symbol:                 ginContext.Query("symbol"),
		StartTime:              startTime,
		EndTime:                endTime,
		Interval:               ginContext.Query("interval"),
		DisplayableCandleCount: displayableCandleCount,
	})
	if err != nil {
		kCandleHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, kCandleSeriesDto)
}

// GetKCandle handles GET /k-candles/:symbol/:openTime.
func (kCandleHandler *KCandleHandler) GetKCandle(ginContext *gin.Context) {
	openTime, openTimeIsReadable := kCandleHandler.readTime(
		ginContext, "openTime", ginContext.Param("openTime"))
	if !openTimeIsReadable {
		return
	}

	kCandleDto, err := kCandleHandler.kCandleApplication.GetKCandle(ginContext.Request.Context(), ginContext.Param("symbol"), openTime)
	if err != nil {
		kCandleHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, kCandleDto)
}

// UpdateKCandle handles PUT /k-candles/:symbol/:openTime.
func (kCandleHandler *KCandleHandler) UpdateKCandle(ginContext *gin.Context) {
	symbol := ginContext.Param("symbol")

	openTime, openTimeIsReadable := kCandleHandler.readTime(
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

	kCandleDto, err := kCandleHandler.kCandleApplication.UpdateKCandle(ginContext.Request.Context(),
		kCandleRequest.ToWriteDto(symbol, openTime))
	if err != nil {
		kCandleHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusOK, kCandleDto)
}

// DeleteKCandle handles DELETE /k-candles/:symbol/:openTime.
func (kCandleHandler *KCandleHandler) DeleteKCandle(ginContext *gin.Context) {
	openTime, openTimeIsReadable := kCandleHandler.readTime(
		ginContext, "openTime", ginContext.Param("openTime"))
	if !openTimeIsReadable {
		return
	}

	if err := kCandleHandler.kCandleApplication.DeleteKCandle(ginContext.Request.Context(), ginContext.Param("symbol"), openTime); err != nil {
		kCandleHandler.respondWithError(ginContext, err)
		return
	}

	ginContext.Status(http.StatusNoContent)
}

// readTime answers a bad request itself when the RFC3339 time is unreadable; false means the response was already sent.
func (kCandleHandler *KCandleHandler) readTime(
	ginContext *gin.Context, name string, value string,
) (time.Time, bool) {
	parsedTime, parseError := time.Parse(time.RFC3339, value)
	if parseError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": name + " 必須為 RFC3339 格式的時間"})
		return time.Time{}, false
	}

	return parsedTime, true
}

func (kCandleHandler *KCandleHandler) respondWithError(ginContext *gin.Context, err error) {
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
func (kCandleHandler *KCandleHandler) readDisplayableCandleCount(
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
