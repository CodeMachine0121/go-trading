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
	telegramDeliveryService := telegramdelivery.NewTelegramDeliveryService(
		deps.stored.telegramDelivery,
		deps.outside.secretSeal,
		deps.outside.telegramMessage,
	)

	telegramDeliveryController := telegramdelivery.NewTelegramDeliveryController(
		telegramdelivery.NewTelegramDeliveryApplication(telegramDeliveryService),
	)

	engine.GET("/users/me/telegram-delivery",
		deps.requiresSignIn, telegramDeliveryController.GetDeliverySetting)
	// PUT because each person has at most one setting, so it is idempotent.
	engine.PUT("/users/me/telegram-delivery",
		deps.requiresSignIn, telegramDeliveryController.SaveDeliverySetting)
	engine.DELETE("/users/me/telegram-delivery",
		deps.requiresSignIn, telegramDeliveryController.RemoveDeliverySetting)
	engine.POST("/users/me/telegram-delivery/test-message",
		deps.requiresSignIn, telegramDeliveryController.SendTestMessage)

	return telegramDeliveryFeature{
		service: telegramDeliveryService,
	}
}
