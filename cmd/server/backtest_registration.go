package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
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

// backtestFeature is what the backtest feature offers to the others.
type backtestFeature struct {
	runs                    *application.BacktestRunApplication
	tradingStrategyBacktest *application.TradingStrategyBacktestApplication

	runService      *service.BacktestRunService
	service         *service.BacktestService
	contractService *service.ContractBacktestService
	signalSource    *service.BacktestSignalSourceService
}

func (deps backtestDeps) register(engine gin.IRouter) backtestFeature {
	backtestService := service.NewBacktestService(
		deps.stored.kCandle,
		deps.outside.backgroundBatchScripts.spot,
		deps.clock.Now,
		deps.stored.tradingSymbol,
		deps.markets,
		deps.settings.BacktestMaxCandleCount,
		deps.settings.BacktestDefaultWarmupBarCount,
	)

	contractBacktestService := service.NewContractBacktestService(
		deps.stored.kCandleContract,
		deps.stored.contractFundingRateSettlement,
		deps.stored.contractPositionStatistic,
		deps.stored.contractTradingSymbol,
		deps.stored.contractMaintenanceMarginTier,
		deps.outside.backgroundBatchScripts.contract,
		deps.orderFlow.service,
		deps.clock.Now,
		deps.settings.BacktestMaxCandleCount,
		deps.settings.BacktestDefaultWarmupBarCount,
	)

	backtestParameterSweepService := service.NewBacktestParameterSweepService(
		backtestService, contractBacktestService, deps.settings.BacktestRun.ParameterSweepMaximumCellCount)
	// A walk-forward validation's trial cap is the sweep's own cell cap.
	backtestWalkForwardValidationService := service.NewBacktestWalkForwardValidationService(
		backtestParameterSweepService, deps.clock.Now,
		deps.settings.BacktestRun.ParameterSweepMaximumCellCount)

	backtestPortfolioService := service.NewBacktestPortfolioService(
		backtestService,
		deps.stored.tradingSymbol,
		deps.markets,
	)

	backtestRunService := service.NewBacktestRunService(
		deps.stored.backtestRun,
		deps.stored.backtestRunResult,
		deps.stored.transaction,
		deps.clock.Now,
		deps.clock.Sleep,
		backtestService,
		contractBacktestService,
		backtestParameterSweepService,
		backtestWalkForwardValidationService,
		backtestPortfolioService,
		domains.NewBacktestRunAdmissionDomain(deps.settings.BacktestRun.OwnerActiveLimit),
		deps.settings.Replica.Name,
		deps.settings.BacktestRun.TimeAllowance,
		deps.settings.BacktestRun.ParameterSweepTimeAllowance,
		deps.settings.BacktestRun.ProgressWriteEveryBars,
		deps.settings.BacktestRun.StatusCheckInterval,
	)
	backtestRunApplication := application.NewBacktestRunApplication(
		backtestRunService, deps.settings.BacktestRun.WorkerCount, deps.settings.BacktestRun.Retention)

	backtestController := controller.NewBacktestController(application.NewBacktestApplication(
		deps.scripts.Service, backtestService, contractBacktestService, backtestRunService,
		backtestParameterSweepService, backtestWalkForwardValidationService, backtestPortfolioService))
	engine.POST("/backtests", deps.requiresSignIn, backtestController.SubmitBacktest)
	engine.POST("/contract-backtests", deps.requiresSignIn, backtestController.SubmitContractBacktest)

	backtestRunController := controller.NewBacktestRunController(backtestRunApplication)
	engine.GET("/backtest-runs", deps.requiresSignIn, backtestRunController.ListRuns)
	engine.GET("/backtest-runs/:id", deps.requiresSignIn, backtestRunController.GetRun)
	engine.POST("/backtest-runs/:id/cancel", deps.requiresSignIn, backtestRunController.CancelRun)

	backtestSignalSourceService := service.NewBacktestSignalSourceService(deps.scripts.Service)
	tradingStrategyBacktestApplication := application.NewTradingStrategyBacktestApplication(
		deps.strategies.Service,
		backtestSignalSourceService,
		backtestService,
		contractBacktestService,
		backtestRunService,
		backtestParameterSweepService,
		backtestWalkForwardValidationService,
		backtestPortfolioService,
		deps.settings.BacktestTimeAllowance,
	)

	tradingStrategyBacktestController := controller.NewTradingStrategyBacktestController(
		tradingStrategyBacktestApplication)
	engine.POST("/trading-strategies/:id/backtests", deps.requiresSignIn,
		tradingStrategyBacktestController.SubmitTradingStrategyBacktest)
	engine.POST("/trading-strategies/:id/contract-backtests", deps.requiresSignIn,
		tradingStrategyBacktestController.SubmitContractTradingStrategyBacktest)

	return backtestFeature{
		runs:                    backtestRunApplication,
		tradingStrategyBacktest: tradingStrategyBacktestApplication,

		runService:      backtestRunService,
		service:         backtestService,
		contractService: contractBacktestService,
		signalSource:    backtestSignalSourceService,
	}
}
