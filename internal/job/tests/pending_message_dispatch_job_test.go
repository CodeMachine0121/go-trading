package job_test

import (
	"context"
	"testing"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/job"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
)

func TestPendingMessageDispatchJobLooksAtTheQueueOnStartAndThenEveryInterval(t *testing.T) {
	mockController := gomock.NewController(t)
	looks := make(chan string, 64)
	pendingMessageRepository := pendingmessage.NewMockPendingMessageRepository(mockController)
	pendingMessageRepository.EXPECT().DeleteSettledBefore(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()
	pendingMessageRepository.EXPECT().FindDispatchCandidates(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(context.Context, time.Time, int) ([]pendingmessage.PendingMessage, error) {
			looks <- "look"

			return []pendingmessage.PendingMessage{}, nil
		}).AnyTimes()
	clockProxy := mocks.NewMockIClockProxy(mockController)
	clockProxy.EXPECT().Now().Return(currentTime).AnyTimes()
	dispatchJob := job.NewPendingMessageDispatchJob(pendingmessage.NewPendingMessageDispatchApplication(
		pendingmessage.NewPendingMessageService(pendingMessageRepository, pendingmessage.NewMockStrategyBotHalter(mockController),
			pendingmessage.NewMockSentSignalForgetter(mockController), nil, clockProxy.Now, "replica-a", 2*time.Minute, 8)),
		testInterval)
	t.Cleanup(dispatchJob.Stop)

	dispatchJob.Start(t.Context())

	nextFrom(t, looks)
	nextFrom(t, looks)
}
