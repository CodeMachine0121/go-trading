package main

import (
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/application/assistantqueries"
	"github.com/CodeMachine0121/go-trading/internal/config"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/controller/middlewares"
	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/assistant"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/clock"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/exchange"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/marketdata"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/messaging"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/persistence"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/script"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/security"
	"github.com/CodeMachine0121/go-trading/internal/job"
)

const (
	accessTokenCacheTtl       = 30 * time.Second
	accessTokenCacheCapacity  = 10000
	userIdentityCacheCapacity = 10000
)

// registerRoutes is the composition root; it returns the instances background jobs must share with
// the routes, such as the ingestion that remembers which markets are closed today. An error means the program must not start.
func registerRoutes(
	engine *gin.Engine, database *gorm.DB, applicationConfig config.ApplicationConfig,
) (
	liveFollows liveFollowApplications,
	spotIngestion *application.KCandleIngestionApplication,
	contractIngestion *application.KCandleContractIngestionApplication,
	summary *application.KCandleSummaryApplication,
	strategyBots strategyBotJobApplications,
	interruptedWork *application.InterruptedWorkApplication,
	contractSeries contractSeriesApplications,
	backgroundRuns backgroundRunApplications,
	refusal error,
) {
	systemClock := clock.NewSystemClockProxy()
	accessTokenProxy := security.NewCachingAccessTokenProxy(
		security.NewJwtAccessTokenProxy(applicationConfig.Authentication.AccessTokenSigningKey),
		systemClock,
		accessTokenCacheTtl,
		accessTokenCacheCapacity,
	)
	userIdentityMemory := service.NewUserIdentityMemory(
		systemClock,
		applicationConfig.Authentication.UserCacheTtl,
		userIdentityCacheCapacity,
	)

	engine.Use(middlewares.NewCorsMiddleware(applicationConfig.CorsAllowedOrigins).Handle)
	requestGuards, refusal := guardRequests(engine, applicationConfig, accessTokenProxy)
	if refusal != nil {
		return
	}

	engine.GET("/health", func(context *gin.Context) {
		context.JSON(http.StatusOK, gin.H{"status": "Healthy"})
	})

	// Built first because every owned resource sits behind sign-in.
	sessionLifetimes := vo.SessionLifetimesVo{
		AccessToken:  applicationConfig.Authentication.AccessTokenLifetime,
		RefreshToken: applicationConfig.Authentication.RefreshTokenLifetime,
	}
	userService := service.NewUserService(
		persistence.NewUserRepository(database),
		persistence.NewSessionRepository(database),
		security.NewBcryptPasswordProofProxy(),
		accessTokenProxy,
		security.NewRandomRefreshTokenProxy(),
		systemClock,
		sessionLifetimes,
		vo.AccountActivationPolicyVo{
			RequestMailbox: applicationConfig.AccountActivation.RequestMailbox,
			SubjectPrefix:  applicationConfig.AccountActivation.SubjectPrefix,
		},
		vo.SignInLockoutPolicyVo{
			FailureThreshold: applicationConfig.SignInLockout.FailureThreshold,
			LockoutDuration:  applicationConfig.SignInLockout.LockoutDuration,
		},
		userIdentityMemory,
	)
	userApplication := application.NewUserApplication(userService)

	// Everything but health, sign-in and connector authorization needs an activated sign-in, reading market data included.
	authenticationMiddleware := middlewares.NewAuthenticationMiddleware(userApplication)
	requiresSignIn := authenticationMiddleware.Handle
	requiresWebSignIn := authenticationMiddleware.HandleWebSignIn

	kCandleRepository := persistence.NewKCandleRepository(database)
	kCandleSummaryDayRepository := persistence.NewKCandleSummaryDayRepository(database)
	// Shared across chart series, interactive/bot indicators, and the summary job so concurrent missing-day reads coalesce.
	spotSummaryFlight := service.NewKCandleSummaryFlight[entities.KCandleSummaryDay]()
	contractSummaryFlight := service.NewKCandleSummaryFlight[entities.KCandleContractSummaryDay]()

	// 每個來源一個節奏，所有打到那個來源的 proxy 共用，因為額度是照來源算的。
	venuePacers := newVenuePacers(applicationConfig)

	kCandleService := service.NewKCandleService(
		kCandleRepository,
		kCandleSummaryDayRepository,
		persistence.NewTradingSymbolRepository(database),
		clock.NewSystemClockProxy(),
		domains.NewMarketCatalogDomain(applicationConfig.MarketRules),
		applicationConfig.KCandleQueryMaxResults,
		spotSummaryFlight,
	)

	kCandleApplication := application.NewKCandleApplication(kCandleService)

	kCandleController := controller.NewKCandleController(kCandleApplication)

	engine.POST("/k-candles", requiresSignIn, kCandleController.CreateKCandle)
	engine.GET("/k-candles", requiresSignIn, kCandleController.GetKCandlesInRange)
	engine.GET("/k-candles/series", requiresSignIn, kCandleController.GetKCandleSeries)
	engine.GET("/k-candles/:symbol/:openTime", requiresSignIn, kCandleController.GetKCandle)
	engine.PUT("/k-candles/:symbol/:openTime", requiresSignIn, kCandleController.UpdateKCandle)
	engine.DELETE("/k-candles/:symbol/:openTime", requiresSignIn, kCandleController.DeleteKCandle)

	// 與背景工作共用同一份實例，否則「今天休市」會各記各的。
	kCandleIngestionService := service.NewKCandleIngestionService(
		kCandleRepository,
		persistence.NewKCandleHistorySyncRunRepository(database),
		persistence.NewTradingSymbolRepository(database),
		marketDataProxyFor(applicationConfig, venuePacers),
		clock.NewSystemClockProxy(),
		domains.NewMarketCatalogDomain(applicationConfig.MarketRules),
		applicationConfig.Ingestion.RoundCandleCount,
		applicationConfig.Ingestion.BackfillLookback,
		applicationConfig.Ingestion.HistorySyncMaxConcurrentSyncs, applicationConfig.Replica.Name,
	)
	kCandleIngestionApplication := application.NewKCandleIngestionApplication(kCandleIngestionService)

	engine.POST("/k-candles/backfill", requiresSignIn,
		controller.NewKCandleBackfillController(kCandleIngestionApplication).CatchUpSymbol)

	// 歷史同步先回 202 與一筆輪次，因為長區間抓取要數千次請求，進度由下面的查詢路由取得。
	kCandleHistorySyncController := controller.NewKCandleHistorySyncController(
		kCandleIngestionApplication,
		applicationConfig.Ingestion.HistorySyncMaxLookbackDays,
	)
	engine.POST("/k-candles/history", requiresSignIn, kCandleHistorySyncController.StartSymbolHistorySync)
	engine.GET("/k-candles/history/:id", requiresSignIn, kCandleHistorySyncController.GetSymbolHistorySync)

	tradingSymbolApplication := application.NewTradingSymbolApplication(
		service.NewTradingSymbolService(
			persistence.NewTradingSymbolRepository(database),
			kCandleRepository,
			symbolLookupProxyFor(applicationConfig, venuePacers),
			clock.NewSystemClockProxy(),
			domains.NewMarketCatalogDomain(applicationConfig.MarketRules),
		),
		kCandleIngestionService,
	)

	tradingSymbolController := controller.NewTradingSymbolController(tradingSymbolApplication)

	engine.GET("/trading-symbols", requiresSignIn, tradingSymbolController.ListTradingSymbols)

	engine.POST("/watchlist", requiresSignIn, tradingSymbolController.AddToWatchlist)
	engine.DELETE("/watchlist/:symbol", requiresSignIn, tradingSymbolController.RemoveFromWatchlist)

	// 永續合約從來源到儲存都不與現貨共用：同一代號在兩個場所是不同商品，共用一張表會互相覆蓋。
	contractKCandleRepository := persistence.NewKCandleContractRepository(database)
	contractKCandleSummaryDayRepository := persistence.NewKCandleContractSummaryDayRepository(database)
	contractTradingSymbolRepository := persistence.NewContractTradingSymbolRepository(database)
	// Built before candle ingestion, which fills in position statistics after a history sync.
	contractPositionStatisticService := service.NewContractPositionStatisticService(
		persistence.NewContractPositionStatisticRepository(database),
		contractTradingSymbolRepository,
		marketdata.NewBinanceContractPositionStatisticProxy(
			applicationConfig.ContractIngestion.StatisticsBaseUrl,
			applicationConfig.ContractIngestion.RequestTimeout,
			venuePacers.cryptoContractStatistics,
		),
		marketdata.NewBinanceContractPositionStatisticArchiveProxy(
			applicationConfig.ContractIngestion.PositionStatisticArchiveBaseUrl,
			applicationConfig.ContractIngestion.RequestTimeout,
			venuePacers.cryptoContractArchive,
		),
		clock.NewSystemClockProxy(),
		applicationConfig.KCandleQueryMaxResults,
	)
	contractKCandleIngestionService := service.NewContractKCandleIngestionService(
		contractKCandleRepository,
		persistence.NewKCandleContractHistorySyncRunRepository(database),
		contractTradingSymbolRepository,
		marketdata.NewBinanceContractMarketDataProxy(
			applicationConfig.ContractIngestion.BaseUrl,
			applicationConfig.ContractIngestion.MarkPriceUrl,
			applicationConfig.ContractIngestion.IndexPriceUrl,
			applicationConfig.ContractIngestion.PremiumIndexUrl,
			applicationConfig.ContractIngestion.RequestTimeout,
			venuePacers.cryptoContract,
		),
		clock.NewSystemClockProxy(),
		domains.NewMarketCatalogDomain(applicationConfig.MarketRules),
		applicationConfig.ContractIngestion.RoundCandleCount,
		applicationConfig.ContractIngestion.BackfillLookback,
		contractPositionStatisticService,
		applicationConfig.ContractIngestion.HistorySyncMaxConcurrentSyncs, applicationConfig.Replica.Name,
	)
	kCandleContractIngestionApplication := application.NewKCandleContractIngestionApplication(
		contractKCandleIngestionService)

	contractFundingRateService := service.NewContractFundingRateService(
		persistence.NewContractFundingRateSettlementRepository(database),
		contractTradingSymbolRepository,
		marketdata.NewBinanceContractFundingRateProxy(
			applicationConfig.ContractIngestion.FundingRateUrl,
			applicationConfig.ContractIngestion.RequestTimeout,
			venuePacers.cryptoContract,
		),
		clock.NewSystemClockProxy(),
		applicationConfig.KCandleQueryMaxResults,
	)
	// The tier ladder needs account credentials; without them the proxy reports so and callers go without.
	contractMaintenanceMarginTierService := service.NewContractMaintenanceMarginTierService(
		persistence.NewContractMaintenanceMarginTierRepository(database),
		contractTradingSymbolRepository,
		marketdata.NewBinanceContractMaintenanceMarginTierProxy(
			applicationConfig.ContractIngestion.MaintenanceMarginTierUrl,
			applicationConfig.ContractIngestion.AccountApiKey,
			applicationConfig.ContractIngestion.AccountApiSecret,
			applicationConfig.ContractIngestion.RequestTimeout,
			venuePacers.cryptoContract,
			clock.NewSystemClockProxy(),
		),
		clock.NewSystemClockProxy(),
	)

	// Shared with the contract bots, which quote the newest candle as the reference price.
	kCandleContractService := service.NewKCandleContractService(
		contractKCandleRepository,
		contractKCandleSummaryDayRepository,
		contractTradingSymbolRepository,
		clock.NewSystemClockProxy(),
		domains.NewMarketCatalogDomain(applicationConfig.MarketRules),
		applicationConfig.KCandleQueryMaxResults,
		contractSummaryFlight,
	)

	kCandleSummaryApplication := application.NewKCandleSummaryApplication(service.NewKCandleSummaryService(
		kCandleRepository, kCandleSummaryDayRepository,
		contractKCandleRepository, contractKCandleSummaryDayRepository,
		persistence.NewTradingSymbolRepository(database), contractTradingSymbolRepository,
		clock.NewSystemClockProxy(), domains.NewMarketCatalogDomain(applicationConfig.MarketRules),
		spotSummaryFlight, contractSummaryFlight))

	kCandleContractController := controller.NewKCandleContractController(
		application.NewKCandleContractApplication(kCandleContractService))

	engine.POST("/contract-k-candles", requiresSignIn, kCandleContractController.CreateKCandleContract)
	engine.GET("/contract-k-candles", requiresSignIn, kCandleContractController.GetKCandleContractsInRange)
	engine.GET("/contract-k-candles/series", requiresSignIn, kCandleContractController.GetKCandleContractSeries)
	engine.POST("/contract-k-candles/backfill", requiresSignIn,
		controller.NewKCandleContractBackfillController(
			kCandleContractIngestionApplication).CatchUpSymbol)

	kCandleContractHistorySyncController := controller.NewKCandleContractHistorySyncController(
		kCandleContractIngestionApplication,
		applicationConfig.ContractIngestion.HistorySyncMaxLookbackDays,
	)
	// 必須在 :symbol/:openTime 之前註冊，否則 history 會被萬用路由吃掉。
	engine.POST("/contract-k-candles/history", requiresSignIn,
		kCandleContractHistorySyncController.StartSymbolHistorySync)
	engine.GET("/contract-k-candles/history/:id", requiresSignIn,
		kCandleContractHistorySyncController.GetSymbolHistorySync)
	engine.GET("/contract-k-candles/:symbol/:openTime", requiresSignIn,
		kCandleContractController.GetKCandleContract)
	engine.PUT("/contract-k-candles/:symbol/:openTime", requiresSignIn,
		kCandleContractController.UpdateKCandleContract)
	engine.DELETE("/contract-k-candles/:symbol/:openTime", requiresSignIn,
		kCandleContractController.DeleteKCandleContract)

	contractFundingRateApplication := application.NewContractFundingRateApplication(
		contractFundingRateService)
	contractPositionStatisticApplication := application.NewContractPositionStatisticApplication(
		contractPositionStatisticService)
	engine.GET("/contract-funding-rate-settlements", requiresSignIn,
		controller.NewContractFundingRateSettlementController(
			contractFundingRateApplication).GetSettlementsInRange)
	contractMaintenanceMarginTierApplication := application.NewContractMaintenanceMarginTierApplication(
		contractMaintenanceMarginTierService)
	engine.GET("/contract-maintenance-margin-tiers", requiresSignIn,
		controller.NewContractMaintenanceMarginTierController(
			contractMaintenanceMarginTierApplication).GetTiers)
	engine.GET("/contract-position-statistics", requiresSignIn,
		controller.NewContractPositionStatisticController(
			contractPositionStatisticApplication).GetStatisticsInRange)

	// Shared between contract watchlist/spec refresh and symbol screening so exchangeInfo and fundingInfo stay cached across both.
	contractSymbolLookupProxy := marketdata.NewBinanceContractSymbolLookupProxy(
		applicationConfig.ContractIngestion.SymbolCatalogUrl,
		applicationConfig.ContractIngestion.FundingInfoUrl,
		applicationConfig.ContractIngestion.RequestTimeout,
		venuePacers.cryptoContract,
		applicationConfig.ContractIngestion.SymbolCatalogueCacheTTL,
		systemClock,
	)

	contractTradingSymbolApplication := application.NewContractTradingSymbolApplication(
		service.NewContractTradingSymbolService(
			contractTradingSymbolRepository,
			contractKCandleRepository,
			contractSymbolLookupProxy,
			clock.NewSystemClockProxy(),
		),
		contractKCandleIngestionService,
		contractFundingRateService,
		contractPositionStatisticService,
		contractMaintenanceMarginTierService,
	)
	contractTradingSymbolController := controller.NewContractTradingSymbolController(
		contractTradingSymbolApplication)

	engine.GET("/contract-trading-symbols", requiresSignIn,
		contractTradingSymbolController.ListContractTradingSymbols)
	engine.POST("/contract-watchlist", requiresSignIn, contractTradingSymbolController.AddToWatchlist)
	engine.DELETE("/contract-watchlist/:symbol", requiresSignIn,
		contractTradingSymbolController.RemoveFromWatchlist)

	// Every script run resolves its identifier here first, which lets a person run a published
	// algorithm without ever being handed its source.
	strategyScriptRepository := persistence.NewStrategyScriptRepository(database)
	publishedStrategyScriptRepository := persistence.NewPublishedStrategyScriptRepository(database)

	strategyScriptService := service.NewStrategyScriptService(strategyScriptRepository, publishedStrategyScriptRepository)
	// One service, two applications: managing bots is permission-checked per person, while runs are
	// driven by the scheduler with no person to ask.
	strategyBotService := service.NewStrategyBotService(
		persistence.NewStrategyBotRepository(database),
		persistence.NewStrategyBotRunRecordRepository(database),
		contractTradingSymbolRepository,
		persistence.NewContractMaintenanceMarginTierRepository(database),
		persistence.NewContractFundingRateSettlementRepository(database),
		persistence.NewPendingMessageRepository(database),
		persistence.NewContractAutoOrderRepository(database),
		persistence.NewTransactionRepository(database),
		clock.NewSystemClockProxy(),
	)

	tradingStrategyService := service.NewTradingStrategyService(
		persistence.NewTradingStrategyRepository(database),
	)
	symbolScreeningRunRepository := persistence.NewSymbolScreeningRunRepository(database)
	symbolScreeningProfileService := service.NewSymbolScreeningProfileService(
		persistence.NewSymbolScreeningProfileRepository(database), symbolScreeningRunRepository, strategyScriptService)

	strategyScriptApplication := application.NewStrategyScriptApplication(
		strategyScriptService, strategyBotService, tradingStrategyService, symbolScreeningProfileService)

	strategyScriptController := controller.NewStrategyScriptController(strategyScriptApplication)

	engine.POST("/strategy-scripts", requiresSignIn, strategyScriptController.CreateStrategyScript)
	engine.GET("/strategy-scripts", requiresSignIn, strategyScriptController.ListAvailableStrategyScripts)
	engine.GET("/strategy-scripts/:id", requiresSignIn, strategyScriptController.GetStrategyScript)
	engine.PUT("/strategy-scripts/:id", requiresSignIn, strategyScriptController.UpdateStrategyScript)
	engine.PUT("/strategy-scripts/:id/usage", requiresSignIn, strategyScriptController.SwitchStrategyScriptUsage)
	engine.DELETE("/strategy-scripts/:id", requiresSignIn, strategyScriptController.DeleteStrategyScript)

	strategyScriptMarketplaceController := controller.NewStrategyScriptMarketplaceController(
		application.NewStrategyScriptMarketplaceApplication(
			service.NewStrategyScriptMarketplaceService(
				strategyScriptRepository,
				publishedStrategyScriptRepository,
				clock.NewSystemClockProxy(),
			),
		),
	)

	engine.POST("/strategy-scripts/:id/publication", requiresSignIn, strategyScriptMarketplaceController.PublishStrategyScript)
	engine.DELETE("/strategy-scripts/:id/publication", requiresSignIn, strategyScriptMarketplaceController.WithdrawStrategyScript)
	engine.GET("/marketplace/strategy-scripts", requiresSignIn, strategyScriptMarketplaceController.BrowseMarketplace)
	engine.POST("/marketplace/strategy-scripts/:id/adoption", requiresSignIn, strategyScriptMarketplaceController.AdoptStrategyScript)

	// Each script runs in this binary re-launched as a memory-capped worker, so a runaway script
	// kills only its compartment.
	serverExecutable, executableError := os.Executable()
	if executableError != nil {
		refusal = fmt.Errorf("failed to locate the server binary for script compartments: %w", executableError)

		return
	}
	indicatorScriptIsolation := script.IndicatorScriptIsolation{
		WorkerCommand:    []string{serverExecutable, script.IndicatorScriptWorkerCommand},
		ExecutionTimeout: applicationConfig.IndicatorScriptTimeout,
		MemoryLimitBytes: applicationConfig.IndicatorScriptMemoryLimitBytes,
		CompartmentSlots: script.NewIndicatorScriptCompartmentSlots(
			applicationConfig.IndicatorScriptMaxConcurrentCompartments,
			applicationConfig.IndicatorScriptInteractiveReservedCompartments,
		),
		Workload: script.InteractiveIndicatorScriptWorkload,
	}
	// Background batch replays (backtests, screening, comparisons) cannot exhaust the interactive reserve.
	backgroundBatchIndicatorScriptIsolation := indicatorScriptIsolation
	backgroundBatchIndicatorScriptIsolation.Workload = script.BackgroundBatchIndicatorScriptWorkload
	// Bot rounds share the non-interactive allowance and wait ahead of on-demand and background calculations.
	strategyBotIndicatorScriptIsolation := indicatorScriptIsolation
	strategyBotIndicatorScriptIsolation.Workload = script.StrategyBotIndicatorScriptWorkload

	indicatorCalculationService := service.NewIndicatorCalculationService(
		kCandleRepository,
		kCandleSummaryDayRepository,
		persistence.NewTradingSymbolRepository(database),
		script.NewYaegiIndicatorScriptProxy(indicatorScriptIsolation),
		clock.NewSystemClockProxy(),
		domains.NewMarketCatalogDomain(applicationConfig.MarketRules),
		applicationConfig.KCandleQueryMaxResults,
		spotSummaryFlight,
	)

	// One memory for every contract calculation, replay and bot round, so a day gathered by one is there for the others.
	contractOrderFlowService := service.NewContractOrderFlowService(
		marketdata.NewBinanceContractTradeHistoryProxy(
			applicationConfig.ContractOrderFlow.ArchiveBaseUrl,
			applicationConfig.ContractOrderFlow.LiveTradesUrl,
			applicationConfig.ContractOrderFlow.ArchiveTimeout,
			applicationConfig.ContractIngestion.RequestTimeout,
			venuePacers.cryptoContractArchive,
			venuePacers.cryptoContractTrades,
			applicationConfig.ContractOrderFlow.ConcurrentArchiveDownloads,
		),
		clock.NewSystemClockProxy(),
		service.NewContractOrderFlowMemory(applicationConfig.ContractOrderFlow.MemoryBytes),
	)

	contractIndicatorCalculationService := service.NewContractIndicatorCalculationService(
		contractKCandleRepository,
		contractKCandleSummaryDayRepository,
		persistence.NewContractFundingRateSettlementRepository(database),
		persistence.NewContractPositionStatisticRepository(database),
		script.NewYaegiContractIndicatorScriptProxy(indicatorScriptIsolation),
		contractOrderFlowService,
		clock.NewSystemClockProxy(),
		domains.NewMarketCatalogDomain(applicationConfig.MarketRules),
		applicationConfig.KCandleQueryMaxResults,
		contractSummaryFlight,
	)

	indicatorCalculationApplication := application.NewIndicatorCalculationApplication(
		strategyScriptService,
		indicatorCalculationService,
		contractIndicatorCalculationService,
	)

	indicatorCalculationController := controller.NewIndicatorCalculationController(indicatorCalculationApplication)
	engine.POST("/indicator-calculations", requiresSignIn, indicatorCalculationController.CalculateIndicator)
	engine.POST("/contract-indicator-calculations", requiresSignIn,
		indicatorCalculationController.CalculateContractIndicator)

	backtestService := service.NewBacktestService(
		kCandleRepository,
		script.NewYaegiIndicatorScriptProxy(backgroundBatchIndicatorScriptIsolation),
		clock.NewSystemClockProxy(),
		persistence.NewTradingSymbolRepository(database),
		domains.NewMarketCatalogDomain(applicationConfig.MarketRules),
		applicationConfig.BacktestMaxCandleCount,
		applicationConfig.BacktestDefaultWarmupBarCount,
	)

	contractBacktestService := service.NewContractBacktestService(
		contractKCandleRepository,
		persistence.NewContractFundingRateSettlementRepository(database),
		persistence.NewContractPositionStatisticRepository(database),
		contractTradingSymbolRepository,
		persistence.NewContractMaintenanceMarginTierRepository(database),
		script.NewYaegiContractIndicatorScriptProxy(backgroundBatchIndicatorScriptIsolation),
		contractOrderFlowService,
		clock.NewSystemClockProxy(),
		applicationConfig.BacktestMaxCandleCount,
		applicationConfig.BacktestDefaultWarmupBarCount,
	)

	backtestParameterSweepService := service.NewBacktestParameterSweepService(
		backtestService, contractBacktestService, applicationConfig.BacktestRun.ParameterSweepMaximumCellCount)
	// A walk-forward validation's trial cap is the sweep's own cell cap.
	backtestWalkForwardValidationService := service.NewBacktestWalkForwardValidationService(
		backtestParameterSweepService, clock.NewSystemClockProxy(),
		applicationConfig.BacktestRun.ParameterSweepMaximumCellCount)

	backtestPortfolioService := service.NewBacktestPortfolioService(
		backtestService,
		persistence.NewTradingSymbolRepository(database),
		domains.NewMarketCatalogDomain(applicationConfig.MarketRules),
	)

	backtestRunService := service.NewBacktestRunService(
		persistence.NewBacktestRunRepository(database),
		persistence.NewBacktestRunResultRepository(database),
		persistence.NewTransactionRepository(database),
		clock.NewSystemClockProxy(),
		backtestService,
		contractBacktestService,
		backtestParameterSweepService,
		backtestWalkForwardValidationService,
		backtestPortfolioService,
		domains.NewBacktestRunAdmissionDomain(applicationConfig.BacktestRun.OwnerActiveLimit),
		applicationConfig.Replica.Name,
		applicationConfig.BacktestRun.TimeAllowance,
		applicationConfig.BacktestRun.ParameterSweepTimeAllowance,
		applicationConfig.BacktestRun.ProgressWriteEveryBars,
		applicationConfig.BacktestRun.StatusCheckInterval,
	)
	backtestRunApplication := application.NewBacktestRunApplication(
		backtestRunService, applicationConfig.BacktestRun.WorkerCount, applicationConfig.BacktestRun.Retention)

	backtestController := controller.NewBacktestController(application.NewBacktestApplication(
		strategyScriptService, backtestService, contractBacktestService, backtestRunService,
		backtestParameterSweepService, backtestWalkForwardValidationService, backtestPortfolioService))
	engine.POST("/backtests", requiresSignIn, backtestController.SubmitBacktest)
	engine.POST("/contract-backtests", requiresSignIn, backtestController.SubmitContractBacktest)

	symbolScreeningMarketDataService := service.NewSymbolScreeningMarketDataService(
		persistence.NewSymbolScreeningKCandleRepository(database),
		persistence.NewSymbolScreeningFundingRateSettlementRepository(database),
		marketdata.NewBinanceContractMarketDataProxy(
			applicationConfig.ContractIngestion.BaseUrl,
			applicationConfig.ContractIngestion.MarkPriceUrl,
			applicationConfig.ContractIngestion.IndexPriceUrl,
			applicationConfig.ContractIngestion.PremiumIndexUrl,
			applicationConfig.ContractIngestion.RequestTimeout,
			venuePacers.cryptoContract,
		),
		contractSymbolLookupProxy,
		marketdata.NewBinanceContractFundingRateProxy(
			applicationConfig.ContractIngestion.FundingRateUrl,
			applicationConfig.ContractIngestion.RequestTimeout,
			venuePacers.cryptoContract,
		),
		marketdata.NewBinanceContractMaintenanceMarginTierProxy(
			applicationConfig.ContractIngestion.MaintenanceMarginTierUrl,
			applicationConfig.ContractIngestion.AccountApiKey,
			applicationConfig.ContractIngestion.AccountApiSecret,
			applicationConfig.ContractIngestion.RequestTimeout,
			venuePacers.cryptoContract,
			clock.NewSystemClockProxy(),
		),
		clock.NewSystemClockProxy(),
	)
	symbolScreeningRunService := service.NewSymbolScreeningRunService(
		symbolScreeningRunRepository,
		persistence.NewSymbolScreeningCandidateRepository(database),
		persistence.NewTransactionRepository(database),
		clock.NewSystemClockProxy(),
		symbolScreeningMarketDataService,
		contractBacktestService,
		applicationConfig.Replica.Name,
		applicationConfig.SymbolScreening.MaximumCandidatesPerRun,
		applicationConfig.SymbolScreening.TimeAllowance,
		applicationConfig.BacktestDefaultWarmupBarCount,
	)
	symbolScreeningApplication := application.NewSymbolScreeningApplication(
		symbolScreeningProfileService,
		symbolScreeningRunService,
		symbolScreeningMarketDataService,
		applicationConfig.SymbolScreening.RunRetention,
		applicationConfig.SymbolScreening.MarketDataRetention,
	)
	requiresAdministrator := authenticationMiddleware.HandleAdministrator
	symbolScreeningController := controller.NewSymbolScreeningController(symbolScreeningApplication)
	engine.GET("/symbol-screening-profiles", requiresAdministrator, symbolScreeningController.ListProfiles)
	engine.POST("/symbol-screening-profiles", requiresAdministrator, symbolScreeningController.CreateProfile)
	engine.GET("/symbol-screening-profiles/:id", requiresAdministrator, symbolScreeningController.GetProfile)
	engine.PUT("/symbol-screening-profiles/:id", requiresAdministrator, symbolScreeningController.UpdateProfile)
	engine.DELETE("/symbol-screening-profiles/:id", requiresAdministrator, symbolScreeningController.DeleteProfile)
	engine.POST("/symbol-screening-runs", requiresAdministrator, symbolScreeningController.SubmitRun)
	engine.GET("/symbol-screening-runs", requiresAdministrator, symbolScreeningController.ListRuns)
	engine.GET("/symbol-screening-runs/:id", requiresAdministrator, symbolScreeningController.GetRun)
	engine.POST("/symbol-screening-runs/:id/cancel", requiresAdministrator, symbolScreeningController.CancelRun)

	backtestRunController := controller.NewBacktestRunController(backtestRunApplication)
	engine.GET("/backtest-runs", requiresSignIn, backtestRunController.ListRuns)
	engine.GET("/backtest-runs/:id", requiresSignIn, backtestRunController.GetRun)
	engine.POST("/backtest-runs/:id/cancel", requiresSignIn, backtestRunController.CancelRun)

	userController := controller.NewUserController(userApplication)

	engine.POST("/users", requestGuards.credentialRequest, userController.RegisterUser)
	engine.POST("/sessions", requestGuards.credentialRequest, userController.SignIn)
	// POSTs rather than DELETE because the refresh token must travel in a body.
	engine.POST("/sessions/renewal", requestGuards.credentialRequest, userController.RenewSession)
	engine.POST("/sessions/revocation", userController.RevokeSession)
	// Not behind requiresSignIn: it reads the token itself and would give the same rejection anyway.
	engine.GET("/users/me", userController.GetCurrentUser)
	// Behind requiresSignIn so a bad token is not confused with a wrong current password.
	engine.POST("/users/me/password", requestGuards.credentialRequest, requiresSignIn,
		userController.ChangePassword)

	connectorAuthorizationController := controller.NewConnectorAuthorizationController(
		application.NewConnectorAuthorizationApplication(
			service.NewConnectorAuthorizationService(
				persistence.NewConnectorClientRepository(database),
				persistence.NewConnectorAuthorizationRequestRepository(database),
				persistence.NewConnectorAuthorizationCodeRepository(database),
				persistence.NewSessionRepository(database),
				persistence.NewUserRepository(database),
				accessTokenProxy,
				security.NewRandomRefreshTokenProxy(),
				security.NewRandomOpaqueIdentifierProxy(),
				systemClock,
				sessionLifetimes,
				vo.ConnectorAuthorizationPolicyVo{
					PublicBaseUrl:       applicationConfig.ConnectorAuthorization.PublicBaseUrl,
					FrontendBaseUrl:     applicationConfig.ConnectorAuthorization.FrontendBaseUrl,
					RequestLifetime:     10 * time.Minute,
					CodeLifetime:        5 * time.Minute,
					TrustedRedirectUris: applicationConfig.ConnectorAuthorization.TrustedRedirectUris,
				},
				userIdentityMemory,
				userService,
			),
		),
	)

	engine.GET("/.well-known/oauth-authorization-server",
		connectorAuthorizationController.DescribeAuthorizationServer)
	engine.POST("/oauth/register", requestGuards.credentialRequest,
		connectorAuthorizationController.RegisterConnectorClient)
	// Every accepted start writes a pending request, so it spends the stricter allowance.
	engine.GET("/oauth/authorize", requestGuards.credentialRequest,
		connectorAuthorizationController.StartConnectorAuthorization)
	engine.GET("/oauth/authorization-requests/:requestId",
		connectorAuthorizationController.GetConnectorAuthorizationRequest)
	engine.POST("/oauth/authorization-requests/:requestId/approval", requiresWebSignIn,
		connectorAuthorizationController.ApproveConnectorAuthorization)
	engine.POST("/oauth/authorization-requests/:requestId/denial",
		connectorAuthorizationController.DenyConnectorAuthorization)
	engine.POST("/oauth/token", requestGuards.connectorTokenRequest,
		connectorAuthorizationController.IssueConnectorTokens)
	// Dedicated ledger keyed by verified token subject so the connector server introspecting for many users from one IP never collides.
	engine.POST(connectorIntrospectionRoutePath, requestGuards.introspectionRequest,
		connectorAuthorizationController.IntrospectAccessToken)

	secretSealProxy := security.NewAesSecretSealProxy(applicationConfig.Secrets.SealKey)
	outboundTransport := newOutboundHttpTransport()

	telegramDeliveryService := service.NewTelegramDeliveryService(
		persistence.NewTelegramDeliveryRepository(database),
		secretSealProxy,
		messaging.NewTelegramMessageDeliveryProxy(
			applicationConfig.Telegram.ApiBaseUrl,
			&http.Client{Timeout: applicationConfig.Telegram.RequestTimeout, Transport: outboundTransport},
		),
	)

	telegramDeliveryController := controller.NewTelegramDeliveryController(
		application.NewTelegramDeliveryApplication(telegramDeliveryService),
	)

	engine.GET("/users/me/telegram-delivery",
		requiresSignIn, telegramDeliveryController.GetDeliverySetting)
	// PUT because each person has at most one setting, so it is idempotent.
	engine.PUT("/users/me/telegram-delivery",
		requiresSignIn, telegramDeliveryController.SaveDeliverySetting)
	engine.DELETE("/users/me/telegram-delivery",
		requiresSignIn, telegramDeliveryController.RemoveDeliverySetting)
	engine.POST("/users/me/telegram-delivery/test-message",
		requiresSignIn, telegramDeliveryController.SendTestMessage)

	binanceTradingKeyService := service.NewBinanceTradingKeyService(
		persistence.NewBinanceTradingKeyRepository(database),
		secretSealProxy,
		exchange.NewBinanceTradingKeyVerificationProxy(
			applicationConfig.BinanceTrading.ApiBaseUrl,
			&http.Client{Timeout: applicationConfig.BinanceTrading.RequestTimeout, Transport: outboundTransport},
			clock.NewSystemClockProxy(),
		),
	)

	binanceTradingKeyController := controller.NewBinanceTradingKeyController(
		application.NewBinanceTradingKeyApplication(binanceTradingKeyService),
	)

	// Only the user in the browser may see the key tail or change anything: a trading key must never pass through an AI conversation.
	engine.GET("/users/me/binance-trading-key",
		requiresWebSignIn, binanceTradingKeyController.GetTradingKey)
	engine.GET("/users/me/binance-trading-key/status",
		requiresSignIn, binanceTradingKeyController.GetTradingKeyStatus)
	engine.PUT("/users/me/binance-trading-key",
		requiresWebSignIn, binanceTradingKeyController.SaveTradingKey)
	engine.DELETE("/users/me/binance-trading-key",
		requiresWebSignIn, binanceTradingKeyController.RemoveTradingKey)

	// Live follow only shortens the wait for viewers; the scheduled round still stores every closed candle.
	kCandleFollowService := service.NewKCandleFollowService(
		liveMarketDataProxyFor(applicationConfig, venuePacers),
		kCandleRepository,
		persistence.NewTradingSymbolRepository(database),
		clock.NewSystemClockProxy(),
		domains.NewMarketCatalogDomain(applicationConfig.MarketRules),
		applicationConfig.LiveFollow.UpdateIntervalCeiling,
		applicationConfig.LiveFollow.QuietTimeout,
		applicationConfig.LiveFollow.MaximumRetryDelay,
		// Off duty, a roster is followed from what the replica on duty saw.
		persistence.NewLiveKCandleSnapshotRepository(database),
		applicationConfig.LiveFollow.RelayInterval,
	)

	kCandleFollowApplication := application.NewKCandleFollowApplication(kCandleFollowService)

	// Reuses the spot stream proxy at the contract address; nothing is stored because a contract candle
	// needs four readings that only the ingestion round collects.
	kCandleContractFollowApplication := application.NewKCandleContractFollowApplication(
		service.NewKCandleContractFollowService(
			marketdata.NewBinanceLiveMarketDataProxy(applicationConfig.LiveFollow.ContractMarketDataStreamUrl),
			contractTradingSymbolRepository,
			clock.NewSystemClockProxy(),
			applicationConfig.LiveFollow.UpdateIntervalCeiling,
			applicationConfig.LiveFollow.QuietTimeout,
			applicationConfig.LiveFollow.MaximumRetryDelay,
		))

	kCandleFollowController := controller.NewKCandleFollowController(
		kCandleFollowApplication, kCandleContractFollowApplication)
	engine.GET("/k-candles/live", requiresSignIn, requestGuards.liveStream, kCandleFollowController.WatchKCandles)
	engine.GET("/contract-k-candles/live", requiresSignIn, requestGuards.liveStream,
		kCandleFollowController.WatchKCandleContracts)

	tradingStrategyApplication := application.NewTradingStrategyApplication(
		tradingStrategyService,
		strategyScriptService,
		strategyBotService,
	)

	tradingStrategyController := controller.NewTradingStrategyController(tradingStrategyApplication)

	engine.POST("/trading-strategies", requiresSignIn, tradingStrategyController.CreateTradingStrategy)
	engine.GET("/trading-strategies", requiresSignIn, tradingStrategyController.ListTradingStrategies)
	engine.GET("/trading-strategies/:id", requiresSignIn, tradingStrategyController.GetTradingStrategy)
	engine.PUT("/trading-strategies/:id", requiresSignIn, tradingStrategyController.UpdateTradingStrategy)
	engine.DELETE("/trading-strategies/:id", requiresSignIn, tradingStrategyController.DeleteTradingStrategy)
	backtestSignalSourceService := service.NewBacktestSignalSourceService(strategyScriptService)
	tradingStrategyBacktestApplication := application.NewTradingStrategyBacktestApplication(
		tradingStrategyService,
		backtestSignalSourceService,
		backtestService,
		contractBacktestService,
		backtestRunService,
		backtestParameterSweepService,
		backtestWalkForwardValidationService,
		backtestPortfolioService,
		applicationConfig.BacktestTimeAllowance,
	)

	tradingStrategyBacktestController := controller.NewTradingStrategyBacktestController(
		tradingStrategyBacktestApplication)
	engine.POST("/trading-strategies/:id/backtests", requiresSignIn,
		tradingStrategyBacktestController.SubmitTradingStrategyBacktest)
	engine.POST("/trading-strategies/:id/contract-backtests", requiresSignIn,
		tradingStrategyBacktestController.SubmitContractTradingStrategyBacktest)

	contractTradeRecordRepository := persistence.NewContractTradeRecordRepository(database)
	tradeTagRepository := persistence.NewTradeTagRepository(database)
	tradeJournalSettingRepository := persistence.NewTradeJournalSettingRepository(database)
	contractTradeJournalService := service.NewContractTradeJournalService(
		contractTradeRecordRepository,
		tradeTagRepository,
		tradeJournalSettingRepository,
		persistence.NewTradingStrategyRepository(database),
		contractTradingSymbolRepository,
		persistence.NewContractMaintenanceMarginTierRepository(database),
		persistence.NewContractFundingRateSettlementRepository(database),
		contractKCandleRepository,
		clock.NewSystemClockProxy(),
	)
	tradeJournalLinkService := service.NewTradeJournalLinkService(
		security.NewRandomOpaqueIdentifierProxy(),
		persistence.NewStrategyBotRunRecordRepository(database),
		persistence.NewStrategyBotRepository(database),
		applicationConfig.FrontendBaseUrl,
	)
	contractTradeRecordController := controller.NewContractTradeRecordController(
		application.NewContractTradeJournalApplication(contractTradeJournalService, tradeJournalLinkService),
		application.NewContractTradeLiveComparisonApplication(
			contractTradeJournalService, tradingStrategyService, backtestSignalSourceService, contractBacktestService,
			applicationConfig.BacktestTimeAllowance),
	)
	engine.POST("/contract-trade-records", requiresSignIn, contractTradeRecordController.RecordTrade)
	engine.GET("/contract-trade-records", requiresSignIn, contractTradeRecordController.ListTrades)
	engine.GET("/contract-trade-records/statistics", requiresSignIn, contractTradeRecordController.GetStatistics)
	engine.GET("/contract-trade-records/journal-links/:identifier", requiresSignIn,
		contractTradeRecordController.PrepareJournalLink)
	engine.GET("/contract-trade-records/:id", requiresSignIn, contractTradeRecordController.GetTrade)
	engine.DELETE("/contract-trade-records/:id", requiresSignIn, contractTradeRecordController.DeleteTrade)
	engine.POST("/contract-trade-records/:id/fills", requiresSignIn, contractTradeRecordController.AddFill)
	engine.POST("/contract-trade-records/:id/fills/batch", requiresSignIn, contractTradeRecordController.AddFills)
	engine.PUT("/contract-trade-records/:id/fills/:fillId", requiresSignIn, contractTradeRecordController.AmendFill)
	engine.DELETE("/contract-trade-records/:id/fills/:fillId", requiresSignIn, contractTradeRecordController.RemoveFill)
	engine.PUT("/contract-trade-records/:id/plan", requiresSignIn, contractTradeRecordController.AmendPlan)
	engine.POST("/contract-trade-records/:id/notes", requiresSignIn, contractTradeRecordController.AddNote)
	engine.PUT("/contract-trade-records/:id/review", requiresSignIn, contractTradeRecordController.WriteReview)
	engine.PUT("/contract-trade-records/:id/setup-tags", requiresSignIn, contractTradeRecordController.AssignSetupTags)
	engine.GET("/trading-strategies/:id/contract-trade-comparison", requiresSignIn,
		contractTradeRecordController.CompareWithBacktest)

	spotTradeRecordRepository := persistence.NewSpotTradeRecordRepository(database)
	spotTradeJournalService := service.NewSpotTradeJournalService(
		spotTradeRecordRepository,
		tradeTagRepository,
		persistence.NewTradingStrategyRepository(database),
		persistence.NewTradingSymbolRepository(database),
		kCandleRepository,
		clock.NewSystemClockProxy(),
	)
	spotTradeRecordController := controller.NewSpotTradeRecordController(
		application.NewSpotTradeJournalApplication(spotTradeJournalService, tradeJournalLinkService),
		application.NewSpotTradeLiveComparisonApplication(
			spotTradeJournalService, tradingStrategyService, backtestSignalSourceService, backtestService,
			applicationConfig.BacktestTimeAllowance),
	)
	engine.POST("/spot-trade-records", requiresSignIn, spotTradeRecordController.RecordTrade)
	engine.GET("/spot-trade-records", requiresSignIn, spotTradeRecordController.ListTrades)
	engine.GET("/spot-trade-records/statistics", requiresSignIn, spotTradeRecordController.GetStatistics)
	engine.GET("/spot-trade-records/journal-links/:identifier", requiresSignIn,
		spotTradeRecordController.PrepareJournalLink)
	engine.GET("/spot-trade-records/:id", requiresSignIn, spotTradeRecordController.GetTrade)
	engine.DELETE("/spot-trade-records/:id", requiresSignIn, spotTradeRecordController.DeleteTrade)
	engine.POST("/spot-trade-records/:id/fills", requiresSignIn, spotTradeRecordController.AddFill)
	engine.POST("/spot-trade-records/:id/fills/batch", requiresSignIn, spotTradeRecordController.AddFills)
	engine.PUT("/spot-trade-records/:id/fills/:fillId", requiresSignIn, spotTradeRecordController.AmendFill)
	engine.DELETE("/spot-trade-records/:id/fills/:fillId", requiresSignIn, spotTradeRecordController.RemoveFill)
	engine.PUT("/spot-trade-records/:id/plan", requiresSignIn, spotTradeRecordController.AmendPlan)
	engine.POST("/spot-trade-records/:id/notes", requiresSignIn, spotTradeRecordController.AddNote)
	engine.PUT("/spot-trade-records/:id/review", requiresSignIn, spotTradeRecordController.WriteReview)
	engine.PUT("/spot-trade-records/:id/setup-tags", requiresSignIn, spotTradeRecordController.AssignSetupTags)
	engine.GET("/trading-strategies/:id/spot-trade-comparison", requiresSignIn,
		spotTradeRecordController.CompareWithBacktest)

	tradeJournalSettingController := controller.NewTradeJournalSettingController(
		application.NewTradeJournalSettingApplication(service.NewTradeJournalSettingService(
			tradeJournalSettingRepository, tradeTagRepository, contractTradeRecordRepository, spotTradeRecordRepository,
			clock.NewSystemClockProxy())))
	engine.GET("/users/me/trade-journal-settings", requiresSignIn, tradeJournalSettingController.GetSetting)
	engine.PUT("/users/me/trade-journal-settings", requiresSignIn, tradeJournalSettingController.SaveFeeRates)
	engine.GET("/users/me/trade-tags", requiresSignIn, tradeJournalSettingController.ListTags)
	engine.POST("/users/me/trade-tags", requiresSignIn, tradeJournalSettingController.CreateTag)
	engine.PUT("/users/me/trade-tags/:id", requiresSignIn, tradeJournalSettingController.RenameTag)
	engine.DELETE("/users/me/trade-tags/:id", requiresSignIn, tradeJournalSettingController.DeleteTag)

	chartDrawingApplication := application.NewChartDrawingApplication(service.NewChartDrawingService(
		persistence.NewChartDrawingBoardRepository(database),
		kCandleService,
		kCandleContractService,
		applicationConfig.ChartDrawingLimits,
	))
	chartDrawingController := controller.NewChartDrawingController(chartDrawingApplication)
	engine.GET("/users/me/chart-drawings/:market/:symbol", requiresSignIn, chartDrawingController.GetBoard)
	// Saving the whole board can erase hand drawings, so only the person in the browser may; connectors reach only the assistant's own drawings.
	engine.PUT("/users/me/chart-drawings/:market/:symbol", requiresWebSignIn, chartDrawingController.ReplaceBoard)
	engine.POST("/users/me/chart-drawings/:market/:symbol/assistant-drawings", requiresSignIn,
		chartDrawingController.AddAssistantDrawings)
	engine.DELETE("/users/me/chart-drawings/:market/:symbol/assistant-drawings", requiresSignIn,
		chartDrawingController.RemoveAssistantDrawings)

	// Rewrites of what a person already has wait for their confirmation; each applier carries out one kind.
	assistantRevisionApplication := application.NewAssistantRevisionApplication(
		service.NewAssistantRevisionService(
			persistence.NewAssistantPendingRevisionRepository(database),
			persistence.NewAssistantCreatedSubjectRepository(database),
			[]domaininterface.IAssistantRevisionApplier{
				assistantqueries.NewStrategyScriptRevisionApplier(strategyScriptApplication),
				assistantqueries.NewTradingStrategyRevisionApplier(tradingStrategyApplication),
			},
			clock.NewSystemClockProxy(),
		),
	)

	assistantConversationService := service.NewAssistantConversationService(
		persistence.NewConversationRepository(database),
		assistant.NewClaudeAssistantProxy(
			applicationConfig.Assistant.ApiKey,
			applicationConfig.Assistant.Model,
			applicationConfig.Assistant.Effort,
			applicationConfig.Assistant.BaseUrl,
			applicationConfig.Assistant.ResponseTimeout,
			&http.Client{Transport: outboundTransport},
		),
		assistantQueriesFor(
			tradingSymbolApplication,
			kCandleApplication,
			indicatorCalculationApplication,
			strategyScriptApplication,
			tradingStrategyApplication,
			tradingStrategyBacktestApplication,
			assistantRevisionApplication,
			chartDrawingApplication,
			applicationConfig.Assistant.CandleLimit,
			applicationConfig.ChartDrawingLimits,
		),
		clock.NewSystemClockProxy(),
		applicationConfig.Assistant.RecentMessageLimit,
		applicationConfig.Assistant.QueryLimit,
		applicationConfig.Assistant.DailyUsageAllowance,
		applicationConfig.Assistant.AnswerLengthLimit, applicationConfig.Replica.Name,
	)
	assistantConversationApplication := application.NewAssistantConversationApplication(assistantConversationService)

	assistantConversationController := controller.NewAssistantConversationController(
		assistantConversationApplication)

	// Behind sign-in because the assistant acts as the caller, so every script it saves has an owner.
	engine.POST("/chat", requiresSignIn, assistantConversationController.Ask)
	engine.GET("/chat/conversations", requiresSignIn, assistantConversationController.ListConversations)
	engine.GET("/chat/conversations/:id", requiresSignIn, assistantConversationController.GetConversation)

	assistantPendingRevisionController := controller.NewAssistantPendingRevisionController(
		assistantRevisionApplication)
	engine.POST("/chat/pending-revisions/:id/confirm", requiresSignIn,
		assistantPendingRevisionController.ConfirmPendingRevision)
	engine.POST("/chat/pending-revisions/:id/reject", requiresSignIn,
		assistantPendingRevisionController.RejectPendingRevision)

	strategyBotRunApplication := application.NewStrategyBotRunApplication(
		strategyBotService,
		tradingStrategyService,
		strategyScriptService,
		service.NewIndicatorCalculationService(
			kCandleRepository,
			kCandleSummaryDayRepository,
			persistence.NewTradingSymbolRepository(database),
			script.NewYaegiIndicatorScriptProxy(strategyBotIndicatorScriptIsolation),
			clock.NewSystemClockProxy(),
			domains.NewMarketCatalogDomain(applicationConfig.MarketRules),
			applicationConfig.KCandleQueryMaxResults,
			spotSummaryFlight,
		),
		service.NewContractIndicatorCalculationService(
			contractKCandleRepository,
			contractKCandleSummaryDayRepository,
			persistence.NewContractFundingRateSettlementRepository(database),
			persistence.NewContractPositionStatisticRepository(database),
			script.NewYaegiContractIndicatorScriptProxy(strategyBotIndicatorScriptIsolation),
			contractOrderFlowService,
			clock.NewSystemClockProxy(),
			domains.NewMarketCatalogDomain(applicationConfig.MarketRules),
			applicationConfig.KCandleQueryMaxResults,
			contractSummaryFlight,
		),
		kCandleService,
		kCandleContractService,
		service.NewTradeJournalLinkService(
			security.NewRandomOpaqueIdentifierProxy(),
			persistence.NewStrategyBotRunRecordRepository(database),
			persistence.NewStrategyBotRepository(database),
			applicationConfig.FrontendBaseUrl),
		clock.NewSystemClockProxy(),
		applicationConfig.Replica.Name,
		applicationConfig.StrategyBot.MaxConcurrentRounds,
		applicationConfig.StrategyBot.RoundTimeout,
		applicationConfig.ContractOrderFlow.BotPreparationAllowance,
	)

	// Every replica sends queued messages; the queue hands each one to a single replica at a time.
	pendingMessageService := service.NewPendingMessageService(
		persistence.NewPendingMessageRepository(database),
		strategyBotService,
		strategyBotService,
		telegramDeliveryService,
		clock.NewSystemClockProxy(),
		applicationConfig.Replica.Name,
		applicationConfig.PendingMessage.SendTimeout,
		applicationConfig.PendingMessage.MaxConcurrentDeliveries,
	)
	pendingMessageDispatchApplication := application.NewPendingMessageDispatchApplication(pendingMessageService)

	// Every replica carries out queued auto orders; the queue hands each one to a single replica at a time.
	contractAutoOrderExecutionApplication := application.NewContractAutoOrderExecutionApplication(
		service.NewContractAutoOrderService(
			persistence.NewContractAutoOrderRepository(database),
			strategyBotService,
			persistence.NewStrategyBotRepository(database),
			persistence.NewBinanceTradingKeyRepository(database),
			contractTradingSymbolRepository,
			persistence.NewPendingMessageRepository(database),
			persistence.NewTransactionRepository(database),
			secretSealProxy,
			exchange.NewBinanceContractOrderProxy(
				applicationConfig.AutoOrder.ContractApiBaseUrl,
				&http.Client{Timeout: applicationConfig.AutoOrder.RequestTimeout, Transport: outboundTransport},
				clock.NewSystemClockProxy(),
			),
			exchange.NewBinanceTradingKeyVerificationProxy(
				applicationConfig.BinanceTrading.ApiBaseUrl,
				&http.Client{Timeout: applicationConfig.BinanceTrading.RequestTimeout, Transport: outboundTransport},
				clock.NewSystemClockProxy(),
			),
			clock.NewSystemClockProxy(),
			applicationConfig.Replica.Name,
			applicationConfig.AutoOrder.ExecutionTimeout,
			applicationConfig.AutoOrder.MaxConcurrentExecutions,
		))

	strategyBotController := controller.NewStrategyBotController(
		application.NewStrategyBotApplication(
			strategyBotService,
			tradingStrategyService,
			telegramDeliveryService,
			binanceTradingKeyService,
			pendingMessageService,
		),
		strategyBotRunApplication,
	)

	engine.POST("/strategy-bots", requiresSignIn, strategyBotController.CreateStrategyBot)
	engine.GET("/strategy-bots", requiresSignIn, strategyBotController.ListStrategyBots)
	engine.GET("/strategy-bots/:id", requiresSignIn, strategyBotController.GetStrategyBot)
	engine.PUT("/strategy-bots/:id", requiresSignIn, strategyBotController.UpdateStrategyBot)
	engine.DELETE("/strategy-bots/:id", requiresSignIn, strategyBotController.DeleteStrategyBot)
	// Power is an idempotent subresource; named /power rather than /run to avoid confusion with /runs.
	engine.POST("/strategy-bots/:id/power", requiresSignIn, strategyBotController.StartStrategyBot)
	engine.DELETE("/strategy-bots/:id/power", requiresSignIn, strategyBotController.StopStrategyBot)
	engine.GET("/strategy-bots/:id/runs", requiresSignIn, strategyBotController.ListRunRecords)
	// 立刻跑一輪，與排程那一輪走完全同一條路。
	engine.POST("/strategy-bots/:id/runs", requiresSignIn, strategyBotController.RunRoundNow)
	// Letting a bot use real money must be pressed by the person, never by a connector.
	engine.POST("/strategy-bots/:id/auto-order", requiresWebSignIn, strategyBotController.EnableAutoOrder)
	engine.DELETE("/strategy-bots/:id/auto-order", requiresWebSignIn, strategyBotController.DisableAutoOrder)

	return liveFollowApplications{spot: kCandleFollowApplication, contract: kCandleContractFollowApplication},
		kCandleIngestionApplication,
		kCandleContractIngestionApplication,
		kCandleSummaryApplication,
		strategyBotJobApplications{
			run: strategyBotRunApplication, pendingMessageDispatch: pendingMessageDispatchApplication,
			contractAutoOrderExecution: contractAutoOrderExecutionApplication,
		},
		application.NewInterruptedWorkApplication(
			service.NewReplicaPresenceService(
				persistence.NewReplicaHeartbeatRepository(database), clock.NewSystemClockProxy(),
				applicationConfig.Replica.Name, applicationConfig.Replica.HeartbeatInterval),
			assistantConversationService, kCandleIngestionService, contractKCandleIngestionService,
			backtestRunService, symbolScreeningRunService),
		contractSeriesApplications{
			fundingRate:       contractFundingRateApplication,
			positionStatistic: contractPositionStatisticApplication,
			tradingSymbol:     contractTradingSymbolApplication,
			maintenanceMargin: contractMaintenanceMarginTierApplication,
		},
		backgroundRunApplications{backtest: backtestRunApplication, symbolScreening: symbolScreeningApplication},
		nil
}

