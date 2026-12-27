package replica

import (
	"context"
)

// InterruptedWorkUseCase marks as failed what a vanished replica was in the middle of: assistant answers and history syncs live only in the replica that started them.
type InterruptedWorkUseCase struct {
	replicaPresenceUseCase *ReplicaPresenceUseCase
	answers                IInterruptedWorkFailer
	historySyncs           IInterruptedWorkFailer
	contractHistorySyncs   IInterruptedWorkFailer
	backtestRuns           IInterruptedWorkFailer
	symbolScreeningRuns    IInterruptedWorkFailer
}

func NewInterruptedWorkUseCase(
	replicaPresenceUseCase *ReplicaPresenceUseCase,
	answers IInterruptedWorkFailer,
	historySyncs IInterruptedWorkFailer,
	contractHistorySyncs IInterruptedWorkFailer,
	backtestRuns IInterruptedWorkFailer,
	symbolScreeningRuns IInterruptedWorkFailer,
) *InterruptedWorkUseCase {
	return &InterruptedWorkUseCase{
		replicaPresenceUseCase: replicaPresenceUseCase,
		answers:                answers,
		historySyncs:           historySyncs,
		contractHistorySyncs:   contractHistorySyncs,
		backtestRuns:           backtestRuns,
		symbolScreeningRuns:    symbolScreeningRuns,
	}
}

// BeatHeartbeat says this replica is still alive, so its own work is never taken for interrupted.
func (interruptedWorkUseCase *InterruptedWorkUseCase) BeatHeartbeat(executionContext context.Context) error {
	return interruptedWorkUseCase.replicaPresenceUseCase.Beat(executionContext)
}

// FailWorkLeftByLastRun runs at startup and spares only other live replicas: with a fixed REPLICA_NAME, anything under this replica's own name was left by its previous run.
// With the default name, which changes on every start, the previous run looks like another replica until it misses three beats; the sweep on duty catches it then.
func (interruptedWorkUseCase *InterruptedWorkUseCase) FailWorkLeftByLastRun(
	executionContext context.Context,
) (InterruptedWorkDto, error) {
	otherLiveReplicaNames, findError := interruptedWorkUseCase.replicaPresenceUseCase.
		OtherLiveReplicaNames(executionContext)
	if findError != nil {
		return InterruptedWorkDto{}, findError
	}

	return interruptedWorkUseCase.failWorkOutside(executionContext, otherLiveReplicaNames)
}

// FailWorkOfVanishedReplicas runs while serving: this replica and every other one still beating are spared.
func (interruptedWorkUseCase *InterruptedWorkUseCase) FailWorkOfVanishedReplicas(
	executionContext context.Context,
) (InterruptedWorkDto, error) {
	otherLiveReplicaNames, findError := interruptedWorkUseCase.replicaPresenceUseCase.
		OtherLiveReplicaNames(executionContext)
	if findError != nil {
		return InterruptedWorkDto{}, findError
	}

	return interruptedWorkUseCase.failWorkOutside(executionContext,
		append(otherLiveReplicaNames, interruptedWorkUseCase.replicaPresenceUseCase.ThisReplicaName()))
}

// failWorkOutside is shared by both sweeps, which differ only in whether this replica's own work is spared; it stops at the first kind that cannot be swept.
func (interruptedWorkUseCase *InterruptedWorkUseCase) failWorkOutside(
	executionContext context.Context, liveReplicaNames []string,
) (InterruptedWorkDto, error) {
	interrupted := InterruptedWorkDto{}
	for _, kind := range []struct {
		failer IInterruptedWorkFailer
		count  *int
	}{
		{failer: interruptedWorkUseCase.answers, count: &interrupted.Answers},
		{failer: interruptedWorkUseCase.historySyncs, count: &interrupted.HistorySyncs},
		{failer: interruptedWorkUseCase.contractHistorySyncs, count: &interrupted.ContractHistorySyncs},
		{failer: interruptedWorkUseCase.backtestRuns, count: &interrupted.BacktestRuns},
		{failer: interruptedWorkUseCase.symbolScreeningRuns, count: &interrupted.SymbolScreeningRuns},
	} {
		failedCount, failError := kind.failer.FailInterruptedWork(executionContext, liveReplicaNames)
		if failError != nil {
			return interrupted, failError
		}
		*kind.count = failedCount
	}

	return interrupted, nil
}
