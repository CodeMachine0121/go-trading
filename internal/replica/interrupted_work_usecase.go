package replica

import (
	"context"
)

// InterruptedWorkApplication marks as failed what a vanished replica was in the middle of: assistant answers and history syncs live only in the replica that started them.
type InterruptedWorkApplication struct {
	replicaPresenceService *ReplicaPresenceService
	answers                IInterruptedWorkFailer
	historySyncs           IInterruptedWorkFailer
	contractHistorySyncs   IInterruptedWorkFailer
	backtestRuns           IInterruptedWorkFailer
	symbolScreeningRuns    IInterruptedWorkFailer
}

func NewInterruptedWorkApplication(
	replicaPresenceService *ReplicaPresenceService,
	answers IInterruptedWorkFailer,
	historySyncs IInterruptedWorkFailer,
	contractHistorySyncs IInterruptedWorkFailer,
	backtestRuns IInterruptedWorkFailer,
	symbolScreeningRuns IInterruptedWorkFailer,
) *InterruptedWorkApplication {
	return &InterruptedWorkApplication{
		replicaPresenceService: replicaPresenceService,
		answers:                answers,
		historySyncs:           historySyncs,
		contractHistorySyncs:   contractHistorySyncs,
		backtestRuns:           backtestRuns,
		symbolScreeningRuns:    symbolScreeningRuns,
	}
}

// BeatHeartbeat says this replica is still alive, so its own work is never taken for interrupted.
func (interruptedWorkApplication *InterruptedWorkApplication) BeatHeartbeat(executionContext context.Context) error {
	return interruptedWorkApplication.replicaPresenceService.Beat(executionContext)
}

// FailWorkLeftByLastRun runs at startup and spares only other live replicas: with a fixed REPLICA_NAME, anything under this replica's own name was left by its previous run.
// With the default name, which changes on every start, the previous run looks like another replica until it misses three beats; the sweep on duty catches it then.
func (interruptedWorkApplication *InterruptedWorkApplication) FailWorkLeftByLastRun(
	executionContext context.Context,
) (InterruptedWorkDto, error) {
	otherLiveReplicaNames, findError := interruptedWorkApplication.replicaPresenceService.
		OtherLiveReplicaNames(executionContext)
	if findError != nil {
		return InterruptedWorkDto{}, findError
	}

	return interruptedWorkApplication.failWorkOutside(executionContext, otherLiveReplicaNames)
}

// FailWorkOfVanishedReplicas runs while serving: this replica and every other one still beating are spared.
func (interruptedWorkApplication *InterruptedWorkApplication) FailWorkOfVanishedReplicas(
	executionContext context.Context,
) (InterruptedWorkDto, error) {
	otherLiveReplicaNames, findError := interruptedWorkApplication.replicaPresenceService.
		OtherLiveReplicaNames(executionContext)
	if findError != nil {
		return InterruptedWorkDto{}, findError
	}

	return interruptedWorkApplication.failWorkOutside(executionContext,
		append(otherLiveReplicaNames, interruptedWorkApplication.replicaPresenceService.ThisReplicaName()))
}

// failWorkOutside is shared by both sweeps, which differ only in whether this replica's own work is spared.
func (interruptedWorkApplication *InterruptedWorkApplication) failWorkOutside(
	executionContext context.Context, liveReplicaNames []string,
) (InterruptedWorkDto, error) {
	answerCount, answerError := interruptedWorkApplication.answers.
		FailInterruptedWork(executionContext, liveReplicaNames)
	if answerError != nil {
		return InterruptedWorkDto{}, answerError
	}

	historySyncCount, historySyncError := interruptedWorkApplication.historySyncs.
		FailInterruptedWork(executionContext, liveReplicaNames)
	if historySyncError != nil {
		return InterruptedWorkDto{Answers: answerCount}, historySyncError
	}

	contractHistorySyncCount, contractHistorySyncError := interruptedWorkApplication.contractHistorySyncs.
		FailInterruptedWork(executionContext, liveReplicaNames)
	if contractHistorySyncError != nil {
		return InterruptedWorkDto{Answers: answerCount, HistorySyncs: historySyncCount}, contractHistorySyncError
	}

	backtestRunCount, backtestRunError := interruptedWorkApplication.backtestRuns.FailInterruptedWork(
		executionContext, liveReplicaNames)
	if backtestRunError != nil {
		return InterruptedWorkDto{
			Answers: answerCount, HistorySyncs: historySyncCount, ContractHistorySyncs: contractHistorySyncCount,
		}, backtestRunError
	}

	symbolScreeningRunCount, symbolScreeningRunError := interruptedWorkApplication.symbolScreeningRuns.
		FailInterruptedWork(executionContext, liveReplicaNames)

	return InterruptedWorkDto{
		Answers:              answerCount,
		HistorySyncs:         historySyncCount,
		ContractHistorySyncs: contractHistorySyncCount,
		BacktestRuns:         backtestRunCount,
		SymbolScreeningRuns:  symbolScreeningRunCount,
	}, symbolScreeningRunError
}