// backgroundRunApplications are the queued runs the routes accept and background workers carry out.
type backgroundRunApplications struct {
	backtest        *application.BacktestRunApplication
	symbolScreening *application.SymbolScreeningApplication
}

type liveFollowApplications struct {
	spot     *application.KCandleFollowApplication
	contract *application.KCandleContractFollowApplication
}

func (liveFollowApplications liveFollowApplications) Stop() {
	liveFollowApplications.spot.Stop()
	liveFollowApplications.contract.Stop()
}

// strategyBotJobApplications groups the bot use cases that run as background jobs.
type strategyBotJobApplications struct {
	run                    *application.StrategyBotRunApplication
	pendingMessageDispatch *application.PendingMessageDispatchApplication
	// contractAutoOrderExecution carries out the auto orders contract rounds queue.
	contractAutoOrderExecution *application.ContractAutoOrderExecutionApplication
}

// contractSeriesApplications groups the contract use cases that run their own background rounds.
type contractSeriesApplications struct {
	fundingRate       *application.ContractFundingRateApplication
	positionStatistic *application.ContractPositionStatisticApplication
	tradingSymbol     *application.ContractTradingSymbolApplication
	maintenanceMargin *application.ContractMaintenanceMarginTierApplication
}

// assistantQueriesFor is the complete list of what the assistant may do; deleting scripts and strategies and bot
// control are absent by design (removing chart drawings reaches only the assistant's own), and each query calls the same use case a person does.
func assistantQueriesFor(
	tradingSymbolApplication *application.TradingSymbolApplication,
	kCandleApplication *application.KCandleApplication,
	indicatorCalculationApplication *application.IndicatorCalculationApplication,
	strategyScriptApplication *application.StrategyScriptApplication,
	tradingStrategyApplication *application.TradingStrategyApplication,
	tradingStrategyBacktestApplication *application.TradingStrategyBacktestApplication,
	assistantRevisionApplication *application.AssistantRevisionApplication,
	chartDrawingApplication *application.ChartDrawingApplication,
	candleLimit int,
	chartDrawingLimits vo.ChartDrawingLimitsVo,
) []domaininterface.IAssistantQuery {
	return []domaininterface.IAssistantQuery{
		assistantqueries.NewTradingSymbolListAssistantQuery(tradingSymbolApplication),
		assistantqueries.NewKCandleSeriesAssistantQuery(kCandleApplication, candleLimit),
		assistantqueries.NewKCandleRangeAssistantQuery(kCandleApplication, candleLimit),
		assistantqueries.NewIndicatorCalculationAssistantQuery(indicatorCalculationApplication),
		assistantqueries.NewStrategyScriptListAssistantQuery(strategyScriptApplication),
		assistantqueries.NewStrategyScriptGetAssistantQuery(strategyScriptApplication),
		assistantqueries.NewStrategyScriptCreateAssistantQuery(strategyScriptApplication, assistantRevisionApplication),
		assistantqueries.NewStrategyScriptUpdateAssistantQuery(assistantRevisionApplication),
		assistantqueries.NewTradingStrategyListAssistantQuery(tradingStrategyApplication),
		assistantqueries.NewTradingStrategyGetAssistantQuery(tradingStrategyApplication),
		assistantqueries.NewTradingStrategyCreateAssistantQuery(tradingStrategyApplication, assistantRevisionApplication),
		assistantqueries.NewTradingStrategyUpdateAssistantQuery(assistantRevisionApplication),
		assistantqueries.NewTradingStrategyBacktestAssistantQuery(tradingStrategyBacktestApplication),
		assistantqueries.NewChartDrawingCreateAssistantQuery(chartDrawingApplication, chartDrawingLimits),
		assistantqueries.NewChartDrawingListAssistantQuery(chartDrawingApplication),
		assistantqueries.NewChartDrawingRemoveAssistantQuery(chartDrawingApplication),
	}
}

