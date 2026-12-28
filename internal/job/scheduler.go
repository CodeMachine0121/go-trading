package job

import (
	"context"
)

// JobScheduler starts and stops the background jobs together, without knowing what any of them does.
type JobScheduler struct {
	backgroundJobs []IBackgroundJob
}

func NewJobScheduler(backgroundJobs []IBackgroundJob) *JobScheduler {
	return &JobScheduler{backgroundJobs: backgroundJobs}
}

// StartAll with no jobs is how background work is switched off.
func (j *JobScheduler) StartAll(ctx context.Context) {
	for _, backgroundJob := range j.backgroundJobs {
		backgroundJob.Start(ctx)
	}
}

// StopAll stops jobs in order without waiting for in-flight work; the context owner decides how long to wait.
func (j *JobScheduler) StopAll() {
	for _, backgroundJob := range j.backgroundJobs {
		backgroundJob.Stop()
	}
}

// WaitAll waits until every job's in-flight round has ended, or the context gives up first; it is how the caller knows
// nothing is still running.
func (j *JobScheduler) WaitAll(ctx context.Context) bool {
	for _, backgroundJob := range j.backgroundJobs {
		select {
		case <-backgroundJob.Finished():
		case <-ctx.Done():
			return false
		}
	}

	return true
}
