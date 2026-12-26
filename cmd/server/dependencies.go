package main

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/CodeMachine0121/go-trading/internal/assistant"
	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/chartdrawing"
	"github.com/CodeMachine0121/go-trading/internal/config"
	"github.com/CodeMachine0121/go-trading/internal/connectorauthorization"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/security"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandlesummary"
	"github.com/CodeMachine0121/go-trading/internal/livefollow"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/replica"
	"github.com/CodeMachine0121/go-trading/internal/requestadmission"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/watchlist"
)

const (
	accessTokenCacheTtl      = 30 * time.Second
	accessTokenCacheCapacity = 10000
)

// registeredFeatures are the features the start, the background jobs and the shutdown go on using. They must be the
// instances the routes use, such as the ingestion that remembers which markets are closed today.
type registeredFeatures struct {
	symbols            tradingsymbol.Feature
	candles            kcandle.Feature
	contractMarketData contractmarketdata.Feature
	contractCandles    contractkcandle.Feature
	summaries          *kcandlesummary.KCandleSummaryApplication
	follows            livefollow.Feature
	pendingMessages    *pendingmessage.PendingMessageDispatchApplication
	autoOrders         *autoorder.ContractAutoOrderExecutionApplication
	backtests          backtest.Feature
	bots               strategybot.Feature
	screenings         symbolscreening.Feature
	interruptedWork    *replica.InterruptedWorkApplication
}

