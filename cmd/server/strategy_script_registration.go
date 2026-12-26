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

// strategyScriptFeature is what the strategy script feature offers to the others.
type strategyScriptFeature struct {
	application *strategyscript.StrategyScriptApplication
	service     *strategyscript.StrategyScriptService
}

func (deps strategyScriptDeps) register(engine gin.IRouter) strategyScriptFeature {
	strategyScriptApplication := strategyscript.NewStrategyScriptApplication(
		deps.above.strategyScript, deps.above.strategyBot, deps.above.tradingStrategy, deps.above.symbolScreeningProfile)

	strategyScriptHandler := strategyscript.NewStrategyScriptHandler(strategyScriptApplication)

	engine.POST("/strategy-scripts", deps.requiresSignIn, strategyScriptHandler.CreateStrategyScript)
	engine.GET("/strategy-scripts", deps.requiresSignIn, strategyScriptHandler.ListAvailableStrategyScripts)
	engine.GET("/strategy-scripts/:id", deps.requiresSignIn, strategyScriptHandler.GetStrategyScript)
	engine.PUT("/strategy-scripts/:id", deps.requiresSignIn, strategyScriptHandler.UpdateStrategyScript)
	engine.PUT("/strategy-scripts/:id/usage", deps.requiresSignIn, strategyScriptHandler.SwitchStrategyScriptUsage)
	engine.DELETE("/strategy-scripts/:id", deps.requiresSignIn, strategyScriptHandler.DeleteStrategyScript)

	strategyScriptMarketplaceHandler := strategyscript.NewStrategyScriptMarketplaceHandler(
		strategyscript.NewStrategyScriptMarketplaceApplication(
			strategyscript.NewStrategyScriptMarketplaceService(
				deps.stored.strategyScript,
				deps.stored.publishedStrategyScript,
				deps.clock.Now,
			),
		),
	)

	engine.POST("/strategy-scripts/:id/publication", deps.requiresSignIn, strategyScriptMarketplaceHandler.PublishStrategyScript)
	engine.DELETE("/strategy-scripts/:id/publication", deps.requiresSignIn, strategyScriptMarketplaceHandler.WithdrawStrategyScript)
	engine.GET("/marketplace/strategy-scripts", deps.requiresSignIn, strategyScriptMarketplaceHandler.BrowseMarketplace)
	engine.POST("/marketplace/strategy-scripts/:id/adoption", deps.requiresSignIn, strategyScriptMarketplaceHandler.AdoptStrategyScript)

	return strategyScriptFeature{
		application: strategyScriptApplication,
		service:     deps.above.strategyScript,
	}
}
