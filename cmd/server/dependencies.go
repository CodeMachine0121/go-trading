package main

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/config"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/controller/middlewares"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/clock"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/security"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/livefollow"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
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
	summaries          kCandleSummaryFeature
	follows            livefollow.Feature
	pendingMessages    pendingMessageFeature
	autoOrders         autoOrderFeature
	backtests          backtest.Feature
	bots               strategybot.Feature
	screenings         symbolscreening.Feature
	replicas           replicaFeature
}

// registerRoutes is the composition root: it registers every feature once, each after the ones it is built on.
// An error means the program must not start.
func registerRoutes(
	engine *gin.Engine, database *gorm.DB, applicationConfig config.ApplicationConfig,
) (registeredFeatures, error) {
	stored := newRepositories(database)
	systemClock := clock.NewSystemClockProxy()
	accessTokens := security.NewCachingAccessTokenProxy(
		security.NewJwtAccessTokenProxy(applicationConfig.Authentication.AccessTokenSigningKey),
		systemClock.Now,
		accessTokenCacheTtl,
		accessTokenCacheCapacity,
	)

	engine.Use(middlewares.NewCorsMiddleware(applicationConfig.CorsAllowedOrigins).Handle)
	requestGuards, refusal := requestAdmissionDeps{
		settings:     applicationConfig.RequestLimit,
		clock:        systemClock,
		accessTokens: accessTokens,
	}.register(engine)
	if refusal != nil {
		return registeredFeatures{}, refusal
	}

	// After the request guards, so that unreadable proxy ranges are the reason given when both refuse.
	outside, refusal := newProxies(applicationConfig, systemClock, accessTokens)
	if refusal != nil {
		return registeredFeatures{}, refusal
	}

	engine.GET("/health", func(context *gin.Context) {
		context.JSON(http.StatusOK, gin.H{"status": "Healthy"})
	})

	base := foundation{
		settings: applicationConfig,
		clock:    systemClock,
		markets:  market.NewMarketCatalogDomain(applicationConfig.MarketRules),
		stored:   stored,
		outside:  outside,
	}

	// Built first because every owned resource sits behind sign-in.
	users := userDeps{foundation: base, credentialRequest: requestGuards.credentialRequest}.register(engine)
	guards := users.guards

	connectorAuthorizationDeps{
		foundation: base, signInGuards: guards, requestGuards: requestGuards, users: users,
	}.register(engine)
	telegram := telegramDeliveryDeps{foundation: base, signInGuards: guards}.register(engine)
	symbols := tradingSymbolDeps{foundation: base, signInGuards: guards}.register(engine)
	tradingKeys := binanceTradingKeyDeps{foundation: base, signInGuards: guards}.register(engine)

	candles := kCandleDeps{foundation: base, signInGuards: guards}.register(engine)
	contractMarketData := contractMarketDataDeps{foundation: base, signInGuards: guards}.register(engine)
	contractCandles := contractKCandleDeps{
		foundation: base, signInGuards: guards, contractMarketData: contractMarketData,
	}.register(engine)
	watchlistDeps{
		foundation: base, signInGuards: guards, symbols: symbols, candles: candles, contractCandles: contractCandles,
		contractMarketData: contractMarketData,
	}.register(engine)

	orderFlow := contractOrderFlowDeps{foundation: base}.register()
	drawings := chartDrawingDeps{
		foundation: base, signInGuards: guards, candles: candles, contractCandles: contractCandles,
	}.register(engine)
	summaries := kCandleSummaryDeps{
		foundation: base, candles: candles, contractCandles: contractCandles,
	}.register()
	follows := liveFollowDeps{
		foundation: base, signInGuards: guards, liveStream: requestGuards.liveStream,
	}.register(engine)

	above := newUpwardServices(base)
	pendingMessages := pendingMessageDeps{foundation: base, above: above, telegram: telegram}.register()
	scripts := strategyScriptDeps{foundation: base, signInGuards: guards, above: above}.register(engine)
	autoOrders := autoOrderDeps{foundation: base, above: above}.register()
	indicators := indicatorDeps{
		foundation: base, signInGuards: guards, candles: candles, contractCandles: contractCandles, orderFlow: orderFlow,
		scripts: scripts,
	}.register(engine)

	strategies := tradingStrategyDeps{
		foundation: base, signInGuards: guards, above: above, scripts: scripts,
	}.register(engine)
	backtests := backtestDeps{
		foundation: base, signInGuards: guards, orderFlow: orderFlow, scripts: scripts, strategies: strategies,
	}.register(engine)

	bots := strategyBotDeps{
		foundation: base, signInGuards: guards, above: above, telegram: telegram, tradingKeys: tradingKeys,
		candles: candles, contractCandles: contractCandles, orderFlow: orderFlow, pendingMessages: pendingMessages,
		scripts: scripts, strategies: strategies,
	}.register(engine)

	screenings := symbolScreeningDeps{
		foundation: base, signInGuards: guards, above: above, backtests: backtests,
	}.register(engine)
	tradeJournalDeps{
		foundation: base, signInGuards: guards, above: above, strategies: strategies, backtests: backtests,
	}.register(engine)

	assistants := assistantDeps{
		foundation: base, signInGuards: guards, symbols: symbols, candles: candles, drawings: drawings,
		scripts: scripts, indicators: indicators, strategies: strategies, backtests: backtests,
	}.register(engine)
	replicas := replicaDeps{
		foundation: base, candles: candles, contractCandles: contractCandles, backtests: backtests,
		assistants: assistants, screenings: screenings,
	}.register()

	return registeredFeatures{
		symbols:            symbols,
		candles:            candles,
		contractMarketData: contractMarketData,
		contractCandles:    contractCandles,
		summaries:          summaries,
		follows:            follows,
		pendingMessages:    pendingMessages,
		autoOrders:         autoOrders,
		backtests:          backtests,
		bots:               bots,
		screenings:         screenings,
		replicas:           replicas,
	}, nil
}
