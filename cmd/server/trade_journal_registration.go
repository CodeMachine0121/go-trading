package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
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
	contractTradeJournalService := service.NewContractTradeJournalService(
		deps.stored.contractTradeRecord,
		deps.stored.tradeTag,
		deps.stored.tradeJournalSetting,
		deps.stored.tradingStrategy,
		deps.stored.contractTradingSymbol,
		deps.stored.contractMaintenanceMarginTier,
		deps.stored.contractFundingRateSettlement,
		deps.stored.kCandleContract,
		deps.clock.Now,
	)
	contractTradeRecordController := controller.NewContractTradeRecordController(
		application.NewContractTradeJournalApplication(contractTradeJournalService, deps.above.tradeJournalLink),
		application.NewContractTradeLiveComparisonApplication(
			contractTradeJournalService, deps.strategies.Service, deps.backtests.SignalSourceService, deps.backtests.ContractService,
			deps.settings.BacktestTimeAllowance),
	)
	engine.POST("/contract-trade-records", deps.requiresSignIn, contractTradeRecordController.RecordTrade)
	engine.GET("/contract-trade-records", deps.requiresSignIn, contractTradeRecordController.ListTrades)
	engine.GET("/contract-trade-records/statistics", deps.requiresSignIn, contractTradeRecordController.GetStatistics)
	engine.GET("/contract-trade-records/journal-links/:identifier", deps.requiresSignIn,
		contractTradeRecordController.PrepareJournalLink)
	engine.GET("/contract-trade-records/:id", deps.requiresSignIn, contractTradeRecordController.GetTrade)
	engine.DELETE("/contract-trade-records/:id", deps.requiresSignIn, contractTradeRecordController.DeleteTrade)
	engine.POST("/contract-trade-records/:id/fills", deps.requiresSignIn, contractTradeRecordController.AddFill)
	engine.POST("/contract-trade-records/:id/fills/batch", deps.requiresSignIn, contractTradeRecordController.AddFills)
	engine.PUT("/contract-trade-records/:id/fills/:fillId", deps.requiresSignIn, contractTradeRecordController.AmendFill)
	engine.DELETE("/contract-trade-records/:id/fills/:fillId", deps.requiresSignIn, contractTradeRecordController.RemoveFill)
	engine.PUT("/contract-trade-records/:id/plan", deps.requiresSignIn, contractTradeRecordController.AmendPlan)
	engine.POST("/contract-trade-records/:id/notes", deps.requiresSignIn, contractTradeRecordController.AddNote)
	engine.PUT("/contract-trade-records/:id/review", deps.requiresSignIn, contractTradeRecordController.WriteReview)
	engine.PUT("/contract-trade-records/:id/setup-tags", deps.requiresSignIn, contractTradeRecordController.AssignSetupTags)
	engine.GET("/trading-strategies/:id/contract-trade-comparison", deps.requiresSignIn,
		contractTradeRecordController.CompareWithBacktest)

	spotTradeJournalService := service.NewSpotTradeJournalService(
		deps.stored.spotTradeRecord,
		deps.stored.tradeTag,
		deps.stored.tradingStrategy,
		deps.stored.tradingSymbol,
		deps.stored.kCandle,
		deps.clock.Now,
	)
	spotTradeRecordController := controller.NewSpotTradeRecordController(
		application.NewSpotTradeJournalApplication(spotTradeJournalService, deps.above.tradeJournalLink),
		application.NewSpotTradeLiveComparisonApplication(
			spotTradeJournalService, deps.strategies.Service, deps.backtests.SignalSourceService, deps.backtests.Service,
			deps.settings.BacktestTimeAllowance),
	)
	engine.POST("/spot-trade-records", deps.requiresSignIn, spotTradeRecordController.RecordTrade)
	engine.GET("/spot-trade-records", deps.requiresSignIn, spotTradeRecordController.ListTrades)
	engine.GET("/spot-trade-records/statistics", deps.requiresSignIn, spotTradeRecordController.GetStatistics)
	engine.GET("/spot-trade-records/journal-links/:identifier", deps.requiresSignIn,
		spotTradeRecordController.PrepareJournalLink)
	engine.GET("/spot-trade-records/:id", deps.requiresSignIn, spotTradeRecordController.GetTrade)
	engine.DELETE("/spot-trade-records/:id", deps.requiresSignIn, spotTradeRecordController.DeleteTrade)
	engine.POST("/spot-trade-records/:id/fills", deps.requiresSignIn, spotTradeRecordController.AddFill)
	engine.POST("/spot-trade-records/:id/fills/batch", deps.requiresSignIn, spotTradeRecordController.AddFills)
	engine.PUT("/spot-trade-records/:id/fills/:fillId", deps.requiresSignIn, spotTradeRecordController.AmendFill)
	engine.DELETE("/spot-trade-records/:id/fills/:fillId", deps.requiresSignIn, spotTradeRecordController.RemoveFill)
	engine.PUT("/spot-trade-records/:id/plan", deps.requiresSignIn, spotTradeRecordController.AmendPlan)
	engine.POST("/spot-trade-records/:id/notes", deps.requiresSignIn, spotTradeRecordController.AddNote)
	engine.PUT("/spot-trade-records/:id/review", deps.requiresSignIn, spotTradeRecordController.WriteReview)
	engine.PUT("/spot-trade-records/:id/setup-tags", deps.requiresSignIn, spotTradeRecordController.AssignSetupTags)
	engine.GET("/trading-strategies/:id/spot-trade-comparison", deps.requiresSignIn,
		spotTradeRecordController.CompareWithBacktest)

	tradeJournalSettingController := controller.NewTradeJournalSettingController(
		application.NewTradeJournalSettingApplication(service.NewTradeJournalSettingService(
			deps.stored.tradeJournalSetting, deps.stored.tradeTag, deps.stored.contractTradeRecord, deps.stored.spotTradeRecord,
			deps.clock.Now)))
	engine.GET("/users/me/trade-journal-settings", deps.requiresSignIn, tradeJournalSettingController.GetSetting)
	engine.PUT("/users/me/trade-journal-settings", deps.requiresSignIn, tradeJournalSettingController.SaveFeeRates)
	engine.GET("/users/me/trade-tags", deps.requiresSignIn, tradeJournalSettingController.ListTags)
	engine.POST("/users/me/trade-tags", deps.requiresSignIn, tradeJournalSettingController.CreateTag)
	engine.PUT("/users/me/trade-tags/:id", deps.requiresSignIn, tradeJournalSettingController.RenameTag)
	engine.DELETE("/users/me/trade-tags/:id", deps.requiresSignIn, tradeJournalSettingController.DeleteTag)
}
