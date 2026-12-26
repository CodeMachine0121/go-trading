package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
)

// binanceTradingKeyDeps is what the Binance trading key feature needs of the rest of the program.
type binanceTradingKeyDeps struct {
	foundation
	signInGuards
}

// binanceTradingKeyFeature is what the Binance trading key feature offers to the others.
type binanceTradingKeyFeature struct {
	service *binancetradingkey.BinanceTradingKeyService
}

func (deps binanceTradingKeyDeps) register(engine gin.IRouter) binanceTradingKeyFeature {
	binanceTradingKeyService := binancetradingkey.NewBinanceTradingKeyService(
		deps.stored.binanceTradingKey,
		deps.outside.secretSeal,
		deps.outside.tradingKeyVerification,
	)

	binanceTradingKeyController := binancetradingkey.NewBinanceTradingKeyController(
		binancetradingkey.NewBinanceTradingKeyApplication(binanceTradingKeyService),
	)

	// Only the user in the browser may see the key tail or change anything: a trading key must never pass through an AI conversation.
	engine.GET("/users/me/binance-trading-key",
		deps.requiresWebSignIn, binanceTradingKeyController.GetTradingKey)
	engine.GET("/users/me/binance-trading-key/status",
		deps.requiresSignIn, binanceTradingKeyController.GetTradingKeyStatus)
	engine.PUT("/users/me/binance-trading-key",
		deps.requiresWebSignIn, binanceTradingKeyController.SaveTradingKey)
	engine.DELETE("/users/me/binance-trading-key",
		deps.requiresWebSignIn, binanceTradingKeyController.RemoveTradingKey)

	return binanceTradingKeyFeature{
		service: binanceTradingKeyService,
	}
}
