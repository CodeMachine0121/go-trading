package replica

import "context"

//go:generate go tool mockgen -source=i_interrupted_work_failer.go -destination=i_interrupted_work_failer_mock.go -package=replica -self_package=github.com/CodeMachine0121/go-trading/internal/replica -mock_names=IInterruptedWorkFailer=MockInterruptedWorkFailer

// IInterruptedWorkFailer is one kind of work that lives only in the replica that started it.
type IInterruptedWorkFailer interface {
	// FailInterruptedWork marks what replicas other than the live ones left running as failed, and returns how many.
	FailInterruptedWork(executionContext context.Context, liveReplicaNames []string) (int, error)
}
