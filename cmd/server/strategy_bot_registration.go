package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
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

func (deps strategyBotDeps) register(engine gin.IRouter) strategybot.Feature {
	return strategybot.Register(engine, strategybot.Deps{
		Service:                        deps.above.strategyBot,
		Scripts:                        deps.scripts.Service,
		Strategies:                     deps.strategies.Service,
		JournalLinks:                   deps.above.tradeJournalLink,
		TelegramDelivery:               deps.telegram.service,
		TradingKeys:                    deps.tradingKeys.service,
		PendingMessages:                deps.pendingMessages.service,
		TradingSymbols:                 deps.stored.tradingSymbol,
		KCandleService:                 deps.candles.Service,
		KCandles:                       deps.stored.kCandle,
		KCandleSummaryDays:             deps.stored.kCandleSummaryDay,
		KCandleSummaryFlight:           deps.candles.SummaryFlight,
		ContractKCandleService:         deps.contractCandles.Service,
		ContractKCandles:               deps.stored.kCandleContract,
		ContractKCandleSummaryDays:     deps.stored.kCandleContractSummaryDay,
		ContractKCandleSummaryFlight:   deps.contractCandles.SummaryFlight,
		ContractFundingRateSettlements: deps.stored.contractFundingRateSettlement,
		ContractPositionStatistics:     deps.stored.contractPositionStatistic,
		ContractOrderFlow:              deps.orderFlow.service,
		SpotScripts:                    deps.outside.strategyBotScripts.spot,
		ContractScripts:                deps.outside.strategyBotScripts.contract,
		Now:                            deps.clock.Now,
		Markets:                        deps.markets,
		MaxCandleCount:                 deps.settings.KCandleQueryMaxResults,
		ReplicaName:                    deps.settings.Replica.Name,
		MaxConcurrentRounds:            deps.settings.StrategyBot.MaxConcurrentRounds,
		RoundTimeout:                   deps.settings.StrategyBot.RoundTimeout,
		OrderFlowPreparationAllowance:  deps.settings.ContractOrderFlow.BotPreparationAllowance,
		RequiresSignIn:                 deps.requiresSignIn,
		RequiresWebSignIn:              deps.requiresWebSignIn,
	})
}
