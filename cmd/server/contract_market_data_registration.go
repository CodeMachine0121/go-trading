package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
)

// contractMarketDataDeps is what the contract market data feature needs of the rest of the program.
type contractMarketDataDeps struct {
	foundation
	signInGuards
}

func (deps contractMarketDataDeps) register(engine gin.IRouter) contractmarketdata.Feature {
	return contractmarketdata.Register(engine, contractmarketdata.Deps{
		FundingRateSettlements:   deps.stored.contractFundingRateSettlement,
		PositionStatistics:       deps.stored.contractPositionStatistic,
		MaintenanceMarginTiers:   deps.stored.contractMaintenanceMarginTier,
		ContractTradingSymbols:   deps.stored.contractTradingSymbol,
		FundingRateSource:        deps.outside.contractFundingRate,
		PositionStatisticSource:  deps.outside.contractPositionStatistic,
		PositionStatisticArchive: deps.outside.contractPositionStatisticArchive,
		MaintenanceMarginSource:  deps.outside.contractMaintenanceMarginTier,
		Now:                      deps.clock.Now,
		QueryMaxResults:          deps.settings.KCandleQueryMaxResults,
		RequiresSignIn:           deps.requiresSignIn,
	})
}
