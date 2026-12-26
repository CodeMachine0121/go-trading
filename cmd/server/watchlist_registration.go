package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/watchlist"
)

// watchlistDeps is what the watchlist feature needs of the rest of the program.
type watchlistDeps struct {
	foundation
	signInGuards
	symbols            tradingsymbol.Feature
	candles            kcandle.Feature
	contractCandles    contractkcandle.Feature
	contractMarketData contractmarketdata.Feature
}

func (deps watchlistDeps) register(engine gin.IRouter) {
	watchlistController := watchlist.NewWatchlistController(watchlist.NewWatchlistApplication(
		deps.symbols.Service,
		deps.candles.IngestionService,
	))

	engine.POST("/watchlist", deps.requiresSignIn, watchlistController.AddToWatchlist)
	engine.DELETE("/watchlist/:symbol", deps.requiresSignIn, watchlistController.RemoveFromWatchlist)

	contractWatchlistController := watchlist.NewContractWatchlistController(watchlist.NewContractWatchlistApplication(
		deps.symbols.ContractService,
		deps.contractCandles.IngestionService,
		deps.contractMarketData.FundingRateService,
		deps.contractMarketData.PositionStatisticService,
		deps.contractMarketData.MaintenanceMarginTierService,
	))

	engine.POST("/contract-watchlist", deps.requiresSignIn, contractWatchlistController.AddToWatchlist)
	engine.DELETE("/contract-watchlist/:symbol", deps.requiresSignIn, contractWatchlistController.RemoveFromWatchlist)
}
