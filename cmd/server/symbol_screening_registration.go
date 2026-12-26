package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
)

// symbolScreeningDeps is what the symbol screening feature needs of the rest of the program.
type symbolScreeningDeps struct {
	foundation
	signInGuards
	above     upwardServices
	backtests backtest.Feature
}

// symbolScreeningFeature is what the symbol screening feature offers to the others.
type symbolScreeningFeature struct {
	application *application.SymbolScreeningApplication
	runService  *service.SymbolScreeningRunService
}

func (deps symbolScreeningDeps) register(engine gin.IRouter) symbolScreeningFeature {
	symbolScreeningMarketDataService := service.NewSymbolScreeningMarketDataService(
		deps.stored.symbolScreeningKCandle,
		deps.stored.symbolScreeningFundingRateSettlement,
		deps.outside.contractMarketData,
		deps.outside.contractSymbolLookup,
		deps.outside.contractFundingRate,
		deps.outside.contractMaintenanceMarginTier,
		deps.clock.Now,
	)
	symbolScreeningRunService := service.NewSymbolScreeningRunService(
		deps.stored.symbolScreeningRun,
		deps.stored.symbolScreeningCandidate,
		deps.stored.transaction,
		deps.clock.Now,
		deps.clock.Sleep,
		symbolScreeningMarketDataService,
		deps.backtests.ContractService,
		deps.settings.Replica.Name,
		deps.settings.SymbolScreening.MaximumCandidatesPerRun,
		deps.settings.SymbolScreening.TimeAllowance,
		deps.settings.BacktestDefaultWarmupBarCount,
	)
	symbolScreeningApplication := application.NewSymbolScreeningApplication(
		deps.above.symbolScreeningProfile,
		symbolScreeningRunService,
		symbolScreeningMarketDataService,
		deps.settings.SymbolScreening.RunRetention,
		deps.settings.SymbolScreening.MarketDataRetention,
	)
	symbolScreeningController := controller.NewSymbolScreeningController(symbolScreeningApplication)
	engine.GET("/symbol-screening-profiles", deps.requiresAdministrator, symbolScreeningController.ListProfiles)
	engine.POST("/symbol-screening-profiles", deps.requiresAdministrator, symbolScreeningController.CreateProfile)
	engine.GET("/symbol-screening-profiles/:id", deps.requiresAdministrator, symbolScreeningController.GetProfile)
	engine.PUT("/symbol-screening-profiles/:id", deps.requiresAdministrator, symbolScreeningController.UpdateProfile)
	engine.DELETE("/symbol-screening-profiles/:id", deps.requiresAdministrator, symbolScreeningController.DeleteProfile)
	engine.POST("/symbol-screening-runs", deps.requiresAdministrator, symbolScreeningController.SubmitRun)
	engine.GET("/symbol-screening-runs", deps.requiresAdministrator, symbolScreeningController.ListRuns)
	engine.GET("/symbol-screening-runs/:id", deps.requiresAdministrator, symbolScreeningController.GetRun)
	engine.POST("/symbol-screening-runs/:id/cancel", deps.requiresAdministrator, symbolScreeningController.CancelRun)

	return symbolScreeningFeature{
		application: symbolScreeningApplication,
		runService:  symbolScreeningRunService,
	}
}
