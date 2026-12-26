package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
)

// strategyScriptDeps is what the strategy script feature needs of the rest of the program.
type strategyScriptDeps struct {
	foundation
	signInGuards
	above upwardServices
}

// strategyScriptFeature is what the strategy script feature offers to the others.
type strategyScriptFeature struct {
	application *application.StrategyScriptApplication
	service     *service.StrategyScriptService
}

func (deps strategyScriptDeps) register(engine gin.IRouter) strategyScriptFeature {
	strategyScriptApplication := application.NewStrategyScriptApplication(
		deps.above.strategyScript, deps.above.strategyBot, deps.above.tradingStrategy, deps.above.symbolScreeningProfile)

	strategyScriptController := controller.NewStrategyScriptController(strategyScriptApplication)

	engine.POST("/strategy-scripts", deps.requiresSignIn, strategyScriptController.CreateStrategyScript)
	engine.GET("/strategy-scripts", deps.requiresSignIn, strategyScriptController.ListAvailableStrategyScripts)
	engine.GET("/strategy-scripts/:id", deps.requiresSignIn, strategyScriptController.GetStrategyScript)
	engine.PUT("/strategy-scripts/:id", deps.requiresSignIn, strategyScriptController.UpdateStrategyScript)
	engine.PUT("/strategy-scripts/:id/usage", deps.requiresSignIn, strategyScriptController.SwitchStrategyScriptUsage)
	engine.DELETE("/strategy-scripts/:id", deps.requiresSignIn, strategyScriptController.DeleteStrategyScript)

	strategyScriptMarketplaceController := controller.NewStrategyScriptMarketplaceController(
		application.NewStrategyScriptMarketplaceApplication(
			service.NewStrategyScriptMarketplaceService(
				deps.stored.strategyScript,
				deps.stored.publishedStrategyScript,
				deps.clock.Now,
			),
		),
	)

	engine.POST("/strategy-scripts/:id/publication", deps.requiresSignIn, strategyScriptMarketplaceController.PublishStrategyScript)
	engine.DELETE("/strategy-scripts/:id/publication", deps.requiresSignIn, strategyScriptMarketplaceController.WithdrawStrategyScript)
	engine.GET("/marketplace/strategy-scripts", deps.requiresSignIn, strategyScriptMarketplaceController.BrowseMarketplace)
	engine.POST("/marketplace/strategy-scripts/:id/adoption", deps.requiresSignIn, strategyScriptMarketplaceController.AdoptStrategyScript)

	return strategyScriptFeature{
		application: strategyScriptApplication,
		service:     deps.above.strategyScript,
	}
}
