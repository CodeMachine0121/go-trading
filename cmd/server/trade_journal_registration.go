package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// tradeJournalDeps is what the trade journal feature needs of the rest of the program.
type tradeJournalDeps struct {
	foundation
	signInGuards
	above      upwardServices
	strategies tradingstrategy.Feature
	backtests  backtest.Feature
}

func (deps tradeJournalDeps) register(engine gin.IRouter) {
	tradejournal.Register(engine, tradejournal.Deps{
		ContractTradeRecords:           deps.stored.contractTradeRecord,
		SpotTradeRecords:               deps.stored.spotTradeRecord,
		TradeTags:                      deps.stored.tradeTag,
		Settings:                       deps.stored.tradeJournalSetting,
		JournalLinks:                   deps.above.tradeJournalLink,
		TradingStrategies:              deps.stored.tradingStrategy,
		Strategies:                     deps.strategies.Service,
		TradingSymbols:                 deps.stored.tradingSymbol,
		KCandles:                       deps.stored.kCandle,
		ContractTradingSymbols:         deps.stored.contractTradingSymbol,
		ContractKCandles:               deps.stored.kCandleContract,
		ContractMaintenanceMarginTiers: deps.stored.contractMaintenanceMarginTier,
		ContractFundingRateSettlements: deps.stored.contractFundingRateSettlement,
		SignalSources:                  deps.backtests.SignalSourceService,
		Backtests:                      deps.backtests.Service,
		ContractBacktests:              deps.backtests.ContractService,
		BacktestTimeAllowance:          deps.settings.BacktestTimeAllowance,
		Now:                            deps.clock.Now,
		RequiresSignIn:                 deps.requiresSignIn,
	})
}
