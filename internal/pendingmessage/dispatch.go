package pendingmessage

import (
	"context"
	"log"
	"time"
)

// pendingMessageDispatch is one replica's hold on one queued message while it sends it or gives it up. It holds no business rule; those stay on PendingMessageDomain.
type pendingMessageDispatch struct {
	service *PendingMessageService
	message PendingMessageDomain
}

// claim takes the message at the moment its turn comes, which it hands back; false means another replica has it or the queue could not say.
func (dispatch pendingMessageDispatch) claim(executionContext context.Context) (time.Time, bool) {
	claimedAt := dispatch.service.now()

	claimed, claimError := dispatch.service.pendingMessageRepository.Claim(
		executionContext, dispatch.message.ID(), dispatch.service.replicaName, claimedAt,
		claimedAt.Add(dispatch.service.sendTimeout))
	if claimError != nil {
		log.Printf("pending message %d could not be taken: %v", dispatch.message.ID(), claimError)

		return claimedAt, false
	}
	if claimed && dispatch.message.IsBeingSentAgain() {
		log.Printf("pending message %d is being sent again: the replica sending it never said how it went", dispatch.message.ID())
	}

	return claimedAt, claimed
}

// giveUpExpired never sends the message. The signal is forgotten before giving up, so a crash between the two can only cause a resend, never a lost signal.
func (dispatch pendingMessageDispatch) giveUpExpired(executionContext context.Context, claimedAt time.Time) {
	if roundDueAt, speaksForARound := dispatch.message.RoundDueAt(); speaksForARound && dispatch.message.ForgetsSignalWhenAbandoned() {
		if forgetError := dispatch.service.sentSignalForgetter.ForgetSentSignal(
			executionContext, dispatch.message.StrategyBotID(), dispatch.message.Symbol(), roundDueAt); forgetError != nil {
			log.Printf("pending message %d expired but its bot could not forget the signal: %v", dispatch.message.ID(), forgetError)

			return
		}
	}

	if dispatch.abandon(executionContext, PendingMessageAbandonedExpired, claimedAt) {
		log.Printf("pending message %d given up: not sent before it stopped mattering", dispatch.message.ID())
	}
}

// send makes one attempt, settles the message by what came of it, and reports whether it arrived.
func (dispatch pendingMessageDispatch) send(executionContext context.Context) bool {
	deliveryResult, deliverError := dispatch.service.telegramDeliveryUseCase.DeliverPendingMessage(
		executionContext, dispatch.message.RecipientUserID(), dispatch.message.Text())
	settledAt := dispatch.service.now()
	outcome := dispatch.message.AfterAttempt(deliveryResult, deliverError, settledAt)

	switch outcome.Kind {
	case PendingMessageAttemptSent:
		if markError := dispatch.service.pendingMessageRepository.MarkSent(
			executionContext, dispatch.message.ID(), dispatch.service.replicaName, settledAt); markError != nil {
			// Left sending, so it is sent again once the claim runs out: a repeat beats a silent loss.
			log.Printf("pending message %d was sent but could not be marked so: %v", dispatch.message.ID(), markError)
		}

		return true
	case PendingMessageAttemptRefused:
		if haltError := dispatch.service.strategyBotHalter.HaltForRefusedMessage(
			executionContext, dispatch.message.StrategyBotID(), outcome.AbandonReason, settledAt); haltError != nil {
			log.Printf("pending message %d was refused but its bot could not be halted: %v", dispatch.message.ID(), haltError)

			return false
		}

		if dispatch.abandon(executionContext, outcome.AbandonReason, settledAt) {
			log.Printf("pending message %d given up and its bot halted: %s", dispatch.message.ID(), outcome.AbandonReason)
		}
	default:
		if rescheduleError := dispatch.service.pendingMessageRepository.Reschedule(
			executionContext, dispatch.message.ID(), dispatch.service.replicaName, outcome.AttemptCount,
			outcome.NextAttemptAt); rescheduleError != nil {
			log.Printf("pending message %d could not be put back to wait: %v", dispatch.message.ID(), rescheduleError)
		}
	}

	return false
}

// abandon settles the message as never to be sent and reports whether that was written.
func (dispatch pendingMessageDispatch) abandon(
	executionContext context.Context, reason PendingMessageAbandonReasonVo, settledAt time.Time,
) bool {
	if abandonError := dispatch.service.pendingMessageRepository.Abandon(
		executionContext, dispatch.message.ID(), dispatch.service.replicaName, reason, settledAt); abandonError != nil {
		log.Printf("pending message %d could not be given up: %v", dispatch.message.ID(), abandonError)

		return false
	}

	return true
}
