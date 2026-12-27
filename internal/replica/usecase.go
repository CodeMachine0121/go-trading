package replica

import (
	"context"
	"slices"
	"time"
)

// replicaHeartbeatsBeforeVanished is how many beats a replica may miss before its work counts as interrupted; one late beat is not a death.
const replicaHeartbeatsBeforeVanished = 3

// ReplicaPresenceUseCase says this replica is alive and which others are.
type ReplicaPresenceUseCase struct {
	replicaHeartbeatRepository IReplicaHeartbeatRepository
	now                        func() time.Time
	replicaName                string
	beatInterval               time.Duration
}

func NewReplicaPresenceUseCase(
	replicaHeartbeatRepository IReplicaHeartbeatRepository,
	now func() time.Time,
	replicaName string,
	beatInterval time.Duration,
) *ReplicaPresenceUseCase {
	return &ReplicaPresenceUseCase{
		replicaHeartbeatRepository: replicaHeartbeatRepository,
		now:                        now,
		replicaName:                replicaName,
		beatInterval:               beatInterval,
	}
}

func (replicaPresenceUseCase *ReplicaPresenceUseCase) Beat(executionContext context.Context) error {
	return replicaPresenceUseCase.replicaHeartbeatRepository.Beat(
		executionContext, replicaPresenceUseCase.replicaName, replicaPresenceUseCase.now())
}

// OtherLiveReplicaNames is every other replica still beating; this one is left out, so whatever it left behind under its own name before restarting counts as interrupted.
func (replicaPresenceUseCase *ReplicaPresenceUseCase) OtherLiveReplicaNames(
	executionContext context.Context,
) ([]string, error) {
	seenSince := replicaPresenceUseCase.now().Add(
		-replicaHeartbeatsBeforeVanished * replicaPresenceUseCase.beatInterval)

	replicaNames, findError := replicaPresenceUseCase.replicaHeartbeatRepository.FindSeenSince(
		executionContext, seenSince)
	if findError != nil {
		return nil, findError
	}

	return slices.DeleteFunc(replicaNames, func(replicaName string) bool {
		return replicaName == replicaPresenceUseCase.replicaName
	}), nil
}

// ThisReplicaName is the name this replica marks its own work with.
func (replicaPresenceUseCase *ReplicaPresenceUseCase) ThisReplicaName() string {
	return replicaPresenceUseCase.replicaName
}
