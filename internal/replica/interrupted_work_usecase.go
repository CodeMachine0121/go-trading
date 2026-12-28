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
func (u *InterruptedWorkUseCase) BeatHeartbeat(executionContext context.Context) error {
	return u.replicaPresenceUseCase.Beat(executionContext)
}

// FailWorkLeftByLastRun runs at startup and spares only other live replicas: with a fixed REPLICA_NAME, anything under this replica's own name was left by its previous run.
// With the default name, which changes on every start, the previous run looks like another replica until it misses three beats; the sweep on duty catches it then.
func (u *InterruptedWorkUseCase) FailWorkLeftByLastRun(
	executionContext context.Context,
) (InterruptedWorkDto, error) {
	otherLiveReplicaNames, findError := u.replicaPresenceUseCase.
		OtherLiveReplicaNames(executionContext)
	if findError != nil {
		return InterruptedWorkDto{}, findError
	}

	return u.failWorkOutside(executionContext, otherLiveReplicaNames)
}

// FailWorkOfVanishedReplicas runs while serving: this replica and every other one still beating are spared.
func (u *InterruptedWorkUseCase) FailWorkOfVanishedReplicas(
	executionContext context.Context,
) (InterruptedWorkDto, error) {
	otherLiveReplicaNames, findError := u.replicaPresenceUseCase.
		OtherLiveReplicaNames(executionContext)
	if findError != nil {
		return InterruptedWorkDto{}, findError
	}

	return u.failWorkOutside(executionContext,
		append(otherLiveReplicaNames, u.replicaPresenceUseCase.ThisReplicaName()))
}

// failWorkOutside is shared by both sweeps, which differ only in whether this replica's own work is spared; it stops at the first kind that cannot be swept.
func (u *InterruptedWorkUseCase) failWorkOutside(
	executionContext context.Context, liveReplicaNames []string,
) (InterruptedWorkDto, error) {
	interrupted := InterruptedWorkDto{}
	for _, kind := range []struct {
		failer IInterruptedWorkFailer
		count  *int
	}{
		{failer: u.answers, count: &interrupted.Answers},
		{failer: u.historySyncs, count: &interrupted.HistorySyncs},
		{failer: u.contractHistorySyncs, count: &interrupted.ContractHistorySyncs},
		{failer: u.backtestRuns, count: &interrupted.BacktestRuns},
		{failer: u.symbolScreeningRuns, count: &interrupted.SymbolScreeningRuns},
	} {
		failedCount, failError := kind.failer.FailInterruptedWork(executionContext, liveReplicaNames)
		if failError != nil {
			return interrupted, failError
		}
		*kind.count = failedCount
	}

	return interrupted, nil
}
