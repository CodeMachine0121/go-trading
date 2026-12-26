package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// contractKCandleDeps is what the contract K-candle feature needs of the rest of the program.
type contractKCandleDeps struct {
	foundation
	signInGuards
	// contractMarketData is asked to fill in position statistics after a history sync.
	contractMarketData contractmarketdata.Feature
}

// contractKCandleFeature is what the contract K-candle feature offers to the others.
type contractKCandleFeature struct {
	service          *service.KCandleContractService
	ingestion        *application.KCandleContractIngestionApplication
	ingestionService *service.ContractKCandleIngestionService
	summaryFlight    *kcandle.KCandleSummaryFlight[entities.KCandleContractSummaryDay]
}

// register keeps contracts apart from spot all the way from the venue to the store: the same code is a different product
// at each venue, and one shared table would let them overwrite each other.
func (deps contractKCandleDeps) register(engine gin.IRouter) contractKCandleFeature {
	// Shared across chart series, interactive/bot indicators, and the summary job so concurrent missing-day reads coalesce.
	contractSummaryFlight := kcandle.NewKCandleSummaryFlight[entities.KCandleContractSummaryDay]()

	contractKCandleIngestionService := service.NewContractKCandleIngestionService(
		deps.stored.kCandleContract,
		deps.stored.kCandleContractHistorySyncRun,
		deps.stored.contractTradingSymbol,
		deps.outside.contractMarketData,
		deps.clock.Now, deps.clock.Sleep,
		deps.markets,
		deps.settings.ContractIngestion.RoundCandleCount,
		deps.settings.ContractIngestion.BackfillLookback,
		deps.contractMarketData.PositionStatisticService,
		deps.settings.ContractIngestion.HistorySyncMaxConcurrentSyncs, deps.settings.Replica.Name,
	)
	kCandleContractIngestionApplication := application.NewKCandleContractIngestionApplication(
		contractKCandleIngestionService)

	// Shared with the contract bots, which quote the newest candle as the reference price.
	kCandleContractService := service.NewKCandleContractService(
		deps.stored.kCandleContract,
		deps.stored.kCandleContractSummaryDay,
		deps.stored.contractTradingSymbol,
		deps.clock.Now,
		deps.markets,
		deps.settings.KCandleQueryMaxResults,
		contractSummaryFlight,
	)

	kCandleContractController := controller.NewKCandleContractController(
		application.NewKCandleContractApplication(kCandleContractService))

	engine.POST("/contract-k-candles", deps.requiresSignIn, kCandleContractController.CreateKCandleContract)
	engine.GET("/contract-k-candles", deps.requiresSignIn, kCandleContractController.GetKCandleContractsInRange)
	engine.GET("/contract-k-candles/series", deps.requiresSignIn, kCandleContractController.GetKCandleContractSeries)
	engine.POST("/contract-k-candles/backfill", deps.requiresSignIn,
		controller.NewKCandleContractBackfillController(
			kCandleContractIngestionApplication).CatchUpSymbol)

	kCandleContractHistorySyncController := controller.NewKCandleContractHistorySyncController(
		kCandleContractIngestionApplication,
		deps.settings.ContractIngestion.HistorySyncMaxLookbackDays,
	)
	// 必須在 :symbol/:openTime 之前註冊，否則 history 會被萬用路由吃掉。
	engine.POST("/contract-k-candles/history", deps.requiresSignIn,
		kCandleContractHistorySyncController.StartSymbolHistorySync)
	engine.GET("/contract-k-candles/history/:id", deps.requiresSignIn,
		kCandleContractHistorySyncController.GetSymbolHistorySync)
	engine.GET("/contract-k-candles/:symbol/:openTime", deps.requiresSignIn,
		kCandleContractController.GetKCandleContract)
	engine.PUT("/contract-k-candles/:symbol/:openTime", deps.requiresSignIn,
		kCandleContractController.UpdateKCandleContract)
	engine.DELETE("/contract-k-candles/:symbol/:openTime", deps.requiresSignIn,
		kCandleContractController.DeleteKCandleContract)

	return contractKCandleFeature{
		service:          kCandleContractService,
		ingestion:        kCandleContractIngestionApplication,
		ingestionService: contractKCandleIngestionService,
		summaryFlight:    contractSummaryFlight,
	}
}