// registerFeatures is the composition root: it builds every feature once, from the lowest to the highest, each after the
// ones it is built on, and registers its routes. An error means the program must not start.
func registerFeatures(
	engine *gin.Engine, database *gorm.DB, settings config.ApplicationConfig,
) (registeredFeatures, error) {
	stored := newRepositories(database)
	markets := market.NewMarketCatalogDomain(settings.MarketRules)
	accessTokens := security.NewCachingAccessTokenProxy(
		security.NewJwtAccessTokenProxy(settings.Authentication.AccessTokenSigningKey),
		currentTime,
		accessTokenCacheTtl,
		accessTokenCacheCapacity,
	)

	// Before any route: gin copies the middleware of the engine into a route when the route is registered.
	engine.Use(NewCorsMiddleware(settings.CorsAllowedOrigins).Handle)

	requestLimit := settings.RequestLimit
	requestRateLimitMiddleware, liveStreamLimitMiddleware, refusal := requestadmission.Register(engine, requestadmission.Deps{
		AccessTokens:         accessTokens,
		Now:                  currentTime,
		TrustedProxyRanges:   requestLimit.TrustedProxyCidrs,
		ClientAddressHeaders: requestLimit.ClientIpHeaders,
		IntrospectionPath:    connectorauthorization.IntrospectionPath,
		BodyLimitBytes:       requestLimit.BodyLimitBytes,
		RequestBudget: requestadmission.RequestBudgetVo{
			RequestsPerMinute: requestLimit.RequestsPerMinute,
			Burst:             requestLimit.RequestBurst,
		},
		CredentialRequestBudget: requestadmission.RequestBudgetVo{
			RequestsPerMinute: requestLimit.CredentialRequestsPerMinute,
			Burst:             requestLimit.CredentialRequestBurst,
		},
		ConnectorTokenRequestBudget: requestadmission.RequestBudgetVo{
			RequestsPerMinute: requestLimit.OAuthTokenRequestsPerMinute,
			Burst:             requestLimit.OAuthTokenRequestBurst,
		},
		IntrospectionRequestBudget: requestadmission.RequestBudgetVo{
			RequestsPerMinute: requestLimit.IntrospectionRequestsPerMinute,
			Burst:             requestLimit.IntrospectionRequestBurst,
		},
		LiveStreamCapacity: requestadmission.LiveStreamCapacityVo{
			PerRequester: requestLimit.LiveStreamsPerClient,
			Total:        requestLimit.LiveStreamsTotal,
		},
	})
	if refusal != nil {
		return registeredFeatures{}, refusal
	}

	// After the request guards, so that unreadable proxy ranges are the reason given when both refuse.
	outside, refusal := newProxies(settings, accessTokens)
	if refusal != nil {
		return registeredFeatures{}, refusal
	}

	engine.GET("/health", func(context *gin.Context) {
		context.JSON(http.StatusOK, gin.H{"status": "Healthy"})
	})

	// Built first because every owned resource sits behind sign-in.
	sessionLifetimes := user.SessionLifetimesVo{
		AccessToken:  settings.Authentication.AccessTokenLifetime,
		RefreshToken: settings.Authentication.RefreshTokenLifetime,
	}
	userService, userIdentityMemory, authenticationMiddleware := user.Register(engine, user.Deps{
		Users:            stored.user,
		Sessions:         stored.session,
		PasswordProofs:   outside.passwordProof,
		AccessTokens:     outside.accessToken,
		RefreshTokens:    outside.refreshToken,
		Now:              currentTime,
		SessionLifetimes: sessionLifetimes,
		AccountActivationPolicy: user.AccountActivationPolicyVo{
			RequestMailbox: settings.AccountActivation.RequestMailbox,
			SubjectPrefix:  settings.AccountActivation.SubjectPrefix,
		},
		SignInLockoutPolicy: user.SignInLockoutPolicyVo{
			FailureThreshold: settings.SignInLockout.FailureThreshold,
			LockoutDuration:  settings.SignInLockout.LockoutDuration,
		},
		UserCacheTtl:      settings.Authentication.UserCacheTtl,
		CredentialRequest: requestRateLimitMiddleware.HandleCredentialRequest,
	})

	// One of these stands before every route except health, sign-in and connector authorization: each needs an activated
	// sign-in, reading market data included.
	requiresSignIn := authenticationMiddleware.Handle
	requiresWebSignIn := authenticationMiddleware.HandleWebSignIn
	requiresAdministrator := authenticationMiddleware.HandleAdministrator

	connectorauthorization.Register(engine, connectorauthorization.Deps{
		Clients:               stored.connectorClient,
		AuthorizationRequests: stored.connectorAuthorizationRequest,
		AuthorizationCodes:    stored.connectorAuthorizationCode,
		SessionChains:         stored.session,
		Users:                 stored.user,
		UserIdentities:        userIdentityMemory,
		Sessions:              userService,
		AccessTokens:          outside.accessToken,
		RefreshTokens:         outside.refreshToken,
		OpaqueIdentifiers:     outside.opaqueIdentifier,
		Now:                   currentTime,
		SessionLifetimes:      sessionLifetimes,
		AuthorizationPolicy: connectorauthorization.ConnectorAuthorizationPolicyVo{
			PublicBaseUrl:       settings.ConnectorAuthorization.PublicBaseUrl,
			FrontendBaseUrl:     settings.ConnectorAuthorization.FrontendBaseUrl,
			RequestLifetime:     10 * time.Minute,
			CodeLifetime:        5 * time.Minute,
			TrustedRedirectUris: settings.ConnectorAuthorization.TrustedRedirectUris,
		},
		RequiresWebSignIn:     requiresWebSignIn,
		CredentialRequest:     requestRateLimitMiddleware.HandleCredentialRequest,
		ConnectorTokenRequest: requestRateLimitMiddleware.HandleConnectorTokenRequest,
		IntrospectionRequest:  requestRateLimitMiddleware.HandleIntrospectionRequest,
	})
	telegramDeliveryService := telegramdelivery.Register(engine, telegramdelivery.Deps{
		Deliveries:     stored.telegramDelivery,
		SecretSeal:     outside.secretSeal,
		Messages:       outside.telegramMessage,
		RequiresSignIn: requiresSignIn,
	})
	symbols := tradingsymbol.Register(engine, tradingsymbol.Deps{
		TradingSymbols:         stored.tradingSymbol,
		ContractTradingSymbols: stored.contractTradingSymbol,
		HeldSymbols:            stored.kCandle,
		HeldContractSymbols:    stored.kCandleContract,
		SymbolLookup:           outside.symbolLookup,
		ContractSymbolLookup:   outside.contractSymbolLookup,
		Now:                    currentTime,
		Markets:                markets,
		RequiresSignIn:         requiresSignIn,
	})
	binanceTradingKeyService := binancetradingkey.Register(engine, binancetradingkey.Deps{
		TradingKeys:       stored.binanceTradingKey,
		SecretSeal:        outside.secretSeal,
		Verifications:     outside.tradingKeyVerification,
		RequiresSignIn:    requiresSignIn,
		RequiresWebSignIn: requiresWebSignIn,
	})

	candles := kcandle.Register(engine, kcandle.Deps{
		KCandles:                      stored.kCandle,
		SummaryDays:                   stored.kCandleSummaryDay,
		HistorySyncRuns:               stored.kCandleHistorySyncRun,
		MarketData:                    outside.marketData,
		TradingSymbols:                stored.tradingSymbol,
		TradingSymbolRegistrar:        stored.tradingSymbol,
		Now:                           currentTime,
		Sleep:                         time.Sleep,
		Markets:                       markets,
		ReplicaName:                   settings.Replica.Name,
		QueryMaxResults:               settings.KCandleQueryMaxResults,
		RoundCandleCount:              settings.Ingestion.RoundCandleCount,
		BackfillLookback:              settings.Ingestion.BackfillLookback,
		HistorySyncMaxLookbackDays:    settings.Ingestion.HistorySyncMaxLookbackDays,
		HistorySyncMaxConcurrentSyncs: settings.Ingestion.HistorySyncMaxConcurrentSyncs,
		RequiresSignIn:                requiresSignIn,
	})
	contractMarketData := contractmarketdata.Register(engine, contractmarketdata.Deps{
		FundingRateSettlements:   stored.contractFundingRateSettlement,
		PositionStatistics:       stored.contractPositionStatistic,
		MaintenanceMarginTiers:   stored.contractMaintenanceMarginTier,
		ContractTradingSymbols:   stored.contractTradingSymbol,
		FundingRateSource:        outside.contractFundingRate,
		PositionStatisticSource:  outside.contractPositionStatistic,
		PositionStatisticArchive: outside.contractPositionStatisticArchive,
		MaintenanceMarginSource:  outside.contractMaintenanceMarginTier,
		Now:                      currentTime,
		QueryMaxResults:          settings.KCandleQueryMaxResults,
		RequiresSignIn:           requiresSignIn,
	})
	contractCandles := contractkcandle.Register(engine, contractkcandle.Deps{
		KCandles:                      stored.kCandleContract,
		SummaryDays:                   stored.kCandleContractSummaryDay,
		HistorySyncRuns:               stored.kCandleContractHistorySyncRun,
		MarketData:                    outside.contractMarketData,
		TradingSymbols:                stored.contractTradingSymbol,
		TradingSymbolRegistrar:        stored.contractTradingSymbol,
		PositionStatistics:            contractMarketData.PositionStatisticService,
		Now:                           currentTime,
		Sleep:                         time.Sleep,
		Markets:                       markets,
		ReplicaName:                   settings.Replica.Name,
		QueryMaxResults:               settings.KCandleQueryMaxResults,
		RoundCandleCount:              settings.ContractIngestion.RoundCandleCount,
		BackfillLookback:              settings.ContractIngestion.BackfillLookback,
		HistorySyncMaxLookbackDays:    settings.ContractIngestion.HistorySyncMaxLookbackDays,
		HistorySyncMaxConcurrentSyncs: settings.ContractIngestion.HistorySyncMaxConcurrentSyncs,
		RequiresSignIn:                requiresSignIn,
	})
	watchlist.Register(engine, watchlist.Deps{
		TradingSymbols:     symbols.Service,
		KCandleIngestion:   candles.IngestionService,
		ContractSymbols:    symbols.ContractService,
		ContractIngestion:  contractCandles.IngestionService,
		FundingRates:       contractMarketData.FundingRateService,
		PositionStatistics: contractMarketData.PositionStatisticService,
		MarginTiers:        contractMarketData.MaintenanceMarginTierService,
		RequiresSignIn:     requiresSignIn,
	})

	// One memory for every contract calculation, replay and bot round, so a day gathered by one is there for the others.
	contractOrderFlowService := contractorderflow.NewContractOrderFlowService(
		outside.contractTradeHistory,
		currentTime,
		contractorderflow.NewContractOrderFlowMemory(settings.ContractOrderFlow.MemoryBytes),
	)
	drawings := chartdrawing.Register(engine, chartdrawing.Deps{
		Boards:            stored.chartDrawingBoard,
		KCandles:          candles.Service,
		ContractKCandles:  contractCandles.Service,
		Limits:            settings.ChartDrawingLimits,
		RequiresSignIn:    requiresSignIn,
		RequiresWebSignIn: requiresWebSignIn,
	})
	// Only a background job fills the summaries in.
	kCandleSummaryApplication := kcandlesummary.NewKCandleSummaryApplication(kcandlesummary.NewKCandleSummaryService(
		stored.kCandle, stored.kCandleSummaryDay,
		stored.kCandleContract, stored.kCandleContractSummaryDay,
		stored.tradingSymbol, stored.contractTradingSymbol,
		currentTime, markets,
		candles.SummaryFlight, contractCandles.SummaryFlight))
	follows := livefollow.Register(engine, livefollow.Deps{
		LiveMarketData: outside.liveMarketData,
		KCandles:       stored.kCandle,
		TradingSymbols: stored.tradingSymbol,
		Snapshots:      stored.liveKCandleSnapshot,
		// The spot stream proxy at the contract address.
		ContractLiveMarketData: outside.contractLiveMarketData,
		ContractTradingSymbols: stored.contractTradingSymbol,
		Now:                    currentTime,
		Markets:                markets,
		UpdateIntervalCeiling:  settings.LiveFollow.UpdateIntervalCeiling,
		QuietTimeout:           settings.LiveFollow.QuietTimeout,
		MaximumRetryDelay:      settings.LiveFollow.MaximumRetryDelay,
		RelayInterval:          settings.LiveFollow.RelayInterval,
		RequiresSignIn:         requiresSignIn,
		LiveStream:             liveStreamLimitMiddleware.Handle,
	})

	// A lower feature asks something of these higher ones, such as whether a strategy bot still uses a strategy script.
	// They need nothing but storage and each other, so they are built before any of the features they belong to.
	strategyScriptService := strategyscript.NewStrategyScriptService(stored.strategyScript, stored.publishedStrategyScript)
	strategyBotService := strategybot.NewStrategyBotService(
		stored.strategyBot,
		stored.strategyBotRunRecord,
		stored.contractTradingSymbol,
		stored.contractMaintenanceMarginTier,
		stored.contractFundingRateSettlement,
		stored.pendingMessage,
		stored.contractAutoOrder,
		stored.transaction,
		currentTime,
	)
	tradingStrategyService := tradingstrategy.NewTradingStrategyService(stored.tradingStrategy)
	symbolScreeningProfileService := symbolscreening.NewSymbolScreeningProfileService(
		stored.symbolScreeningProfile, stored.symbolScreeningRun, strategyScriptService)
	tradeJournalLinkService := tradejournal.NewTradeJournalLinkService(
		outside.opaqueIdentifier,
		stored.strategyBotRunRecord,
		stored.strategyBot,
		settings.FrontendBaseUrl,
	)

	// Every replica sends queued messages; the queue hands each one to a single replica at a time.
	pendingMessageService := pendingmessage.NewPendingMessageService(
		stored.pendingMessage,
		strategyBotService,
		strategyBotService,
		telegramDeliveryService,
		currentTime,
		settings.Replica.Name,
		settings.PendingMessage.SendTimeout,
		settings.PendingMessage.MaxConcurrentDeliveries,
	)
	pendingMessageDispatchApplication := pendingmessage.NewPendingMessageDispatchApplication(pendingMessageService)
	scripts := strategyscript.Register(engine, strategyscript.Deps{
		Scripts:           strategyScriptService,
		StoredScripts:     stored.strategyScript,
		PublishedScripts:  stored.publishedStrategyScript,
		StrategyBots:      strategyBotService,
		TradingStrategies: tradingStrategyService,
		ScreeningProfiles: symbolScreeningProfileService,
		Now:               currentTime,
		RequiresSignIn:    requiresSignIn,
	})
	// Every replica carries out queued auto orders; the queue hands each one to a single replica at a time.
	contractAutoOrderExecutionApplication := autoorder.NewContractAutoOrderExecutionApplication(
		autoorder.NewContractAutoOrderService(
			stored.contractAutoOrder,
			strategyBotService,
			stored.strategyBot,
			stored.strategyBot,
			stored.binanceTradingKey,
			stored.contractTradingSymbol,
			stored.pendingMessage,
			stored.transaction,
			outside.secretSeal,
			outside.contractOrder,
			outside.tradingKeyVerification,
			currentTime,
			settings.Replica.Name,
			settings.AutoOrder.ExecutionTimeout,
			settings.AutoOrder.MaxConcurrentExecutions,
		))
	indicators := indicator.Register(engine, indicator.Deps{
		Scripts:                        scripts.Service,
		TradingSymbols:                 stored.tradingSymbol,
		KCandles:                       stored.kCandle,
		KCandleSummaryDays:             stored.kCandleSummaryDay,
		KCandleSummaryFlight:           candles.SummaryFlight,
		ContractKCandles:               stored.kCandleContract,
		ContractKCandleSummaryDays:     stored.kCandleContractSummaryDay,
		ContractKCandleSummaryFlight:   contractCandles.SummaryFlight,
		ContractFundingRateSettlements: stored.contractFundingRateSettlement,
		ContractPositionStatistics:     stored.contractPositionStatistic,
		ContractOrderFlow:              contractOrderFlowService,
		SpotScripts:                    outside.interactiveScripts.spot,
		ContractScripts:                outside.interactiveScripts.contract,
		Now:                            currentTime,
		Markets:                        markets,
		MaxCandleCount:                 settings.KCandleQueryMaxResults,
		RequiresSignIn:                 requiresSignIn,
	})

	strategies := tradingstrategy.Register(engine, tradingstrategy.Deps{
		Strategies:     tradingStrategyService,
		Scripts:        scripts.Service,
		StrategyBots:   strategyBotService,
		RequiresSignIn: requiresSignIn,
	})
	backtests := backtest.Register(engine, backtest.Deps{
		Scripts:                        scripts.Service,
		Strategies:                     strategies.Service,
		KCandles:                       stored.kCandle,
		TradingSymbols:                 stored.tradingSymbol,
		ContractKCandles:               stored.kCandleContract,
		ContractFundingRateSettlements: stored.contractFundingRateSettlement,
		ContractPositionStatistics:     stored.contractPositionStatistic,
		ContractTradingSymbols:         stored.contractTradingSymbol,
		ContractMaintenanceMarginTiers: stored.contractMaintenanceMarginTier,
		ContractOrderFlow:              contractOrderFlowService,
		SpotScripts:                    outside.backgroundBatchScripts.spot,
		ContractScripts:                outside.backgroundBatchScripts.contract,
		Runs:                           stored.backtestRun,
		RunResults:                     stored.backtestRunResult,
		Transactions:                   stored.transaction,
		Now:                            currentTime,
		Sleep:                          time.Sleep,
		Markets:                        markets,
		ReplicaName:                    settings.Replica.Name,
		MaxCandleCount:                 settings.BacktestMaxCandleCount,
		DefaultWarmupBarCount:          settings.BacktestDefaultWarmupBarCount,
		OnDemandTimeAllowance:          settings.BacktestTimeAllowance,
		RunTimeAllowance:               settings.BacktestRun.TimeAllowance,
		RunWorkerCount:                 settings.BacktestRun.WorkerCount,
		RunOwnerActiveLimit:            settings.BacktestRun.OwnerActiveLimit,
		RunRetention:                   settings.BacktestRun.Retention,
		RunProgressWriteEveryBars:      settings.BacktestRun.ProgressWriteEveryBars,
		RunStatusCheckInterval:         settings.BacktestRun.StatusCheckInterval,
		ParameterSweepMaximumCellCount: settings.BacktestRun.ParameterSweepMaximumCellCount,
		ParameterSweepTimeAllowance:    settings.BacktestRun.ParameterSweepTimeAllowance,
		RequiresSignIn:                 requiresSignIn,
	})
	bots := strategybot.Register(engine, strategybot.Deps{
		Service:                        strategyBotService,
		Scripts:                        scripts.Service,
		Strategies:                     strategies.Service,
		JournalLinks:                   tradeJournalLinkService,
		TelegramDelivery:               telegramDeliveryService,
		TradingKeys:                    binanceTradingKeyService,
		PendingMessages:                pendingMessageService,
		TradingSymbols:                 stored.tradingSymbol,
		KCandleService:                 candles.Service,
		KCandles:                       stored.kCandle,
		KCandleSummaryDays:             stored.kCandleSummaryDay,
		KCandleSummaryFlight:           candles.SummaryFlight,
		ContractKCandleService:         contractCandles.Service,
		ContractKCandles:               stored.kCandleContract,
		ContractKCandleSummaryDays:     stored.kCandleContractSummaryDay,
		ContractKCandleSummaryFlight:   contractCandles.SummaryFlight,
		ContractFundingRateSettlements: stored.contractFundingRateSettlement,
		ContractPositionStatistics:     stored.contractPositionStatistic,
		ContractOrderFlow:              contractOrderFlowService,
		SpotScripts:                    outside.strategyBotScripts.spot,
		ContractScripts:                outside.strategyBotScripts.contract,
		Now:                            currentTime,
		Markets:                        markets,
		MaxCandleCount:                 settings.KCandleQueryMaxResults,
		ReplicaName:                    settings.Replica.Name,
		MaxConcurrentRounds:            settings.StrategyBot.MaxConcurrentRounds,
		RoundTimeout:                   settings.StrategyBot.RoundTimeout,
		OrderFlowPreparationAllowance:  settings.ContractOrderFlow.BotPreparationAllowance,
		RequiresSignIn:                 requiresSignIn,
		RequiresWebSignIn:              requiresWebSignIn,
	})

	screenings := symbolscreening.Register(engine, symbolscreening.Deps{
		Profiles:                       symbolScreeningProfileService,
		Runs:                           stored.symbolScreeningRun,
		Candidates:                     stored.symbolScreeningCandidate,
		KCandles:                       stored.symbolScreeningKCandle,
		FundingRateSettlements:         stored.symbolScreeningFundingRateSettlement,
		Transactions:                   stored.transaction,
		ContractMarketData:             outside.contractMarketData,
		ContractSymbolLookup:           outside.contractSymbolLookup,
		ContractFundingRates:           outside.contractFundingRate,
		ContractMaintenanceMarginTiers: outside.contractMaintenanceMarginTier,
		ContractBacktests:              backtests.ContractService,
		Now:                            currentTime,
		Sleep:                          time.Sleep,
		ReplicaName:                    settings.Replica.Name,
		MaximumCandidatesPerRun:        settings.SymbolScreening.MaximumCandidatesPerRun,
		TimeAllowance:                  settings.SymbolScreening.TimeAllowance,
		DefaultWarmupBarCount:          settings.BacktestDefaultWarmupBarCount,
		RunRetention:                   settings.SymbolScreening.RunRetention,
		MarketDataRetention:            settings.SymbolScreening.MarketDataRetention,
		RequiresAdministrator:          requiresAdministrator,
	})
	tradejournal.Register(engine, tradejournal.Deps{
		ContractTradeRecords:           stored.contractTradeRecord,
		SpotTradeRecords:               stored.spotTradeRecord,
		TradeTags:                      stored.tradeTag,
		Settings:                       stored.tradeJournalSetting,
		JournalLinks:                   tradeJournalLinkService,
		TradingStrategies:              stored.tradingStrategy,
		Strategies:                     strategies.Service,
		TradingSymbols:                 stored.tradingSymbol,
		KCandles:                       stored.kCandle,
		ContractTradingSymbols:         stored.contractTradingSymbol,
		ContractKCandles:               stored.kCandleContract,
		ContractMaintenanceMarginTiers: stored.contractMaintenanceMarginTier,
		ContractFundingRateSettlements: stored.contractFundingRateSettlement,
		SignalSources:                  backtests.SignalSourceService,
		Backtests:                      backtests.Service,
		ContractBacktests:              backtests.ContractService,
		BacktestTimeAllowance:          settings.BacktestTimeAllowance,
		Now:                            currentTime,
		RequiresSignIn:                 requiresSignIn,
	})
	assistants := assistant.Register(engine, assistant.Deps{
		Conversations:            stored.conversation,
		PendingRevisions:         stored.assistantPendingRevision,
		CreatedSubjects:          stored.assistantCreatedSubject,
		Assistant:                outside.assistant,
		TradingSymbols:           symbols.Application,
		KCandles:                 candles.Application,
		Indicators:               indicators.Application,
		StrategyScripts:          scripts.Application,
		TradingStrategies:        strategies.Application,
		TradingStrategyBacktests: backtests.TradingStrategyBacktest,
		ChartDrawings:            drawings.Application,
		Now:                      currentTime,
		CandleLimit:              settings.Assistant.CandleLimit,
		ChartDrawingLimits:       settings.ChartDrawingLimits,
		RecentMessageLimit:       settings.Assistant.RecentMessageLimit,
		QueryLimit:               settings.Assistant.QueryLimit,
		DailyUsageAllowance:      settings.Assistant.DailyUsageAllowance,
		AnswerLengthLimit:        settings.Assistant.AnswerLengthLimit,
		ReplicaName:              settings.Replica.Name,
		RequiresSignIn:           requiresSignIn,
	})
	// Last, because a vanished replica may have left work of any of these features behind.
	interruptedWorkApplication := replica.NewInterruptedWorkApplication(
		replica.NewReplicaPresenceService(
			stored.replicaHeartbeat, currentTime,
			settings.Replica.Name, settings.Replica.HeartbeatInterval),
		assistants.ConversationService, candles.IngestionService, contractCandles.IngestionService,
		backtests.RunService, screenings.RunService)

	return registeredFeatures{
		symbols:            symbols,
		candles:            candles,
		contractMarketData: contractMarketData,
		contractCandles:    contractCandles,
		summaries:          kCandleSummaryApplication,
		follows:            follows,
		pendingMessages:    pendingMessageDispatchApplication,
		autoOrders:         contractAutoOrderExecutionApplication,
		backtests:          backtests,
		bots:               bots,
		screenings:         screenings,
		interruptedWork:    interruptedWorkApplication,
	}, nil
}
