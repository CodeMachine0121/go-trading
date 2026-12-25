package main

import "github.com/CodeMachine0121/go-trading/internal/domain/service"

// tradingSymbolDeps is what the trading symbol feature needs of the rest of the program.
type tradingSymbolDeps struct {
	foundation
}

// tradingSymbolFeature is what the trading symbol feature offers to the others.
type tradingSymbolFeature struct {
	service         *service.TradingSymbolService
	contractService *service.ContractTradingSymbolService
}

// register adds no route: the lists of trading symbols are answered by the controllers of the watchlists.
func (deps tradingSymbolDeps) register() tradingSymbolFeature {
	return tradingSymbolFeature{
		service: service.NewTradingSymbolService(
			deps.stored.tradingSymbol,
			deps.stored.kCandle,
			deps.outside.symbolLookup,
			deps.clock,
			deps.markets,
		),
		contractService: service.NewContractTradingSymbolService(
			deps.stored.contractTradingSymbol,
			deps.stored.kCandleContract,
			deps.outside.contractSymbolLookup,
			deps.clock,
		),
	}
}
