package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// tradingSymbolDeps is what the trading symbol feature needs of the rest of the program.
type tradingSymbolDeps struct {
	foundation
	signInGuards
}

// tradingSymbolFeature is what the trading symbol feature offers to the others.
type tradingSymbolFeature struct {
	application         *tradingsymbol.TradingSymbolApplication
	service             *tradingsymbol.TradingSymbolService
	contractApplication *tradingsymbol.ContractTradingSymbolApplication
	contractService     *tradingsymbol.ContractTradingSymbolService
}

func (deps tradingSymbolDeps) register(engine gin.IRouter) tradingSymbolFeature {
	tradingSymbolService := tradingsymbol.NewTradingSymbolService(
		deps.stored.tradingSymbol,
		deps.stored.kCandle,
		deps.outside.symbolLookup,
		deps.clock.Now,
		deps.markets,
	)
	tradingSymbolApplication := tradingsymbol.NewTradingSymbolApplication(tradingSymbolService)

	engine.GET("/trading-symbols", deps.requiresSignIn,
		tradingsymbol.NewTradingSymbolController(tradingSymbolApplication).ListTradingSymbols)

	contractTradingSymbolService := tradingsymbol.NewContractTradingSymbolService(
		deps.stored.contractTradingSymbol,
		deps.stored.kCandleContract,
		deps.outside.contractSymbolLookup,
		deps.clock.Now,
	)
	contractTradingSymbolApplication := tradingsymbol.NewContractTradingSymbolApplication(contractTradingSymbolService)

	engine.GET("/contract-trading-symbols", deps.requiresSignIn,
		tradingsymbol.NewContractTradingSymbolController(contractTradingSymbolApplication).ListContractTradingSymbols)

	return tradingSymbolFeature{
		application:         tradingSymbolApplication,
		service:             tradingSymbolService,
		contractApplication: contractTradingSymbolApplication,
		contractService:     contractTradingSymbolService,
	}
}
