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

// failWorkOutside is shared by both sweeps, which differ only in whether this replica's own work is spared; it stops at the first kind that cannot be swept.
func (interruptedWorkApplication *InterruptedWorkApplication) failWorkOutside(
	executionContext context.Context, liveReplicaNames []string,
) (InterruptedWorkDto, error) {
	interrupted := InterruptedWorkDto{}
	for _, kind := range []struct {
		failer IInterruptedWorkFailer
		count  *int
	}{
		{failer: interruptedWorkApplication.answers, count: &interrupted.Answers},
		{failer: interruptedWorkApplication.historySyncs, count: &interrupted.HistorySyncs},
		{failer: interruptedWorkApplication.contractHistorySyncs, count: &interrupted.ContractHistorySyncs},
		{failer: interruptedWorkApplication.backtestRuns, count: &interrupted.BacktestRuns},
		{failer: interruptedWorkApplication.symbolScreeningRuns, count: &interrupted.SymbolScreeningRuns},
	} {
		failedCount, failError := kind.failer.FailInterruptedWork(executionContext, liveReplicaNames)
		if failError != nil {
			return interrupted, failError
		}
		*kind.count = failedCount
	}

	return interrupted, nil
}
