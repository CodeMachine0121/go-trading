package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/controller"
)

// watchlistDeps is what the watchlist feature needs of the rest of the program.
type watchlistDeps struct {
	foundation
	signInGuards
	symbols            tradingSymbolFeature
	candles            kCandleFeature
	contractCandles    contractKCandleFeature
	contractMarketData contractMarketDataFeature
}

func (deps watchlistDeps) register(engine gin.IRouter) {
	watchlistController := controller.NewWatchlistController(application.NewWatchlistApplication(
		deps.symbols.service,
		deps.candles.ingestionService,
	))

	engine.POST("/watchlist", deps.requiresSignIn, watchlistController.AddToWatchlist)
	engine.DELETE("/watchlist/:symbol", deps.requiresSignIn, watchlistController.RemoveFromWatchlist)

	contractWatchlistController := controller.NewContractWatchlistController(application.NewContractWatchlistApplication(
		deps.symbols.contractService,
		deps.contractCandles.ingestionService,
		deps.contractMarketData.fundingRateService,
		deps.contractMarketData.positionStatisticService,
		deps.contractMarketData.maintenanceMarginTierService,
	))

	engine.POST("/contract-watchlist", deps.requiresSignIn, contractWatchlistController.AddToWatchlist)
	engine.DELETE("/contract-watchlist/:symbol", deps.requiresSignIn, contractWatchlistController.RemoveFromWatchlist)
}
