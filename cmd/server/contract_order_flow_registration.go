package main

import (
	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
)

// contractOrderFlowDeps is what the contract order flow feature needs of the rest of the program.
type contractOrderFlowDeps struct {
	foundation
}

// contractOrderFlowFeature is what the contract order flow feature offers to the others.
type contractOrderFlowFeature struct {
	service *contractorderflow.ContractOrderFlowService
}

// register adds no route: scripts read the order flow while they run.
func (deps contractOrderFlowDeps) register() contractOrderFlowFeature {
	// One memory for every contract calculation, replay and bot round, so a day gathered by one is there for the others.
	contractOrderFlowService := contractorderflow.NewContractOrderFlowService(
		deps.outside.contractTradeHistory,
		deps.clock.Now,
		contractorderflow.NewContractOrderFlowMemory(deps.settings.ContractOrderFlow.MemoryBytes),
	)

	return contractOrderFlowFeature{
		service: contractOrderFlowService,
	}
}
