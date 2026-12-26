package main

import (
	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// kCandleSummaryDeps is what the K-candle summary feature needs of the rest of the program.
type kCandleSummaryDeps struct {
	foundation
	candles         kcandle.Feature
	contractCandles contractkcandle.Feature
}

// kCandleSummaryFeature is what the K-candle summary feature offers to the others.
type kCandleSummaryFeature struct {
	application *application.KCandleSummaryApplication
}

// register adds no route: only a background job fills the summaries in.
func (deps kCandleSummaryDeps) register() kCandleSummaryFeature {
	kCandleSummaryApplication := application.NewKCandleSummaryApplication(service.NewKCandleSummaryService(
		deps.stored.kCandle, deps.stored.kCandleSummaryDay,
		deps.stored.kCandleContract, deps.stored.kCandleContractSummaryDay,
		deps.stored.tradingSymbol, deps.stored.contractTradingSymbol,
		deps.clock.Now, deps.markets,
		deps.candles.SummaryFlight, deps.contractCandles.SummaryFlight))

	return kCandleSummaryFeature{
		application: kCandleSummaryApplication,
	}
}
