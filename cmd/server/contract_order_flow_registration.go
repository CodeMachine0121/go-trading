package main

import "github.com/CodeMachine0121/go-trading/internal/domain/service"

// contractOrderFlowDeps is what the contract order flow feature needs of the rest of the program.
type contractOrderFlowDeps struct {
	foundation
}

// contractOrderFlowFeature is what the contract order flow feature offers to the others.
type contractOrderFlowFeature struct {
	service *service.ContractOrderFlowService
}

// register adds no route: scripts read the order flow while they run.
func (deps contractOrderFlowDeps) register() contractOrderFlowFeature {
	// One memory for every contract calculation, replay and bot round, so a day gathered by one is there for the others.
	contractOrderFlowService := service.NewContractOrderFlowService(
		deps.outside.contractTradeHistory,
		deps.clock.Now,
		service.NewContractOrderFlowMemory(deps.settings.ContractOrderFlow.MemoryBytes),
	)

	return contractOrderFlowFeature{
		service: contractOrderFlowService,
	}
}
