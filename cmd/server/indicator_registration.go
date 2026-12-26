package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// indicatorDeps is what the indicator feature needs of the rest of the program.
type indicatorDeps struct {
	foundation
	signInGuards
	candles         kcandle.Feature
	contractCandles contractkcandle.Feature
	orderFlow       contractOrderFlowFeature
	scripts         strategyscript.Feature
}

func (deps indicatorDeps) register(engine gin.IRouter) indicator.Feature {
	return indicator.Register(engine, indicator.Deps{
		Scripts:                        deps.scripts.Service,
		TradingSymbols:                 deps.stored.tradingSymbol,
		KCandles:                       deps.stored.kCandle,
		KCandleSummaryDays:             deps.stored.kCandleSummaryDay,
		KCandleSummaryFlight:           deps.candles.SummaryFlight,
		ContractKCandles:               deps.stored.kCandleContract,
		ContractKCandleSummaryDays:     deps.stored.kCandleContractSummaryDay,
		ContractKCandleSummaryFlight:   deps.contractCandles.SummaryFlight,
		ContractFundingRateSettlements: deps.stored.contractFundingRateSettlement,
		ContractPositionStatistics:     deps.stored.contractPositionStatistic,
		ContractOrderFlow:              deps.orderFlow.service,
		SpotScripts:                    deps.outside.interactiveScripts.spot,
		ContractScripts:                deps.outside.interactiveScripts.contract,
		Now:                            deps.clock.Now,
		Markets:                        deps.markets,
		MaxCandleCount:                 deps.settings.KCandleQueryMaxResults,
		RequiresSignIn:                 deps.requiresSignIn,
	})
}
