package replica

import (
	"context"
	"time"
)

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=replica -self_package=github.com/CodeMachine0121/go-trading/internal/replica -mock_names=IJobLeadershipLeaseRepository=MockJobLeadershipLeaseRepository,IReplicaHeartbeatRepository=MockReplicaHeartbeatRepository,IInterruptedWorkFailer=MockInterruptedWorkFailer

// IJobLeadershipLeaseRepository decides who is on duty in one conditional write, so two replicas can never both believe they won.
type IJobLeadershipLeaseRepository interface {
	// Acquire takes or extends the lease to expiresAt when nobody holds it, it has expired at now, or holderName already holds it; false means someone else does.
	Acquire(
		executionContext context.Context, name string, holderName string, now time.Time, expiresAt time.Time,
	) (bool, error)

	// Release gives the lease up at once, but only when holderName still holds it.
	Release(executionContext context.Context, name string, holderName string) error
}

// IReplicaHeartbeatRepository records which replicas are alive.
type IReplicaHeartbeatRepository interface {
	// Beat records that replicaName was alive at seenAt.
	Beat(executionContext context.Context, replicaName string, seenAt time.Time) error

	// FindSeenSince returns every replica that beat at or after since.
	FindSeenSince(executionContext context.Context, since time.Time) ([]string, error)
}

// IInterruptedWorkFailer is one kind of work that lives only in the replica that started it.
type IInterruptedWorkFailer interface {
	// FailInterruptedWork marks what replicas other than the live ones left running as failed, and returns how many.
	FailInterruptedWork(executionContext context.Context, liveReplicaNames []string) (int, error)
}
