package job

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func TestStartAllStartsEveryJobItHolds(t *testing.T) {
	backgroundJobs := make([]IBackgroundJob, 0, 3)
	for range 3 {
		backgroundJob := NewMockBackgroundJob(t)
		backgroundJob.EXPECT().Start(mock.Anything).Once()
		backgroundJobs = append(backgroundJobs, backgroundJob)
	}

	NewJobScheduler(backgroundJobs).StartAll(t.Context())
}

func TestStartAllWithNoJobsDoesNothing(t *testing.T) {
	NewJobScheduler([]IBackgroundJob{}).StartAll(t.Context())
}

func TestStopAllStopsEveryJobItHolds(t *testing.T) {
	backgroundJobs := make([]IBackgroundJob, 0, 3)
	for range 3 {
		backgroundJob := NewMockBackgroundJob(t)
		backgroundJob.EXPECT().Stop().Once()
		backgroundJobs = append(backgroundJobs, backgroundJob)
	}

	NewJobScheduler(backgroundJobs).StopAll()
}

func TestStopAllWithNoJobsDoesNothing(t *testing.T) {
	NewJobScheduler([]IBackgroundJob{}).StopAll()
}

func TestWaitAllReturnsOnceEveryJobHasFinished(t *testing.T) {
	finished := make(chan struct{})
	close(finished)
	backgroundJob := NewMockBackgroundJob(t)
	backgroundJob.EXPECT().Finished().Return(finished).Once()

	assert.True(t, NewJobScheduler([]IBackgroundJob{backgroundJob}).WaitAll(t.Context()))
}

func TestWaitAllGivesUpWhenAJobNeverFinishes(t *testing.T) {
	backgroundJob := NewMockBackgroundJob(t)
	backgroundJob.EXPECT().Finished().Return(make(chan struct{})).Once()
	waiting, giveUp := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer giveUp()

	assert.False(t, NewJobScheduler([]IBackgroundJob{backgroundJob}).WaitAll(waiting))
}

func TestAJobFinishesOnceStoppedAndItsRoundHasEnded(t *testing.T) {
	scanJob := newStrategyBotScanJobUnderTest(t, make(chan struct{}, 8), nil)
	scanJob.Start(t.Context())

	scanJob.Stop()

	select {
	case <-scanJob.Finished():
	case <-time.After(2 * time.Second):
		t.Fatal("a stopped job never said it had finished")
	}
}
