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

func (deps tradingSymbolDeps) register(engine gin.IRouter) tradingsymbol.Feature {
	return tradingsymbol.Register(engine, tradingsymbol.Deps{
		TradingSymbols:         deps.stored.tradingSymbol,
		ContractTradingSymbols: deps.stored.contractTradingSymbol,
		HeldSymbols:            deps.stored.kCandle,
		HeldContractSymbols:    deps.stored.kCandleContract,
		SymbolLookup:           deps.outside.symbolLookup,
		ContractSymbolLookup:   deps.outside.contractSymbolLookup,
		Now:                    deps.clock.Now,
		Markets:                deps.markets,
		RequiresSignIn:         deps.requiresSignIn,
	})
}
