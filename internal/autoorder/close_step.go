package autoorder

import (
	"context"
	"log"
)

// closeStep closes what the bot opened, unless the venue already has it closed under this order's id, and only then takes down the orders that guarded it.
// The guards stay up until the position is gone: a close that is refused, waits or runs out of time never leaves an open position unguarded.
type closeStep struct {
	run *orderRun
}

func (step closeStep) take(callContext context.Context) (contractAutoOrderStepOutcome, error) {
	run := step.run
	if run.hasCredential {
		fill, findCall := run.service.contractOrderProxy.FindMarketOrder(
			callContext, run.credential, run.order.Symbol(), run.order.CloseClientOrderID())
		if findCall.Failure == ContractOrderFailureNone {
			closedOrder, closedPosition := run.order.AfterClose(run.position, fill)

			return step.takeDownGuards(callContext, closedOrder, closedPosition)
		}
		if findCall.Failure != ContractOrderFailureNotFound {
			return run.fail(callContext, findCall)
		}
	}

	if outcome, refuseError := run.refuseToSend(callContext); outcome != stepContinues || refuseError != nil {
		return outcome, refuseError
	}

	exchangePosition, positionCall := run.service.contractOrderProxy.ReadPosition(callContext, run.credential, run.order.Symbol())
	if positionCall.Failure != ContractOrderFailureNone {
		return run.fail(callContext, positionCall)
	}

	closeOrder, hasSomethingToClose := run.order.CloseOrderFor(run.position, exchangePosition)
	if !hasSomethingToClose {
		closedOrder, closedPosition := run.order.AfterCloseVanished(run.position)

		return step.takeDownGuards(callContext, closedOrder, closedPosition)
	}

	fill, placeCall := run.service.contractOrderProxy.PlaceMarketOrder(callContext, run.credential, closeOrder)
	if placeCall.Failure != ContractOrderFailureNone {
		return run.fail(callContext, placeCall)
	}
	closedOrder, closedPosition := run.order.AfterClose(run.position, fill)

	return step.takeDownGuards(callContext, closedOrder, closedPosition)
}

// takeDownGuards cancels the orders that guarded a position already gone at the venue, then records the close.
// A cancel that may not have gone through is retried: the close is found again by its id, and a guard left behind could later close a new position on the same side.
// A cancel the venue refuses outright is left to the owner, since the close itself went through and must be recorded.
func (step closeStep) takeDownGuards(
	callContext context.Context, closedOrder ContractAutoOrderDomain, closedPosition AutoOrderPositionVo,
) (contractAutoOrderStepOutcome, error) {
	run := step.run
	for _, clientID := range run.order.ProtectiveClientIDsOf(run.position) {
		cancelCall := run.service.contractOrderProxy.CancelProtectiveOrder(callContext, run.credential, run.order.Symbol(), clientID)
		if cancelCall.Failure == ContractOrderFailureUncertain {
			return run.reschedule(callContext)
		}
		if cancelCall.Failure != ContractOrderFailureNone {
			log.Printf("contract auto order %d: a guard of the closed position was not taken down: %s %s %s",
				run.order.ID(), clientID, cancelCall.Failure, cancelCall.ExchangeMessage)
		}
	}

	return run.record(callContext, closedOrder, closedPosition)
}
