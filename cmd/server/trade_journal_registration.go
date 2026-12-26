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
	contractTradeJournalService := tradejournal.NewContractTradeJournalService(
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
	contractTradeRecordHandler := tradejournal.NewContractTradeRecordHandler(
		tradejournal.NewContractTradeJournalApplication(contractTradeJournalService, deps.above.tradeJournalLink),
		tradejournal.NewContractTradeLiveComparisonApplication(
			contractTradeJournalService, deps.strategies.Service, deps.backtests.SignalSourceService, deps.backtests.ContractService,
			deps.settings.BacktestTimeAllowance),
	)
	engine.POST("/contract-trade-records", deps.requiresSignIn, contractTradeRecordHandler.RecordTrade)
	engine.GET("/contract-trade-records", deps.requiresSignIn, contractTradeRecordHandler.ListTrades)
	engine.GET("/contract-trade-records/statistics", deps.requiresSignIn, contractTradeRecordHandler.GetStatistics)
	engine.GET("/contract-trade-records/journal-links/:identifier", deps.requiresSignIn,
		contractTradeRecordHandler.PrepareJournalLink)
	engine.GET("/contract-trade-records/:id", deps.requiresSignIn, contractTradeRecordHandler.GetTrade)
	engine.DELETE("/contract-trade-records/:id", deps.requiresSignIn, contractTradeRecordHandler.DeleteTrade)
	engine.POST("/contract-trade-records/:id/fills", deps.requiresSignIn, contractTradeRecordHandler.AddFill)
	engine.POST("/contract-trade-records/:id/fills/batch", deps.requiresSignIn, contractTradeRecordHandler.AddFills)
	engine.PUT("/contract-trade-records/:id/fills/:fillId", deps.requiresSignIn, contractTradeRecordHandler.AmendFill)
	engine.DELETE("/contract-trade-records/:id/fills/:fillId", deps.requiresSignIn, contractTradeRecordHandler.RemoveFill)
	engine.PUT("/contract-trade-records/:id/plan", deps.requiresSignIn, contractTradeRecordHandler.AmendPlan)
	engine.POST("/contract-trade-records/:id/notes", deps.requiresSignIn, contractTradeRecordHandler.AddNote)
	engine.PUT("/contract-trade-records/:id/review", deps.requiresSignIn, contractTradeRecordHandler.WriteReview)
	engine.PUT("/contract-trade-records/:id/setup-tags", deps.requiresSignIn, contractTradeRecordHandler.AssignSetupTags)
	engine.GET("/trading-strategies/:id/contract-trade-comparison", deps.requiresSignIn,
		contractTradeRecordHandler.CompareWithBacktest)

	spotTradeJournalService := tradejournal.NewSpotTradeJournalService(
		deps.stored.spotTradeRecord,
		deps.stored.tradeTag,
		deps.stored.tradingStrategy,
		deps.stored.tradingSymbol,
		deps.stored.kCandle,
		deps.clock.Now,
	)
	spotTradeRecordHandler := tradejournal.NewSpotTradeRecordHandler(
		tradejournal.NewSpotTradeJournalApplication(spotTradeJournalService, deps.above.tradeJournalLink),
		tradejournal.NewSpotTradeLiveComparisonApplication(
			spotTradeJournalService, deps.strategies.Service, deps.backtests.SignalSourceService, deps.backtests.Service,
			deps.settings.BacktestTimeAllowance),
	)
	engine.POST("/spot-trade-records", deps.requiresSignIn, spotTradeRecordHandler.RecordTrade)
	engine.GET("/spot-trade-records", deps.requiresSignIn, spotTradeRecordHandler.ListTrades)
	engine.GET("/spot-trade-records/statistics", deps.requiresSignIn, spotTradeRecordHandler.GetStatistics)
	engine.GET("/spot-trade-records/journal-links/:identifier", deps.requiresSignIn,
		spotTradeRecordHandler.PrepareJournalLink)
	engine.GET("/spot-trade-records/:id", deps.requiresSignIn, spotTradeRecordHandler.GetTrade)
	engine.DELETE("/spot-trade-records/:id", deps.requiresSignIn, spotTradeRecordHandler.DeleteTrade)
	engine.POST("/spot-trade-records/:id/fills", deps.requiresSignIn, spotTradeRecordHandler.AddFill)
	engine.POST("/spot-trade-records/:id/fills/batch", deps.requiresSignIn, spotTradeRecordHandler.AddFills)
	engine.PUT("/spot-trade-records/:id/fills/:fillId", deps.requiresSignIn, spotTradeRecordHandler.AmendFill)
	engine.DELETE("/spot-trade-records/:id/fills/:fillId", deps.requiresSignIn, spotTradeRecordHandler.RemoveFill)
	engine.PUT("/spot-trade-records/:id/plan", deps.requiresSignIn, spotTradeRecordHandler.AmendPlan)
	engine.POST("/spot-trade-records/:id/notes", deps.requiresSignIn, spotTradeRecordHandler.AddNote)
	engine.PUT("/spot-trade-records/:id/review", deps.requiresSignIn, spotTradeRecordHandler.WriteReview)
	engine.PUT("/spot-trade-records/:id/setup-tags", deps.requiresSignIn, spotTradeRecordHandler.AssignSetupTags)
	engine.GET("/trading-strategies/:id/spot-trade-comparison", deps.requiresSignIn,
		spotTradeRecordHandler.CompareWithBacktest)

	tradeJournalSettingHandler := tradejournal.NewTradeJournalSettingHandler(
		tradejournal.NewTradeJournalSettingApplication(tradejournal.NewTradeJournalSettingService(
			deps.stored.tradeJournalSetting, deps.stored.tradeTag, deps.stored.contractTradeRecord, deps.stored.spotTradeRecord,
			deps.clock.Now)))
	engine.GET("/users/me/trade-journal-settings", deps.requiresSignIn, tradeJournalSettingHandler.GetSetting)
	engine.PUT("/users/me/trade-journal-settings", deps.requiresSignIn, tradeJournalSettingHandler.SaveFeeRates)
	engine.GET("/users/me/trade-tags", deps.requiresSignIn, tradeJournalSettingHandler.ListTags)
	engine.POST("/users/me/trade-tags", deps.requiresSignIn, tradeJournalSettingHandler.CreateTag)
	engine.PUT("/users/me/trade-tags/:id", deps.requiresSignIn, tradeJournalSettingHandler.RenameTag)
	engine.DELETE("/users/me/trade-tags/:id", deps.requiresSignIn, tradeJournalSettingHandler.DeleteTag)
}
