package job

import "context"

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=job -self_package=github.com/CodeMachine0121/go-trading/internal/job -mock_names=IBackgroundJob=MockBackgroundJob

// IBackgroundJob must not block in Start; Stop means finish in-hand work, while a done context abandons in-flight calls.
type IBackgroundJob interface {
	Start(executionContext context.Context)
	Stop()
	// Finished closes once the job has stopped, by Stop or by its context, and its in-flight round has ended.
	Finished() <-chan struct{}
}
