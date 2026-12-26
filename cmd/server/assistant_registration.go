package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/assistant"
	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/chartdrawing"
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

func (deps assistantDeps) register(engine gin.IRouter) assistant.Feature {
	return assistant.Register(engine, assistant.Deps{
		Conversations:            deps.stored.conversation,
		PendingRevisions:         deps.stored.assistantPendingRevision,
		CreatedSubjects:          deps.stored.assistantCreatedSubject,
		Assistant:                deps.outside.assistant,
		TradingSymbols:           deps.symbols.Application,
		KCandles:                 deps.candles.Application,
		Indicators:               deps.indicators.Application,
		StrategyScripts:          deps.scripts.Application,
		TradingStrategies:        deps.strategies.Application,
		TradingStrategyBacktests: deps.backtests.TradingStrategyBacktest,
		ChartDrawings:            deps.drawings.Application,
		Now:                      deps.clock.Now,
		CandleLimit:              deps.settings.Assistant.CandleLimit,
		ChartDrawingLimits:       deps.settings.ChartDrawingLimits,
		RecentMessageLimit:       deps.settings.Assistant.RecentMessageLimit,
		QueryLimit:               deps.settings.Assistant.QueryLimit,
		DailyUsageAllowance:      deps.settings.Assistant.DailyUsageAllowance,
		AnswerLengthLimit:        deps.settings.Assistant.AnswerLengthLimit,
		ReplicaName:              deps.settings.Replica.Name,
		RequiresSignIn:           deps.requiresSignIn,
	})
}
