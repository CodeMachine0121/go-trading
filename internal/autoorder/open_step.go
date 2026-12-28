package autoorder

import "context"

// openStep sets the contract to isolated margin at the bot's leverage and places the entry order, unless the venue already has it under this order's id; either way the entry is then followed.
type openStep struct {
	run *orderRun
}

func (o openStep) take(ctx context.Context) (contractAutoOrderStepOutcome, error) {
	run := o.run
	entryOrder, hasTickSize := run.order.EntryOrder(run.tickSize)

	if run.hasCredential && hasTickSize {
		state, findCall := run.useCase.contractOrderProxy.FindOrder(
			ctx, run.credential, run.order.Symbol(), run.order.OpenClientOrderID())
		if findCall.Failure == ContractOrderFailureNone {
			return o.followPlaced(ctx, entryOrder, state)
		}
		if findCall.Failure != ContractOrderFailureNotFound {
			return run.fail(ctx, findCall)
		}
	}

	if outcome, refuseError := run.refuseToSend(ctx); outcome != stepContinues || refuseError != nil {
		return outcome, refuseError
	}
	if !hasTickSize {
		return run.settle(ctx, run.order.SettledWithoutTickSize(run.useCase.now()))
	}

	prepareCall := run.useCase.contractOrderProxy.PrepareIsolatedLeverage(
		ctx, run.credential, run.order.Symbol(), run.order.OpenLeverage())
	if prepareCall.Failure != ContractOrderFailureNone {
		return run.fail(ctx, prepareCall)
	}

	state, placeCall := run.useCase.contractOrderProxy.PlaceLimitOrder(ctx, run.credential, entryOrder)
	if placeCall.Failure != ContractOrderFailureNone {
		return run.fail(ctx, placeCall)
	}

	return o.followPlaced(ctx, entryOrder, state)
}

// followPlaced writes the entry order down before anything else is asked of it, so a replica taking over follows it rather than looks for it.
func (o openStep) followPlaced(
	ctx context.Context, entryOrder ContractLimitOrderVo, state ContractOrderStateVo,
) (contractAutoOrderStepOutcome, error) {
	o.run.order = o.run.order.AfterEntryPlaced(entryOrder, state, o.run.useCase.now())
	if saveError := o.run.useCase.progressWriter.save(ctx, o.run.order); saveError != nil {
		return stepWaits, saveError
	}

	return followEntryStep(o).actOn(ctx, state)
}
