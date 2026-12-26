package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/assistant"
	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/chartdrawing"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// assistantDeps is what the assistant feature needs of the rest of the program.
type assistantDeps struct {
	foundation
	signInGuards
	symbols    tradingsymbol.Feature
	candles    kcandle.Feature
	drawings   chartdrawing.Feature
	scripts    strategyscript.Feature
	indicators indicator.Feature
	strategies tradingstrategy.Feature
	backtests  backtest.Feature
}

// assistantFeature is what the assistant feature offers to the others.
type assistantFeature struct {
	conversationService *assistant.AssistantConversationService
}

func (deps assistantDeps) register(engine gin.IRouter) assistantFeature {
	// Rewrites of what a person already has wait for their confirmation; each applier carries out one kind.
	assistantRevisionApplication := assistant.NewAssistantRevisionApplication(
		assistant.NewAssistantRevisionService(
			deps.stored.assistantPendingRevision,
			deps.stored.assistantCreatedSubject,
			[]assistant.IAssistantRevisionApplier{
				assistant.NewStrategyScriptRevisionApplier(deps.scripts.Application),
				assistant.NewTradingStrategyRevisionApplier(deps.strategies.Application),
			},
			deps.clock.Now,
		),
	)

	assistantConversationService := assistant.NewAssistantConversationService(
		deps.stored.conversation,
		deps.outside.assistant,
		assistantQueriesFor(
			deps.symbols.Application,
			deps.candles.Application,
			deps.indicators.Application,
			deps.scripts.Application,
			deps.strategies.Application,
			deps.backtests.TradingStrategyBacktest,
			assistantRevisionApplication,
			deps.drawings.Application,
			deps.settings.Assistant.CandleLimit,
			deps.settings.ChartDrawingLimits,
		),
		deps.clock.Now,
		deps.settings.Assistant.RecentMessageLimit,
		deps.settings.Assistant.QueryLimit,
		deps.settings.Assistant.DailyUsageAllowance,
		deps.settings.Assistant.AnswerLengthLimit, deps.settings.Replica.Name,
	)
	assistantConversationApplication := assistant.NewAssistantConversationApplication(assistantConversationService)

	assistantConversationController := controller.NewAssistantConversationController(
		assistantConversationApplication)

	// Behind sign-in because the assistant acts as the caller, so every script it saves has an owner.
	engine.POST("/chat", deps.requiresSignIn, assistantConversationController.Ask)
	engine.GET("/chat/conversations", deps.requiresSignIn, assistantConversationController.ListConversations)
	engine.GET("/chat/conversations/:id", deps.requiresSignIn, assistantConversationController.GetConversation)

	assistantPendingRevisionController := controller.NewAssistantPendingRevisionController(
		assistantRevisionApplication)
	engine.POST("/chat/pending-revisions/:id/confirm", deps.requiresSignIn,
		assistantPendingRevisionController.ConfirmPendingRevision)
	engine.POST("/chat/pending-revisions/:id/reject", deps.requiresSignIn,
		assistantPendingRevisionController.RejectPendingRevision)

	return assistantFeature{
		conversationService: assistantConversationService,
	}
}

// assistantQueriesFor is the complete list of what the assistant may do; deleting scripts and strategies and bot
// control are absent by design (removing chart drawings reaches only the assistant's own), and each query calls the same use case a person does.
func assistantQueriesFor(
	tradingSymbolApplication *tradingsymbol.TradingSymbolApplication,
	kCandleApplication *kcandle.KCandleApplication,
	indicatorCalculationApplication *indicator.IndicatorCalculationApplication,
	strategyScriptApplication *strategyscript.StrategyScriptApplication,
	tradingStrategyApplication *tradingstrategy.TradingStrategyApplication,
	tradingStrategyBacktestApplication *backtest.TradingStrategyBacktestApplication,
	assistantRevisionApplication *assistant.AssistantRevisionApplication,
	chartDrawingApplication *chartdrawing.ChartDrawingApplication,
	candleLimit int,
	chartDrawingLimits chartdrawing.ChartDrawingLimitsVo,
) []assistant.IAssistantQuery {
	return []assistant.IAssistantQuery{
		assistant.NewTradingSymbolListAssistantQuery(tradingSymbolApplication),
		assistant.NewKCandleSeriesAssistantQuery(kCandleApplication, candleLimit),
		assistant.NewKCandleRangeAssistantQuery(kCandleApplication, candleLimit),
		assistant.NewIndicatorCalculationAssistantQuery(indicatorCalculationApplication),
		assistant.NewStrategyScriptListAssistantQuery(strategyScriptApplication),
		assistant.NewStrategyScriptGetAssistantQuery(strategyScriptApplication),
		assistant.NewStrategyScriptCreateAssistantQuery(strategyScriptApplication, assistantRevisionApplication),
		assistant.NewStrategyScriptUpdateAssistantQuery(assistantRevisionApplication),
		assistant.NewTradingStrategyListAssistantQuery(tradingStrategyApplication),
		assistant.NewTradingStrategyGetAssistantQuery(tradingStrategyApplication),
		assistant.NewTradingStrategyCreateAssistantQuery(tradingStrategyApplication, assistantRevisionApplication),
		assistant.NewTradingStrategyUpdateAssistantQuery(assistantRevisionApplication),
		assistant.NewTradingStrategyBacktestAssistantQuery(tradingStrategyBacktestApplication),
		assistant.NewChartDrawingCreateAssistantQuery(chartDrawingApplication, chartDrawingLimits),
		assistant.NewChartDrawingListAssistantQuery(chartDrawingApplication),
		assistant.NewChartDrawingRemoveAssistantQuery(chartDrawingApplication),
	}
}