// jobLeadershipApplicationFor decides which replica runs the once-per-system jobs.
func jobLeadershipApplicationFor(
	database *gorm.DB, applicationConfig config.ApplicationConfig,
) *application.JobLeadershipApplication {
	return application.NewJobLeadershipApplication(service.NewJobLeadershipService(
		persistence.NewJobLeadershipLeaseRepository(database),
		clock.NewSystemClockProxy(),
		domains.NewJobLeadershipTermDomain(
			applicationConfig.JobLeadership.LeaseDuration, applicationConfig.JobLeadership.SafetyMargin),
		applicationConfig.Replica.Name))
}

func backgroundJobsFor(
	applicationConfig config.ApplicationConfig,
	jobLeadershipApplication *application.JobLeadershipApplication,
	interruptedWorkApplication *application.InterruptedWorkApplication,
	kCandleFollowApplication *application.KCandleFollowApplication,
	kCandleIngestionApplication *application.KCandleIngestionApplication,
	kCandleContractIngestionApplication *application.KCandleContractIngestionApplication,
	kCandleSummaryApplication *application.KCandleSummaryApplication,
	strategyBotJobs strategyBotJobApplications,
	contractSeries contractSeriesApplications,
	backgroundRuns backgroundRunApplications,
) []domaininterface.IBackgroundJob {
	// The one job the switch does not turn off: a replica serving requests is alive whether or not it does background work.
	replicaHeartbeatJob := job.NewReplicaHeartbeatJob(
		interruptedWorkApplication, applicationConfig.Replica.HeartbeatInterval)
	if !applicationConfig.BackgroundJobsEnabled {
		return []domaininterface.IBackgroundJob{replicaHeartbeatJob}
	}

	kCandleIngestionJob := job.NewKCandleIngestionJob(
		kCandleIngestionApplication, jobLeadershipApplication, job.KCandleIngestionInterval)

	// Separate from the spot round so one unresponsive venue cannot hold up the other.
	contractKCandleIngestionJob := job.NewContractKCandleIngestionJob(
		kCandleContractIngestionApplication, jobLeadershipApplication, job.KCandleIngestionInterval)

	// Its own job so a stalled ingestion round cannot delay a market that has just opened.
	liveFollowRosterJob := job.NewLiveFollowRosterJob(
		kCandleFollowApplication, jobLeadershipApplication, job.LiveFollowRosterInterval,
		// Half the duty's safety margin, so a replica leaving duty lets go of the places, refresh included,
		// before the next replica can take the duty and the places.
		applicationConfig.JobLeadership.SafetyMargin/2)

	// One scan over stored bot state rather than a goroutine per bot, so a restart loses at most one interval.
	strategyBotScanJob := job.NewStrategyBotScanJob(
		strategyBotJobs.run, applicationConfig.StrategyBot.ScanInterval)

	// On every replica, beside the scans that queue the messages.
	pendingMessageDispatchJob := job.NewPendingMessageDispatchJob(
		strategyBotJobs.pendingMessageDispatch, applicationConfig.PendingMessage.DispatchInterval)

	// On every replica too, beside the scans that queue the orders.
	contractAutoOrderExecutionJob := job.NewContractAutoOrderExecutionJob(
		strategyBotJobs.contractAutoOrderExecution, applicationConfig.AutoOrder.DispatchInterval)

	// First, so the duty is being kept fresh before any job asks about it.
	jobLeadershipLeaseJob := job.NewJobLeadershipLeaseJob(
		jobLeadershipApplication, applicationConfig.JobLeadership.RenewInterval)

	// On duty, so what a vanished replica left running is marked failed without waiting for a restart.
	interruptedWorkSweepJob := job.NewInterruptedWorkSweepJob(
		interruptedWorkApplication, jobLeadershipApplication, job.InterruptedWorkSweepInterval)

	// On every replica: each takes queued replays up to its own worker count.
	backtestRunWorkerJob := job.NewBacktestRunWorkerJob(
		backgroundRuns.backtest, applicationConfig.BacktestRun.PollInterval)

	// On duty, since clearing out ended runs needs doing once.
	backtestRunRetentionJob := job.NewBacktestRunRetentionJob(
		backgroundRuns.backtest, jobLeadershipApplication, job.BacktestRunRetentionInterval)

	// On duty only: one replica screens, so the whole system runs one screening at a time.
	symbolScreeningRunWorkerJob := job.NewSymbolScreeningRunWorkerJob(
		backgroundRuns.symbolScreening, jobLeadershipApplication, applicationConfig.SymbolScreening.PollInterval)

	symbolScreeningRetentionJob := job.NewSymbolScreeningRetentionJob(
		backgroundRuns.symbolScreening, jobLeadershipApplication, job.SymbolScreeningRetentionInterval)

	backgroundJobs := []domaininterface.IBackgroundJob{
		replicaHeartbeatJob, jobLeadershipLeaseJob, interruptedWorkSweepJob,
		kCandleIngestionJob, contractKCandleIngestionJob, liveFollowRosterJob, strategyBotScanJob,
		pendingMessageDispatchJob, contractAutoOrderExecutionJob, backtestRunWorkerJob, backtestRunRetentionJob,
		symbolScreeningRunWorkerJob, symbolScreeningRetentionJob,
	}

	if applicationConfig.KCandleSummaryInterval > 0 {
		backgroundJobs = append(backgroundJobs, job.NewKCandleSummaryJob(
			kCandleSummaryApplication, jobLeadershipApplication, applicationConfig.KCandleSummaryInterval))
	}

	// Each contract series is its own job so a slow one cannot hold up the others; each can be switched off alone.
	contractIngestion := applicationConfig.ContractIngestion
	if contractIngestion.FundingRateIngestionInterval > 0 {
		backgroundJobs = append(backgroundJobs, job.NewContractFundingRateIngestionJob(
			contractSeries.fundingRate, jobLeadershipApplication, contractIngestion.FundingRateIngestionInterval))
	}
	if contractIngestion.PositionStatisticIngestionInterval > 0 {
		backgroundJobs = append(backgroundJobs, job.NewContractPositionStatisticIngestionJob(
			contractSeries.positionStatistic, jobLeadershipApplication, contractIngestion.PositionStatisticIngestionInterval))
	}
	if contractIngestion.TradingSpecificationRefreshInterval > 0 {
		backgroundJobs = append(backgroundJobs, job.NewContractTradingSpecificationRefreshJob(
			contractSeries.tradingSymbol, jobLeadershipApplication, contractIngestion.TradingSpecificationRefreshInterval))
	}

	// Only with account credentials; without them the round could ask nothing.
	if contractIngestion.MaintenanceMarginTierRefreshInterval > 0 && contractIngestion.HasAccountCredentials() {
		backgroundJobs = append(backgroundJobs, job.NewContractMaintenanceMarginTierRefreshJob(
			contractSeries.maintenanceMargin, jobLeadershipApplication, contractIngestion.MaintenanceMarginTierRefreshInterval))
	}

	return backgroundJobs
}

