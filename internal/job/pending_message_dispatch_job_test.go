package job

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"

	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
)

func TestPendingMessageDispatchJob_LooksAtTheQueueOnStartAndThenEveryInterval(t *testing.T) {
	looks := make(chan string, 64)
	pendingMessageRepository := pendingmessage.NewMockPendingMessageRepository(t)
	pendingMessageRepository.EXPECT().DeleteSettledBefore(mock.Anything, mock.Anything).Return(nil).Maybe()
	pendingMessageRepository.EXPECT().ListDispatchCandidates(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(context.Context, time.Time, int) ([]pendingmessage.PendingMessage, error) {
			looks <- "look"

			return []pendingmessage.PendingMessage{}, nil
		}).Maybe()
	now := func() time.Time { return currentTime }
	dispatchJob := NewPendingMessageDispatchJob(pendingmessage.NewPendingMessageUseCase(
		pendingMessageRepository, pendingmessage.NewMockStrategyBotHalter(t),
		pendingmessage.NewMockSentSignalForgetter(t), nil, now, "replica-a", 2*time.Minute, 8),
		testInterval)
	t.Cleanup(dispatchJob.Stop)

	dispatchJob.Start(t.Context())

	nextFrom(t, looks)
	nextFrom(t, looks)
}
