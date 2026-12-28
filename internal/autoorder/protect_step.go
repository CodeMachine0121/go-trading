package autoorder

import (
	"context"
	"log"
)

// protectStep places whichever protective orders the venue has no record of; one that cannot get through is retried for
// a while, then left to the owner. The brakes are not consulted here: the position is already open, and leaving it
// unguarded is never what pulling a brake means.
type protectStep struct {
	run *orderRun
}

func (p protectStep) take(ctx context.Context) (contractAutoOrderStepOutcome, error) {
	run := p.run
	placed := map[ContractProtectiveOrderKindVo]bool{}
	unconfirmed := map[ContractProtectiveOrderKindVo]bool{}

	for _, protectiveOrder := range run.order.ProtectiveOrders() {
		if !run.hasCredential {
			continue
		}

		call := run.useCase.contractOrderProxy.FindProtectiveOrder(
			ctx, run.credential, protectiveOrder.Symbol, protectiveOrder.ClientOrderID)
		if call.Failure == ContractOrderFailureNotFound {
			call = run.useCase.contractOrderProxy.PlaceProtectiveOrder(ctx, run.credential, protectiveOrder)
		}

		switch {
		case call.Failure == ContractOrderFailureNone:
			placed[protectiveOrder.Kind] = true
		case call.Failure == ContractOrderFailureUncertain && run.order.MayKeepTryingProtectionAt(run.useCase.now()):
			return run.reschedule(ctx)
		default:
			unconfirmed[protectiveOrder.Kind] = call.Failure == ContractOrderFailureUncertain
			log.Printf("contract auto order %d: a protective order was not placed: %s %s",
				run.order.ID(), call.Failure, call.ExchangeMessage)
		}
	}

	protectedOrder, protectedPosition := run.order.AfterProtection(run.position, placed, unconfirmed)

	return run.record(ctx, protectedOrder, protectedPosition)
}