// venuePacers holds one pacer per venue allowance, shared by every proxy that spends it, because the
// venue counts requests per host rather than per kind of question.
type venuePacers struct {
	crypto marketdata.RequestPacer
	// cryptoContract is separate from spot because the two venues count allowances apart.
	cryptoContract marketdata.RequestPacer
	// cryptoContractStatistics is the venue's separate allowance for position statistics.
	cryptoContractStatistics marketdata.RequestPacer
	// cryptoContractArchive is a separate file host with its own allowance.
	cryptoContractArchive marketdata.RequestPacer
	// cryptoContractTrades keeps gathering footprints from ever spending the allowance candle ingestion needs.
	cryptoContractTrades marketdata.RequestPacer
	taiwanStock          marketdata.RequestPacer
}

func newVenuePacers(applicationConfig config.ApplicationConfig) venuePacers {
	return venuePacers{
		crypto: marketdata.NewRequestPacer(
			applicationConfig.Ingestion.MarketDataRequestsPerMinute),
		cryptoContract: marketdata.NewRequestPacer(
			applicationConfig.ContractIngestion.RequestsPerMinute),
		cryptoContractStatistics: marketdata.NewRequestPacer(
			applicationConfig.ContractIngestion.StatisticsRequestsPerMinute),
		cryptoContractArchive: marketdata.NewRequestPacer(
			applicationConfig.ContractIngestion.PositionStatisticArchiveRequestsPerMinute),
		cryptoContractTrades: marketdata.NewRequestPacer(
			applicationConfig.ContractOrderFlow.LiveRequestsPerMinute),
		taiwanStock: marketdata.NewRequestPacer(
			applicationConfig.TaiwanStock.RequestsPerMinute),
	}
}

