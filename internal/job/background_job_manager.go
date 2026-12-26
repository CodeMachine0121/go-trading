package job

import (
	"context"
)

type BackgroundJobManager struct {
	backgroundJobs []IBackgroundJob
}

func NewBackgroundJobManager(backgroundJobs []IBackgroundJob) *BackgroundJobManager {
	return &BackgroundJobManager{backgroundJobs: backgroundJobs}
}

// StartAll with no jobs is how background work is switched off.
func (backgroundJobManager *BackgroundJobManager) StartAll(executionContext context.Context) {
	for _, backgroundJob := range backgroundJobManager.backgroundJobs {
		backgroundJob.Start(executionContext)
	}
}

// StopAll stops jobs in order without waiting for in-flight work; the context owner decides how long to wait.
func (backgroundJobManager *BackgroundJobManager) StopAll() {
	for _, backgroundJob := range backgroundJobManager.backgroundJobs {
		backgroundJob.Stop()
	}
}

// WaitAll waits until every job's in-flight round has ended, or the context gives up first; it is how the caller knows nothing is still running.
func (backgroundJobManager *BackgroundJobManager) WaitAll(executionContext context.Context) bool {
	for _, backgroundJob := range backgroundJobManager.backgroundJobs {
		select {
		case <-backgroundJob.Finished():
		case <-executionContext.Done():
			return false
		}
	}

	return true
}
