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
	return binanceTradingKeyFeature{
		service: binancetradingkey.Register(engine, binancetradingkey.Deps{
			TradingKeys:       deps.stored.binanceTradingKey,
			SecretSeal:        deps.outside.secretSeal,
			Verifications:     deps.outside.tradingKeyVerification,
			RequiresSignIn:    deps.requiresSignIn,
			RequiresWebSignIn: deps.requiresWebSignIn,
		}),
	}
}
