package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
)

// symbolScreeningDeps is what the symbol screening feature needs of the rest of the program.
type symbolScreeningDeps struct {
	foundation
	signInGuards
	above     upwardServices
	backtests backtest.Feature
}

func (deps symbolScreeningDeps) register(engine gin.IRouter) symbolscreening.Feature {
	return symbolscreening.Register(engine, symbolscreening.Deps{
		Profiles:                       deps.above.symbolScreeningProfile,
		Runs:                           deps.stored.symbolScreeningRun,
		Candidates:                     deps.stored.symbolScreeningCandidate,
		KCandles:                       deps.stored.symbolScreeningKCandle,
		FundingRateSettlements:         deps.stored.symbolScreeningFundingRateSettlement,
		Transactions:                   deps.stored.transaction,
		ContractMarketData:             deps.outside.contractMarketData,
		ContractSymbolLookup:           deps.outside.contractSymbolLookup,
		ContractFundingRates:           deps.outside.contractFundingRate,
		ContractMaintenanceMarginTiers: deps.outside.contractMaintenanceMarginTier,
		ContractBacktests:              deps.backtests.ContractService,
		Now:                            deps.clock.Now,
		Sleep:                          deps.clock.Sleep,
		ReplicaName:                    deps.settings.Replica.Name,
		MaximumCandidatesPerRun:        deps.settings.SymbolScreening.MaximumCandidatesPerRun,
		TimeAllowance:                  deps.settings.SymbolScreening.TimeAllowance,
		DefaultWarmupBarCount:          deps.settings.BacktestDefaultWarmupBarCount,
		RunRetention:                   deps.settings.SymbolScreening.RunRetention,
		MarketDataRetention:            deps.settings.SymbolScreening.MarketDataRetention,
		RequiresAdministrator:          deps.requiresAdministrator,
	})
}
