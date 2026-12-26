package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// backtestDeps is what the backtest feature needs of the rest of the program.
type backtestDeps struct {
	foundation
	signInGuards
	orderFlow  contractOrderFlowFeature
	scripts    strategyscript.Feature
	strategies tradingstrategy.Feature
}

func (deps backtestDeps) register(engine gin.IRouter) backtest.Feature {
	return backtest.Register(engine, backtest.Deps{
		Scripts:                        deps.scripts.Service,
		Strategies:                     deps.strategies.Service,
		KCandles:                       deps.stored.kCandle,
		TradingSymbols:                 deps.stored.tradingSymbol,
		ContractKCandles:               deps.stored.kCandleContract,
		ContractFundingRateSettlements: deps.stored.contractFundingRateSettlement,
		ContractPositionStatistics:     deps.stored.contractPositionStatistic,
		ContractTradingSymbols:         deps.stored.contractTradingSymbol,
		ContractMaintenanceMarginTiers: deps.stored.contractMaintenanceMarginTier,
		ContractOrderFlow:              deps.orderFlow.service,
		SpotScripts:                    deps.outside.backgroundBatchScripts.spot,
		ContractScripts:                deps.outside.backgroundBatchScripts.contract,
		Runs:                           deps.stored.backtestRun,
		RunResults:                     deps.stored.backtestRunResult,
		Transactions:                   deps.stored.transaction,
		Now:                            deps.clock.Now,
		Sleep:                          deps.clock.Sleep,
		Markets:                        deps.markets,
		ReplicaName:                    deps.settings.Replica.Name,
		MaxCandleCount:                 deps.settings.BacktestMaxCandleCount,
		DefaultWarmupBarCount:          deps.settings.BacktestDefaultWarmupBarCount,
		OnDemandTimeAllowance:          deps.settings.BacktestTimeAllowance,
		RunTimeAllowance:               deps.settings.BacktestRun.TimeAllowance,
		RunWorkerCount:                 deps.settings.BacktestRun.WorkerCount,
		RunOwnerActiveLimit:            deps.settings.BacktestRun.OwnerActiveLimit,
		RunRetention:                   deps.settings.BacktestRun.Retention,
		RunProgressWriteEveryBars:      deps.settings.BacktestRun.ProgressWriteEveryBars,
		RunStatusCheckInterval:         deps.settings.BacktestRun.StatusCheckInterval,
		ParameterSweepMaximumCellCount: deps.settings.BacktestRun.ParameterSweepMaximumCellCount,
		ParameterSweepTimeAllowance:    deps.settings.BacktestRun.ParameterSweepTimeAllowance,
		RequiresSignIn:                 deps.requiresSignIn,
	})
}
