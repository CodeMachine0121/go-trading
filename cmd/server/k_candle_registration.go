package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
)

// kCandleDeps is what the K-candle feature needs of the rest of the program.
type kCandleDeps struct {
	foundation
	signInGuards
}

// kCandleFeature is what the K-candle feature offers to the others.
type kCandleFeature struct {
	application      *application.KCandleApplication
	service          *service.KCandleService
	ingestion        *application.KCandleIngestionApplication
	ingestionService *service.KCandleIngestionService
	summaryFlight    *service.KCandleSummaryFlight[entities.KCandleSummaryDay]
}

func (deps kCandleDeps) register(engine gin.IRouter) kCandleFeature {
	// Shared across chart series, interactive/bot indicators, and the summary job so concurrent missing-day reads coalesce.
	spotSummaryFlight := service.NewKCandleSummaryFlight[entities.KCandleSummaryDay]()

	kCandleService := service.NewKCandleService(
		deps.stored.kCandle,
		deps.stored.kCandleSummaryDay,
		deps.stored.tradingSymbol,
		deps.stored.tradingSymbol,
		deps.clock.Now,
		deps.markets,
		deps.settings.KCandleQueryMaxResults,
		spotSummaryFlight,
	)

	kCandleApplication := application.NewKCandleApplication(kCandleService)

	kCandleController := controller.NewKCandleController(kCandleApplication)

	engine.POST("/k-candles", deps.requiresSignIn, kCandleController.CreateKCandle)
	engine.GET("/k-candles", deps.requiresSignIn, kCandleController.GetKCandlesInRange)
	engine.GET("/k-candles/series", deps.requiresSignIn, kCandleController.GetKCandleSeries)
	engine.GET("/k-candles/:symbol/:openTime", deps.requiresSignIn, kCandleController.GetKCandle)
	engine.PUT("/k-candles/:symbol/:openTime", deps.requiresSignIn, kCandleController.UpdateKCandle)
	engine.DELETE("/k-candles/:symbol/:openTime", deps.requiresSignIn, kCandleController.DeleteKCandle)

	// 與背景工作共用同一份實例，否則「今天休市」會各記各的。
	kCandleIngestionService := service.NewKCandleIngestionService(
		deps.stored.kCandle,
		deps.stored.kCandleHistorySyncRun,
		deps.stored.tradingSymbol,
		deps.outside.marketData,
		deps.clock.Now,
		deps.clock.Sleep,
		deps.markets,
		deps.settings.Ingestion.RoundCandleCount,
		deps.settings.Ingestion.BackfillLookback,
		deps.settings.Ingestion.HistorySyncMaxConcurrentSyncs, deps.settings.Replica.Name,
	)
	kCandleIngestionApplication := application.NewKCandleIngestionApplication(kCandleIngestionService)

	engine.POST("/k-candles/backfill", deps.requiresSignIn,
		controller.NewKCandleBackfillController(kCandleIngestionApplication).CatchUpSymbol)

	// 歷史同步先回 202 與一筆輪次，因為長區間抓取要數千次請求，進度由下面的查詢路由取得。
	kCandleHistorySyncController := controller.NewKCandleHistorySyncController(
		kCandleIngestionApplication,
		deps.settings.Ingestion.HistorySyncMaxLookbackDays,
	)
	engine.POST("/k-candles/history", deps.requiresSignIn, kCandleHistorySyncController.StartSymbolHistorySync)
	engine.GET("/k-candles/history/:id", deps.requiresSignIn, kCandleHistorySyncController.GetSymbolHistorySync)

	return kCandleFeature{
		application:      kCandleApplication,
		service:          kCandleService,
		ingestion:        kCandleIngestionApplication,
		ingestionService: kCandleIngestionService,
		summaryFlight:    spotSummaryFlight,
	}
}
