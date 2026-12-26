package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// kCandleDeps is what the K-candle feature needs of the rest of the program.
type kCandleDeps struct {
	foundation
	signInGuards
}

func (deps kCandleDeps) register(engine gin.IRouter) kcandle.Feature {
	return kcandle.Register(engine, kcandle.Deps{
		KCandles:                      deps.stored.kCandle,
		SummaryDays:                   deps.stored.kCandleSummaryDay,
		HistorySyncRuns:               deps.stored.kCandleHistorySyncRun,
		MarketData:                    deps.outside.marketData,
		TradingSymbols:                deps.stored.tradingSymbol,
		TradingSymbolRegistrar:        deps.stored.tradingSymbol,
		Now:                           deps.clock.Now,
		Sleep:                         deps.clock.Sleep,
		Markets:                       deps.markets,
		ReplicaName:                   deps.settings.Replica.Name,
		QueryMaxResults:               deps.settings.KCandleQueryMaxResults,
		RoundCandleCount:              deps.settings.Ingestion.RoundCandleCount,
		BackfillLookback:              deps.settings.Ingestion.BackfillLookback,
		HistorySyncMaxLookbackDays:    deps.settings.Ingestion.HistorySyncMaxLookbackDays,
		HistorySyncMaxConcurrentSyncs: deps.settings.Ingestion.HistorySyncMaxConcurrentSyncs,
		RequiresSignIn:                deps.requiresSignIn,
	})
}
