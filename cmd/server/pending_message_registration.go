package main

import (
	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
)

// pendingMessageDeps is what the pending message feature needs of the rest of the program.
type pendingMessageDeps struct {
	foundation
	above    upwardServices
	telegram telegramDeliveryFeature
}

// pendingMessageFeature is what the pending message feature offers to the others.
type pendingMessageFeature struct {
	dispatch *application.PendingMessageDispatchApplication
	service  *service.PendingMessageService
}

// register adds no route: a background job sends what is queued.
func (deps pendingMessageDeps) register() pendingMessageFeature {
	// Every replica sends queued messages; the queue hands each one to a single replica at a time.
	pendingMessageService := service.NewPendingMessageService(
		deps.stored.pendingMessage,
		deps.above.strategyBot,
		deps.above.strategyBot,
		deps.telegram.service,
		deps.clock.Now,
		deps.settings.Replica.Name,
		deps.settings.PendingMessage.SendTimeout,
		deps.settings.PendingMessage.MaxConcurrentDeliveries,
	)
	pendingMessageDispatchApplication := application.NewPendingMessageDispatchApplication(pendingMessageService)

	return pendingMessageFeature{
		dispatch: pendingMessageDispatchApplication,
		service:  pendingMessageService,
	}
}
