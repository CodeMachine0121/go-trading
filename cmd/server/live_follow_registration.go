package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/livefollow"
)

// liveFollowDeps is what the live follow feature needs of the rest of the program.
type liveFollowDeps struct {
	foundation
	signInGuards
	liveStream gin.HandlerFunc
}

func (deps liveFollowDeps) register(engine gin.IRouter) livefollow.Feature {
	return livefollow.Register(engine, livefollow.Deps{
		LiveMarketData: deps.outside.liveMarketData,
		KCandles:       deps.stored.kCandle,
		TradingSymbols: deps.stored.tradingSymbol,
		Snapshots:      deps.stored.liveKCandleSnapshot,
		// The spot stream proxy at the contract address.
		ContractLiveMarketData: deps.outside.contractLiveMarketData,
		ContractTradingSymbols: deps.stored.contractTradingSymbol,
		Now:                    deps.clock.Now,
		Markets:                deps.markets,
		UpdateIntervalCeiling:  deps.settings.LiveFollow.UpdateIntervalCeiling,
		QuietTimeout:           deps.settings.LiveFollow.QuietTimeout,
		MaximumRetryDelay:      deps.settings.LiveFollow.MaximumRetryDelay,
		RelayInterval:          deps.settings.LiveFollow.RelayInterval,
		RequiresSignIn:         deps.requiresSignIn,
		LiveStream:             deps.liveStream,
	})
}
