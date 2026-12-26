package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
)

// tradingSymbolDeps is what the trading symbol feature needs of the rest of the program.
type tradingSymbolDeps struct {
	foundation
	signInGuards
}

// tradingSymbolFeature is what the trading symbol feature offers to the others.
type tradingSymbolFeature struct {
	application         *application.TradingSymbolApplication
	service             *service.TradingSymbolService
	contractApplication *application.ContractTradingSymbolApplication
	contractService     *service.ContractTradingSymbolService
}

func (deps tradingSymbolDeps) register(engine gin.IRouter) tradingSymbolFeature {
	tradingSymbolService := service.NewTradingSymbolService(
		deps.stored.tradingSymbol,
		deps.stored.kCandle,
		deps.outside.symbolLookup,
		deps.clock.Now,
		deps.markets,
	)
	tradingSymbolApplication := application.NewTradingSymbolApplication(tradingSymbolService)

	engine.GET("/trading-symbols", deps.requiresSignIn,
		controller.NewTradingSymbolController(tradingSymbolApplication).ListTradingSymbols)

	contractTradingSymbolService := service.NewContractTradingSymbolService(
		deps.stored.contractTradingSymbol,
		deps.stored.kCandleContract,
		deps.outside.contractSymbolLookup,
		deps.clock.Now,
	)
	contractTradingSymbolApplication := application.NewContractTradingSymbolApplication(contractTradingSymbolService)

	engine.GET("/contract-trading-symbols", deps.requiresSignIn,
		controller.NewContractTradingSymbolController(contractTradingSymbolApplication).ListContractTradingSymbols)

	return tradingSymbolFeature{
		application:         tradingSymbolApplication,
		service:             tradingSymbolService,
		contractApplication: contractTradingSymbolApplication,
		contractService:     contractTradingSymbolService,
	}
}
