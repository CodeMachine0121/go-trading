package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
)

// telegramDeliveryDeps is what the Telegram delivery feature needs of the rest of the program.
type telegramDeliveryDeps struct {
	foundation
	signInGuards
}

// telegramDeliveryFeature is what the Telegram delivery feature offers to the others.
type telegramDeliveryFeature struct {
	service *telegramdelivery.TelegramDeliveryService
}

func (deps telegramDeliveryDeps) register(engine gin.IRouter) telegramDeliveryFeature {
	return telegramDeliveryFeature{
		service: telegramdelivery.Register(engine, telegramdelivery.Deps{
			Deliveries:     deps.stored.telegramDelivery,
			SecretSeal:     deps.outside.secretSeal,
			Messages:       deps.outside.telegramMessage,
			RequiresSignIn: deps.requiresSignIn,
		}),
	}
}
