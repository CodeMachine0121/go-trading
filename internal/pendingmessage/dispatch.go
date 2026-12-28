package pendingmessage

import (
	"context"
	"log"
	"time"
)

// pendingMessageDispatch is one replica's hold on one queued message while it sends it or gives it up. It holds no business rule; those stay on PendingMessageDomain.
type pendingMessageDispatch struct {
	useCase *PendingMessageUseCase
	message PendingMessageDomain
}

// claim takes the message at the moment its turn comes, which it hands back; false means another replica has it or the queue could not say.
func (p pendingMessageDispatch) claim(executionContext context.Context) (time.Time, bool) {
	claimedAt := p.useCase.now()

	claimed, claimError := p.useCase.pendingMessageRepository.Claim(
		executionContext, p.message.ID(), p.useCase.replicaName, claimedAt,
		claimedAt.Add(p.useCase.sendTimeout))
	if claimError != nil {
		log.Printf("pending message %d could not be taken: %v", p.message.ID(), claimError)

		return claimedAt, false
	}
	if claimed && p.message.IsBeingSentAgain() {
		log.Printf("pending message %d is being sent again: the replica sending it never said how it went", p.message.ID())
	}

	return claimedAt, claimed
}

// giveUpExpired never sends the message. The signal is forgotten before giving up, so a crash between the two can only cause a resend, never a lost signal.
func (p pendingMessageDispatch) giveUpExpired(executionContext context.Context, claimedAt time.Time) {
	if roundDueAt, speaksForARound := p.message.RoundDueAt(); speaksForARound && p.message.ForgetsSignalWhenAbandoned() {
		if forgetError := p.useCase.sentSignalForgetter.ForgetSentSignal(
			executionContext, p.message.StrategyBotID(), p.message.Symbol(), roundDueAt); forgetError != nil {
			log.Printf("pending message %d expired but its bot could not forget the signal: %v", p.message.ID(), forgetError)

			return
		}
	}

	if p.abandon(executionContext, PendingMessageAbandonedExpired, claimedAt) {
		log.Printf("pending message %d given up: not sent before it stopped mattering", p.message.ID())
	}
}

// send makes one attempt, settles the message by what came of it, and reports whether it arrived.
func (p pendingMessageDispatch) send(executionContext context.Context) bool {
	deliveryResult, deliverError := p.useCase.telegramDeliveryUseCase.DeliverPendingMessage(
		executionContext, p.message.RecipientUserID(), p.message.Text())
	settledAt := p.useCase.now()
	outcome := p.message.AfterAttempt(deliveryResult, deliverError, settledAt)

	switch outcome.Kind {
	case PendingMessageAttemptSent:
		if markError := p.useCase.pendingMessageRepository.MarkSent(
			executionContext, p.message.ID(), p.useCase.replicaName, settledAt); markError != nil {
			// Left sending, so it is sent again once the claim runs out: a repeat beats a silent loss.
			log.Printf("pending message %d was sent but could not be marked so: %v", p.message.ID(), markError)
		}

		return true
	case PendingMessageAttemptRefused:
		if haltError := p.useCase.strategyBotHalter.HaltForRefusedMessage(
			executionContext, p.message.StrategyBotID(), outcome.AbandonReason, settledAt); haltError != nil {
			log.Printf("pending message %d was refused but its bot could not be halted: %v", p.message.ID(), haltError)

			return false
		}

		if p.abandon(executionContext, outcome.AbandonReason, settledAt) {
			log.Printf("pending message %d given up and its bot halted: %s", p.message.ID(), outcome.AbandonReason)
		}
	default:
		if rescheduleError := p.useCase.pendingMessageRepository.Reschedule(
			executionContext, p.message.ID(), p.useCase.replicaName, outcome.AttemptCount,
			outcome.NextAttemptAt); rescheduleError != nil {
			log.Printf("pending message %d could not be put back to wait: %v", p.message.ID(), rescheduleError)
		}
	}

	return false
}

// abandon settles the message as never to be sent and reports whether that was written.
func (p pendingMessageDispatch) abandon(
	executionContext context.Context, reason PendingMessageAbandonReasonVo, settledAt time.Time,
) bool {
	if abandonError := p.useCase.pendingMessageRepository.Abandon(
		executionContext, p.message.ID(), p.useCase.replicaName, reason, settledAt); abandonError != nil {
		log.Printf("pending message %d could not be given up: %v", p.message.ID(), abandonError)

		return false
	}

	return true
}
