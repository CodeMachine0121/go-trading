package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// strategyScriptDeps is what the strategy script feature needs of the rest of the program.
type strategyScriptDeps struct {
	foundation
	signInGuards
	above upwardServices
}

func (deps strategyScriptDeps) register(engine gin.IRouter) strategyscript.Feature {
	return strategyscript.Register(engine, strategyscript.Deps{
		Scripts:           deps.above.strategyScript,
		StoredScripts:     deps.stored.strategyScript,
		PublishedScripts:  deps.stored.publishedStrategyScript,
		StrategyBots:      deps.above.strategyBot,
		TradingStrategies: deps.above.tradingStrategy,
		ScreeningProfiles: deps.above.symbolScreeningProfile,
		Now:               deps.clock.Now,
		RequiresSignIn:    deps.requiresSignIn,
	})
}
