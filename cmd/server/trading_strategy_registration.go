package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// tradingStrategyDeps is what the trading strategy feature needs of the rest of the program.
type tradingStrategyDeps struct {
	foundation
	signInGuards
	above   upwardServices
	scripts strategyscript.Feature
}

// tradingStrategyFeature is what the trading strategy feature offers to the others.
type tradingStrategyFeature struct {
	application *tradingstrategy.TradingStrategyApplication
	service     *tradingstrategy.TradingStrategyService
}

func (deps tradingStrategyDeps) register(engine gin.IRouter) tradingStrategyFeature {
	tradingStrategyApplication := tradingstrategy.NewTradingStrategyApplication(
		deps.above.tradingStrategy,
		deps.scripts.Service,
		deps.above.strategyBot,
	)

	tradingStrategyController := tradingstrategy.NewTradingStrategyController(tradingStrategyApplication)

	engine.POST("/trading-strategies", deps.requiresSignIn, tradingStrategyController.CreateTradingStrategy)
	engine.GET("/trading-strategies", deps.requiresSignIn, tradingStrategyController.ListTradingStrategies)
	engine.GET("/trading-strategies/:id", deps.requiresSignIn, tradingStrategyController.GetTradingStrategy)
	engine.PUT("/trading-strategies/:id", deps.requiresSignIn, tradingStrategyController.UpdateTradingStrategy)
	engine.DELETE("/trading-strategies/:id", deps.requiresSignIn, tradingStrategyController.DeleteTradingStrategy)

	return tradingStrategyFeature{
		application: tradingStrategyApplication,
		service:     deps.above.tradingStrategy,
	}
}
