package main

import (
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// upwardServices are the services a lower feature asks something of a higher one through, such as whether a strategy bot
// still uses a strategy script. They are built before any of the features they belong to.
type upwardServices struct {
	// strategyScript resolves the identifier of every script run, which lets a person run a published
	// algorithm without ever being handed its source.
	strategyScript *strategyscript.StrategyScriptService
	// strategyBot serves two applications: managing bots is permission-checked per person, while runs are
	// driven by the scheduler with no person to ask.
	strategyBot            *strategybot.StrategyBotService
	tradingStrategy        *tradingstrategy.TradingStrategyService
	symbolScreeningProfile *symbolscreening.SymbolScreeningProfileService
	tradeJournalLink       *tradejournal.TradeJournalLinkService
}

func newUpwardServices(base foundation) upwardServices {
	strategyScriptService := strategyscript.NewStrategyScriptService(base.stored.strategyScript, base.stored.publishedStrategyScript)

	strategyBotService := strategybot.NewStrategyBotService(
		base.stored.strategyBot,
		base.stored.strategyBotRunRecord,
		base.stored.contractTradingSymbol,
		base.stored.contractMaintenanceMarginTier,
		base.stored.contractFundingRateSettlement,
		base.stored.pendingMessage,
		base.stored.contractAutoOrder,
		base.stored.transaction,
		base.clock.Now,
	)

	tradingStrategyService := tradingstrategy.NewTradingStrategyService(
		base.stored.tradingStrategy,
	)
	symbolScreeningProfileService := symbolscreening.NewSymbolScreeningProfileService(
		base.stored.symbolScreeningProfile, base.stored.symbolScreeningRun, strategyScriptService)

	tradeJournalLinkService := tradejournal.NewTradeJournalLinkService(
		base.outside.opaqueIdentifier,
		base.stored.strategyBotRunRecord,
		base.stored.strategyBot,
		base.settings.FrontendBaseUrl,
	)

	return upwardServices{
		strategyScript:         strategyScriptService,
		strategyBot:            strategyBotService,
		tradingStrategy:        tradingStrategyService,
		symbolScreeningProfile: symbolScreeningProfileService,
		tradeJournalLink:       tradeJournalLinkService,
	}
}
