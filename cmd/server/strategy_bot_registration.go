package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// strategyBotDeps is what the strategy bot feature needs of the rest of the program.
type strategyBotDeps struct {
	foundation
	signInGuards
	above           upwardServices
	telegram        telegramDeliveryFeature
	tradingKeys     binanceTradingKeyFeature
	candles         kcandle.Feature
	contractCandles contractkcandle.Feature
	orderFlow       contractOrderFlowFeature
	pendingMessages pendingMessageFeature
	scripts         strategyscript.Feature
	strategies      tradingstrategy.Feature
}

// strategyBotFeature is what the strategy bot feature offers to the others.
type strategyBotFeature struct {
	run *strategybot.StrategyBotRunApplication
}

func (deps strategyBotDeps) register(engine gin.IRouter) strategyBotFeature {
	strategyBotRunApplication := strategybot.NewStrategyBotRunApplication(
		deps.above.strategyBot,
		deps.strategies.Service,
		deps.scripts.Service,
		indicator.NewIndicatorCalculationService(
			deps.stored.kCandle,
			deps.stored.kCandleSummaryDay,
			deps.stored.tradingSymbol,
			deps.outside.strategyBotScripts.spot,
			deps.clock.Now,
			deps.markets,
			deps.settings.KCandleQueryMaxResults,
			deps.candles.SummaryFlight,
		),
		indicator.NewContractIndicatorCalculationService(
			deps.stored.kCandleContract,
			deps.stored.kCandleContractSummaryDay,
			deps.stored.contractFundingRateSettlement,
			deps.stored.contractPositionStatistic,
			deps.outside.strategyBotScripts.contract,
			deps.orderFlow.service,
			deps.clock.Now,
			deps.markets,
			deps.settings.KCandleQueryMaxResults,
			deps.contractCandles.SummaryFlight,
		),
		deps.candles.Service,
		deps.contractCandles.Service,
		deps.above.tradeJournalLink,
		deps.clock.Now,
		deps.settings.Replica.Name,
		deps.settings.StrategyBot.MaxConcurrentRounds,
		deps.settings.StrategyBot.RoundTimeout,
		deps.settings.ContractOrderFlow.BotPreparationAllowance,
	)

	strategyBotController := controller.NewStrategyBotController(
		strategybot.NewStrategyBotApplication(
			deps.above.strategyBot,
			deps.strategies.Service,
			deps.telegram.service,
			deps.tradingKeys.service,
			deps.pendingMessages.service,
		),
		strategyBotRunApplication,
	)

	engine.POST("/strategy-bots", deps.requiresSignIn, strategyBotController.CreateStrategyBot)
	engine.GET("/strategy-bots", deps.requiresSignIn, strategyBotController.ListStrategyBots)
	engine.GET("/strategy-bots/:id", deps.requiresSignIn, strategyBotController.GetStrategyBot)
	engine.PUT("/strategy-bots/:id", deps.requiresSignIn, strategyBotController.UpdateStrategyBot)
	engine.DELETE("/strategy-bots/:id", deps.requiresSignIn, strategyBotController.DeleteStrategyBot)
	// Power is an idempotent subresource; named /power rather than /run to avoid confusion with /runs.
	engine.POST("/strategy-bots/:id/power", deps.requiresSignIn, strategyBotController.StartStrategyBot)
	engine.DELETE("/strategy-bots/:id/power", deps.requiresSignIn, strategyBotController.StopStrategyBot)
	engine.GET("/strategy-bots/:id/runs", deps.requiresSignIn, strategyBotController.ListRunRecords)
	// 立刻跑一輪，與排程那一輪走完全同一條路。
	engine.POST("/strategy-bots/:id/runs", deps.requiresSignIn, strategyBotController.RunRoundNow)
	// Letting a bot use real money must be pressed by the person, never by a connector.
	engine.POST("/strategy-bots/:id/auto-order", deps.requiresWebSignIn, strategyBotController.EnableAutoOrder)
	engine.DELETE("/strategy-bots/:id/auto-order", deps.requiresWebSignIn, strategyBotController.DisableAutoOrder)

	return strategyBotFeature{
		run: strategyBotRunApplication,
	}
}
