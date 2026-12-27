package job

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/replica"
)

func TestJobLeadershipLeaseJobRenewsOnStartAndNeverReleasesOnStop(t *testing.T) {
	leaseRepository := replica.NewMockJobLeadershipLeaseRepository(t)
	now := func() time.Time { return currentTime }
	renewals := make(chan string, 8)
	leaseRepository.EXPECT().Acquire(mock.Anything, mock.Anything, "replica-a", mock.Anything, mock.Anything).
		RunAndReturn(func(context.Context, string, string, time.Time, time.Time) (bool, error) {
			renewals <- "renewed"
			return true, nil
		}).Maybe()
	// No Release expectation: stopping the job must leave giving the duty back to the server.
	leadership := replica.NewJobLeadershipUseCase(
		leaseRepository, now, replica.NewJobLeadershipTermDomain(30*time.Second, 5*time.Second), "replica-a")

	leaseJob := NewJobLeadershipLeaseJob(leadership, time.Hour)
	leaseJob.Start(t.Context())

	select {
	case <-renewals:
	case <-time.After(5 * time.Second):
		t.Fatal("the lease was not renewed on start")
	}
	leaseJob.Stop()

	// The renewal is seen inside the lease call, a moment before the duty is recorded.
	assert.Eventually(t, leadership.IsLeader, time.Second, 5*time.Millisecond)
}

func TestJobLeadershipLeaseJobSaysWhenTheDutyIsLostOrCannotBeRenewed(t *testing.T) {
	testCases := []struct {
		name          string
		acquireError  error
		expectedWords string
	}{
		{name: "another replica took the duty", expectedWords: "job leadership lost"},
		{name: "the duty could not be renewed", acquireError: errors.New("storage unavailable"),
			expectedWords: "could not be renewed"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			recorded := captureRecords(t)
			leaseRepository := replica.NewMockJobLeadershipLeaseRepository(t)
			now := func() time.Time { return currentTime }
			firstRenewal := leaseRepository.EXPECT().
				Acquire(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(true, nil).Once()
			leaseRepository.EXPECT().Acquire(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(false, testCase.acquireError).NotBefore(firstRenewal).Maybe()
			leaseJob := NewJobLeadershipLeaseJob(replica.NewJobLeadershipUseCase(leaseRepository, now,
				replica.NewJobLeadershipTermDomain(30*time.Second, 5*time.Second), "replica-a"),
				testInterval)
			t.Cleanup(leaseJob.Stop)

			leaseJob.Start(t.Context())

			recorded.waitFor(t, "job leadership gained")
			recorded.waitFor(t, testCase.expectedWords)
		})
	}
}

func TestPendingMessageDispatchJobSaysWhenTheQueueCannotBeRead(t *testing.T) {
	recorded := captureRecords(t)
	mockController := gomock.NewController(t)
	pendingMessageRepository := pendingmessage.NewMockPendingMessageRepository(mockController)
	pendingMessageRepository.EXPECT().DeleteSettledBefore(gomock.Any(), gomock.Any()).
		Return(errors.New("storage unavailable")).AnyTimes()
	now := func() time.Time { return currentTime }
	dispatchJob := NewPendingMessageDispatchJob(pendingmessage.NewPendingMessageUseCase(
		pendingMessageRepository, pendingmessage.NewMockStrategyBotHalter(mockController),
		pendingmessage.NewMockSentSignalForgetter(mockController), nil, now, "replica-a", 2*time.Minute, 8),
		time.Hour)
	t.Cleanup(dispatchJob.Stop)

	dispatchJob.Start(t.Context())

	assert.Contains(t, recorded.waitFor(t, "could not be sent this round"), "storage unavailable")
}
