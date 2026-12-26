package main

import (
	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
)

// autoOrderDeps is what the auto order feature needs of the rest of the program.
type autoOrderDeps struct {
	foundation
	above upwardServices
}

// autoOrderFeature is what the auto order feature offers to the others.
type autoOrderFeature struct {
	contractExecution *application.ContractAutoOrderExecutionApplication
}

// register adds no route: a background job carries out what is queued.
func (deps autoOrderDeps) register() autoOrderFeature {
	// Every replica carries out queued auto orders; the queue hands each one to a single replica at a time.
	contractAutoOrderExecutionApplication := application.NewContractAutoOrderExecutionApplication(
		service.NewContractAutoOrderService(
			deps.stored.contractAutoOrder,
			deps.above.strategyBot,
			deps.stored.strategyBot,
			deps.stored.strategyBot,
			deps.stored.binanceTradingKey,
			deps.stored.contractTradingSymbol,
			deps.stored.pendingMessage,
			deps.stored.transaction,
			deps.outside.secretSeal,
			deps.outside.contractOrder,
			deps.outside.tradingKeyVerification,
			deps.clock.Now,
			deps.settings.Replica.Name,
			deps.settings.AutoOrder.ExecutionTimeout,
			deps.settings.AutoOrder.MaxConcurrentExecutions,
		))

	return autoOrderFeature{
		contractExecution: contractAutoOrderExecutionApplication,
	}
}
