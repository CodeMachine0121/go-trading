package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/chartdrawing"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// chartDrawingDeps is what the chart drawing feature needs of the rest of the program.
type chartDrawingDeps struct {
	foundation
	signInGuards
	candles         kcandle.Feature
	contractCandles contractkcandle.Feature
}

func (deps chartDrawingDeps) register(engine gin.IRouter) chartdrawing.Feature {
	return chartdrawing.Register(engine, chartdrawing.Deps{
		Boards:            deps.stored.chartDrawingBoard,
		KCandles:          deps.candles.Service,
		ContractKCandles:  deps.contractCandles.Service,
		Limits:            deps.settings.ChartDrawingLimits,
		RequiresSignIn:    deps.requiresSignIn,
		RequiresWebSignIn: deps.requiresWebSignIn,
	})
}
