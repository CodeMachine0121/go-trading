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

func (deps tradingStrategyDeps) register(engine gin.IRouter) tradingstrategy.Feature {
	return tradingstrategy.Register(engine, tradingstrategy.Deps{
		Strategies:     deps.above.tradingStrategy,
		Scripts:        deps.scripts.Service,
		StrategyBots:   deps.above.strategyBot,
		RequiresSignIn: deps.requiresSignIn,
	})
}
