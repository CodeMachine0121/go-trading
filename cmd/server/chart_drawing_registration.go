package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// chartDrawingDeps is what the chart drawing feature needs of the rest of the program.
type chartDrawingDeps struct {
	foundation
	signInGuards
	candles         kcandle.Feature
	contractCandles contractkcandle.Feature
}

// chartDrawingFeature is what the chart drawing feature offers to the others.
type chartDrawingFeature struct {
	application *application.ChartDrawingApplication
}

func (deps chartDrawingDeps) register(engine gin.IRouter) chartDrawingFeature {
	chartDrawingApplication := application.NewChartDrawingApplication(service.NewChartDrawingService(
		deps.stored.chartDrawingBoard,
		deps.candles.Service,
		deps.contractCandles.Service,
		deps.settings.ChartDrawingLimits,
	))
	chartDrawingController := controller.NewChartDrawingController(chartDrawingApplication)
	engine.GET("/users/me/chart-drawings/:market/:symbol", deps.requiresSignIn, chartDrawingController.GetBoard)
	// Saving the whole board can erase hand drawings, so only the person in the browser may; connectors reach only the assistant's own drawings.
	engine.PUT("/users/me/chart-drawings/:market/:symbol", deps.requiresWebSignIn, chartDrawingController.ReplaceBoard)
	engine.POST("/users/me/chart-drawings/:market/:symbol/assistant-drawings", deps.requiresSignIn,
		chartDrawingController.AddAssistantDrawings)
	engine.DELETE("/users/me/chart-drawings/:market/:symbol/assistant-drawings", deps.requiresSignIn,
		chartDrawingController.RemoveAssistantDrawings)

	return chartDrawingFeature{
		application: chartDrawingApplication,
	}
}
