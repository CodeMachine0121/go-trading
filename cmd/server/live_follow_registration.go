package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
)

// liveFollowDeps is what the live follow feature needs of the rest of the program.
type liveFollowDeps struct {
	foundation
	signInGuards
	liveStream gin.HandlerFunc
}

func (deps liveFollowDeps) register(engine gin.IRouter) liveFollowApplications {
	// Live follow only shortens the wait for viewers; the scheduled round still stores every closed candle.
	kCandleFollowService := service.NewKCandleFollowService(
		deps.outside.liveMarketData,
		deps.stored.kCandle,
		deps.stored.tradingSymbol,
		deps.clock,
		deps.markets,
		deps.settings.LiveFollow.UpdateIntervalCeiling,
		deps.settings.LiveFollow.QuietTimeout,
		deps.settings.LiveFollow.MaximumRetryDelay,
		// Off duty, a roster is followed from what the replica on duty saw.
		deps.stored.liveKCandleSnapshot,
		deps.settings.LiveFollow.RelayInterval,
	)

	kCandleFollowApplication := application.NewKCandleFollowApplication(kCandleFollowService)

	// Reuses the spot stream proxy at the contract address; nothing is stored because a contract candle
	// needs four readings that only the ingestion round collects.
	kCandleContractFollowApplication := application.NewKCandleContractFollowApplication(
		service.NewKCandleContractFollowService(
			deps.outside.contractLiveMarketData,
			deps.stored.contractTradingSymbol,
			deps.clock,
			deps.settings.LiveFollow.UpdateIntervalCeiling,
			deps.settings.LiveFollow.QuietTimeout,
			deps.settings.LiveFollow.MaximumRetryDelay,
		))

	kCandleFollowController := controller.NewKCandleFollowController(
		kCandleFollowApplication, kCandleContractFollowApplication)
	engine.GET("/k-candles/live", deps.requiresSignIn, deps.liveStream, kCandleFollowController.WatchKCandles)
	engine.GET("/contract-k-candles/live", deps.requiresSignIn, deps.liveStream,
		kCandleFollowController.WatchKCandleContracts)

	return liveFollowApplications{spot: kCandleFollowApplication, contract: kCandleContractFollowApplication}
}

// liveFollowApplications are the live follows the routes watch, a job keeps going and the shutdown stops.
type liveFollowApplications struct {
	spot     *application.KCandleFollowApplication
	contract *application.KCandleContractFollowApplication
}

func (liveFollowApplications liveFollowApplications) Stop() {
	liveFollowApplications.spot.Stop()
	liveFollowApplications.contract.Stop()
}
