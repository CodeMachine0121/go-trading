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
	watchlist.Register(engine, watchlist.Deps{
		TradingSymbols:     deps.symbols.Service,
		KCandleIngestion:   deps.candles.IngestionService,
		ContractSymbols:    deps.symbols.ContractService,
		ContractIngestion:  deps.contractCandles.IngestionService,
		FundingRates:       deps.contractMarketData.FundingRateService,
		PositionStatistics: deps.contractMarketData.PositionStatisticService,
		MarginTiers:        deps.contractMarketData.MaintenanceMarginTierService,
		RequiresSignIn:     deps.requiresSignIn,
	})
}
