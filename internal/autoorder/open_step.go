package autoorder

import "context"

// openStep sets the contract to isolated margin at the bot's leverage and places the entry order, unless the venue already has it under this order's id; either way the entry is then followed.
type openStep struct {
	run *orderRun
}

func (step openStep) take(callContext context.Context) (contractAutoOrderStepOutcome, error) {
	run := step.run
	entryOrder, hasTickSize := run.order.EntryOrder(run.tickSize)

	if run.hasCredential && hasTickSize {
		state, findCall := run.service.contractOrderProxy.FindOrder(
			callContext, run.credential, run.order.Symbol(), run.order.OpenClientOrderID())
		if findCall.Failure == ContractOrderFailureNone {
			return step.followPlaced(callContext, entryOrder, state)
		}
		if findCall.Failure != ContractOrderFailureNotFound {
			return run.fail(callContext, findCall)
		}
	}

	if outcome, refuseError := run.refuseToSend(callContext); outcome != stepContinues || refuseError != nil {
		return outcome, refuseError
	}
	if !hasTickSize {
		return run.settle(callContext, run.order.SettledWithoutTickSize(run.service.now()))
	}

	prepareCall := run.service.contractOrderProxy.PrepareIsolatedLeverage(
		callContext, run.credential, run.order.Symbol(), run.order.OpenLeverage())
	if prepareCall.Failure != ContractOrderFailureNone {
		return run.fail(callContext, prepareCall)
	}

	state, placeCall := run.service.contractOrderProxy.PlaceLimitOrder(callContext, run.credential, entryOrder)
	if placeCall.Failure != ContractOrderFailureNone {
		return run.fail(callContext, placeCall)
	}

	return step.followPlaced(callContext, entryOrder, state)
}

// followPlaced writes the entry order down before anything else is asked of it, so a replica taking over follows it rather than looks for it.
func (step openStep) followPlaced(
	callContext context.Context, entryOrder ContractLimitOrderVo, state ContractOrderStateVo,
) (contractAutoOrderStepOutcome, error) {
	step.run.order = step.run.order.AfterEntryPlaced(entryOrder, state, step.run.service.now())
	if saveError := step.run.service.progressWriter.save(callContext, step.run.order); saveError != nil {
		return stepWaits, saveError
	}

	return followEntryStep(step).actOn(callContext, state)
}