func marketDataProxyFor(
	applicationConfig config.ApplicationConfig, venuePacers venuePacers,
) domaininterface.IMarketDataProxy {
	return marketdata.NewMarketRoutedMarketDataProxy(
		map[vo.MarketVo]domaininterface.IMarketDataProxy{
			vo.MarketCrypto: marketdata.NewBinanceMarketDataProxy(
				applicationConfig.Ingestion.MarketDataBaseUrl,
				applicationConfig.Ingestion.MarketDataRequestTimeout,
				venuePacers.crypto,
			),
			vo.MarketTaiwanStock: marketdata.NewFugleMarketDataProxy(
				applicationConfig.TaiwanStock.IntradayCandlesUrl,
				applicationConfig.TaiwanStock.HistoricalCandlesUrl,
				applicationConfig.TaiwanStock.ApiKey,
				// 給市場本身而不是時段，讓它能跳過窗口中間的休市日。
				domains.NewMarketCatalogDomain(applicationConfig.MarketRules).
					MarketOf(string(vo.MarketTaiwanStock)),
				clock.NewSystemClockProxy(),
				applicationConfig.TaiwanStock.RequestTimeout,
				venuePacers.taiwanStock,
			),
		})
}

func liveMarketDataProxyFor(
	applicationConfig config.ApplicationConfig, venuePacers venuePacers,
) domaininterface.ILiveMarketDataProxy {
	return marketdata.NewMarketRoutedLiveMarketDataProxy(
		map[vo.MarketVo]domaininterface.ILiveMarketDataProxy{
			vo.MarketCrypto: marketdata.NewBinanceLiveMarketDataProxy(
				applicationConfig.LiveFollow.MarketDataStreamUrl),
			// Same venue and pacer as stored history, so live and stored figures agree and share one allowance.
			vo.MarketTaiwanStock: marketdata.NewFugleIntradayLiveMarketDataProxy(
				applicationConfig.TaiwanStock.IntradayCandlesUrl,
				applicationConfig.TaiwanStock.ApiKey,
				applicationConfig.TaiwanStock.LiveCandleInterval,
				applicationConfig.TaiwanStock.RequestsPerMinute,
				applicationConfig.LiveFollow.QuietTimeout,
				applicationConfig.TaiwanStock.RequestTimeout,
				venuePacers.taiwanStock),
		})
}

func symbolLookupProxyFor(
	applicationConfig config.ApplicationConfig, venuePacers venuePacers,
) domaininterface.ISymbolLookupProxy {
	return marketdata.NewMarketRoutedSymbolLookupProxy(
		map[vo.MarketVo]domaininterface.ISymbolLookupProxy{
			vo.MarketCrypto: marketdata.NewBinanceSymbolLookupProxy(
				applicationConfig.Ingestion.SymbolCatalogUrl,
				applicationConfig.Ingestion.MarketDataRequestTimeout,
				venuePacers.crypto),
			vo.MarketTaiwanStock: marketdata.NewFugleSymbolLookupProxy(
				applicationConfig.TaiwanStock.TickerUrl,
				applicationConfig.TaiwanStock.ApiKey,
				applicationConfig.TaiwanStock.RequestTimeout,
				venuePacers.taiwanStock),
		})
}
