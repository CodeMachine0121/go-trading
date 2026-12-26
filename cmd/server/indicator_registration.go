package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// indicatorDeps is what the indicator feature needs of the rest of the program.
type indicatorDeps struct {
	foundation
	signInGuards
	candles         kcandle.Feature
	contractCandles contractkcandle.Feature
	orderFlow       contractOrderFlowFeature
	scripts         strategyscript.Feature
}

// indicatorFeature is what the indicator feature offers to the others.
type indicatorFeature struct {
	application *application.IndicatorCalculationApplication
}

func (deps indicatorDeps) register(engine gin.IRouter) indicatorFeature {
	indicatorCalculationService := service.NewIndicatorCalculationService(
		deps.stored.kCandle,
		deps.stored.kCandleSummaryDay,
		deps.stored.tradingSymbol,
		deps.outside.interactiveScripts.spot,
		deps.clock.Now,
		deps.markets,
		deps.settings.KCandleQueryMaxResults,
		deps.candles.SummaryFlight,
	)

	contractIndicatorCalculationService := service.NewContractIndicatorCalculationService(
		deps.stored.kCandleContract,
		deps.stored.kCandleContractSummaryDay,
		deps.stored.contractFundingRateSettlement,
		deps.stored.contractPositionStatistic,
		deps.outside.interactiveScripts.contract,
		deps.orderFlow.service,
		deps.clock.Now,
		deps.markets,
		deps.settings.KCandleQueryMaxResults,
		deps.contractCandles.SummaryFlight,
	)

	indicatorCalculationApplication := application.NewIndicatorCalculationApplication(
		deps.scripts.Service,
		indicatorCalculationService,
		contractIndicatorCalculationService,
	)

	indicatorCalculationController := controller.NewIndicatorCalculationController(indicatorCalculationApplication)
	engine.POST("/indicator-calculations", deps.requiresSignIn, indicatorCalculationController.CalculateIndicator)
	engine.POST("/contract-indicator-calculations", deps.requiresSignIn,
		indicatorCalculationController.CalculateContractIndicator)

	return indicatorFeature{
		application: indicatorCalculationApplication,
	}
}
