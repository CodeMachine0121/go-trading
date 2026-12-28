package pendingmessage

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
)

// pendingMessageReadLimit bounds one look at the queue; since each person contributes only their oldest message and anything already expired, it is reached only with this many people waiting at once.
const pendingMessageReadLimit = 500

// PendingMessageUseCase sends what bots have queued, at least once each; every replica runs it, and the queue makes sure each message is taken by one at a time.
type PendingMessageUseCase struct {
	pendingMessageRepository IPendingMessageRepository
	strategyBotHalter        IStrategyBotHalter
	sentSignalForgetter      ISentSignalForgetter
	telegramDeliveryUseCase  *telegramdelivery.TelegramDeliveryUseCase
	now                      func() time.Time
	replicaName              string
	// sendTimeout is how long a replica holds a message it is sending; past it, another replica sends it again.
	sendTimeout             time.Duration
	maxConcurrentDeliveries int

	trimSchedule trimSchedule
}

func NewPendingMessageUseCase(
	pendingMessageRepository IPendingMessageRepository,
	strategyBotHalter IStrategyBotHalter,
	sentSignalForgetter ISentSignalForgetter,
	telegramDeliveryUseCase *telegramdelivery.TelegramDeliveryUseCase,
	now func() time.Time,
	replicaName string,
	sendTimeout time.Duration,
	maxConcurrentDeliveries int,
) *PendingMessageUseCase {
	return &PendingMessageUseCase{
		pendingMessageRepository: pendingMessageRepository,
		strategyBotHalter:        strategyBotHalter,
		sentSignalForgetter:      sentSignalForgetter,
		telegramDeliveryUseCase:  telegramDeliveryUseCase,
		now:                      now,
		replicaName:              replicaName,
		sendTimeout:              sendTimeout,
		maxConcurrentDeliveries:  max(maxConcurrentDeliveries, 1),
	}
}

// EnqueueLifecycleMessage queues what a bot says about itself, such as having started or stopped.
func (u *PendingMessageUseCase) EnqueueLifecycleMessage(
	executionContext context.Context, lifecycleMessage LifecycleMessageDto,
) error {
	return u.pendingMessageRepository.Enqueue(executionContext,
		NewLifecyclePendingMessageDomain(
			lifecycleMessage.StrategyBotID, lifecycleMessage.RecipientUserID, lifecycleMessage.Text,
			u.now()).ToEntity())
}

// Dispatch sends each person's oldest due message and reports how many arrived.
// A failure on one message is logged and left for its claim to run out, so it never stops the others.
// Each message reads the clock when its turn comes, so a long batch never claims with a deadline already past.
func (u *PendingMessageUseCase) Dispatch(
	executionContext context.Context,
) (int, error) {
	lookedAt := u.now()

	// Trimmed here rather than by its own schedule, so there is no second job that could stop running.
	if u.trimSchedule.takeTurn(lookedAt) {
		if trimError := u.pendingMessageRepository.DeleteSettledBefore(
			executionContext, lookedAt.Add(-PendingMessageRetention)); trimError != nil {
			return 0, trimError
		}
	}

	candidates, findError := u.pendingMessageRepository.ListDispatchCandidates(
		executionContext, lookedAt, pendingMessageReadLimit)
	if findError != nil {
		return 0, findError
	}

	deliveredCount := atomic.Int64{}
	waitGroup := sync.WaitGroup{}
	deliverySlots := make(chan struct{}, u.maxConcurrentDeliveries)

	for _, dueMessage := range NewPendingMessageQueueDomain(candidates).DueAt(lookedAt) {
		waitGroup.Add(1)
		deliverySlots <- struct{}{}

		go func() {
			defer waitGroup.Done()
			defer func() { <-deliverySlots }()

			dispatch := pendingMessageDispatch{useCase: u, message: dueMessage}
			claimedAt, claimed := dispatch.claim(executionContext)
			if !claimed {
				return
			}
			if dueMessage.IsExpiredAt(claimedAt) {
				dispatch.giveUpExpired(executionContext, claimedAt)

				return
			}
			if dispatch.send(executionContext) {
				deliveredCount.Add(1)
			}
		}()
	}

	waitGroup.Wait()

	return int(deliveredCount.Load()), nil
}
