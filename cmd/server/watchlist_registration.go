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

// watchlistFeature is what the watchlist feature offers to the others.
type watchlistFeature struct {
	application         *application.TradingSymbolApplication
	contractApplication *application.ContractTradingSymbolApplication
}

func (deps watchlistDeps) register(engine gin.IRouter) watchlistFeature {
	tradingSymbolApplication := application.NewTradingSymbolApplication(
		deps.symbols.service,
		deps.candles.ingestionService,
	)

	tradingSymbolController := controller.NewTradingSymbolController(tradingSymbolApplication)

	engine.GET("/trading-symbols", deps.requiresSignIn, tradingSymbolController.ListTradingSymbols)

	engine.POST("/watchlist", deps.requiresSignIn, tradingSymbolController.AddToWatchlist)
	engine.DELETE("/watchlist/:symbol", deps.requiresSignIn, tradingSymbolController.RemoveFromWatchlist)

	contractTradingSymbolApplication := application.NewContractTradingSymbolApplication(
		deps.symbols.contractService,
		deps.contractCandles.ingestionService,
		deps.contractMarketData.fundingRateService,
		deps.contractMarketData.positionStatisticService,
		deps.contractMarketData.maintenanceMarginTierService,
	)
	contractTradingSymbolController := controller.NewContractTradingSymbolController(
		contractTradingSymbolApplication)

	engine.GET("/contract-trading-symbols", deps.requiresSignIn,
		contractTradingSymbolController.ListContractTradingSymbols)
	engine.POST("/contract-watchlist", deps.requiresSignIn, contractTradingSymbolController.AddToWatchlist)
	engine.DELETE("/contract-watchlist/:symbol", deps.requiresSignIn,
		contractTradingSymbolController.RemoveFromWatchlist)

	return watchlistFeature{
		application:         tradingSymbolApplication,
		contractApplication: contractTradingSymbolApplication,
	}
}
