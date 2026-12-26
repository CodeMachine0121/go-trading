package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
)

// contractKCandleDeps is what the contract K-candle feature needs of the rest of the program.
type contractKCandleDeps struct {
	foundation
	signInGuards
	contractMarketData contractmarketdata.Feature
}

func (deps contractKCandleDeps) register(engine gin.IRouter) contractkcandle.Feature {
	return contractkcandle.Register(engine, contractkcandle.Deps{
		KCandles:                      deps.stored.kCandleContract,
		SummaryDays:                   deps.stored.kCandleContractSummaryDay,
		HistorySyncRuns:               deps.stored.kCandleContractHistorySyncRun,
		MarketData:                    deps.outside.contractMarketData,
		TradingSymbols:                deps.stored.contractTradingSymbol,
		TradingSymbolRegistrar:        deps.stored.contractTradingSymbol,
		PositionStatistics:            deps.contractMarketData.PositionStatisticService,
		Now:                           deps.clock.Now,
		Sleep:                         deps.clock.Sleep,
		Markets:                       deps.markets,
		ReplicaName:                   deps.settings.Replica.Name,
		QueryMaxResults:               deps.settings.KCandleQueryMaxResults,
		RoundCandleCount:              deps.settings.ContractIngestion.RoundCandleCount,
		BackfillLookback:              deps.settings.ContractIngestion.BackfillLookback,
		HistorySyncMaxLookbackDays:    deps.settings.ContractIngestion.HistorySyncMaxLookbackDays,
		HistorySyncMaxConcurrentSyncs: deps.settings.ContractIngestion.HistorySyncMaxConcurrentSyncs,
		RequiresSignIn:                deps.requiresSignIn,
	})
}
