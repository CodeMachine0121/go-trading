package autoorder

import "context"

// followEntryStep asks the venue how the entry order stands and acts on it.
type followEntryStep struct {
	run *orderRun
}

func (step followEntryStep) take(callContext context.Context) (contractAutoOrderStepOutcome, error) {
	run := step.run
	now := run.service.now()
	if run.unsealable {
		return run.settle(callContext, run.order.SettledUnsealable(now))
	}
	if !run.hasCredential {
		return run.settle(callContext, run.order.SettledWithoutKey(now))
	}

	state, findCall := run.service.contractOrderProxy.FindOrder(
		callContext, run.credential, run.order.Symbol(), run.order.OpenClientOrderID())
	if findCall.Failure != ContractOrderFailureNone {
		return run.fail(callContext, findCall)
	}

	return step.actOn(callContext, state)
}

// actOn resolves an entry order that will execute no more; a working one either waits for the next look or, once it must come down, is cancelled and resolved by what it filled.
// A cancel the venue cannot place means the order is no longer open, so it is looked up again; a cancel with no clear answer waits and is tried again.
func (step followEntryStep) actOn(
	callContext context.Context, state ContractOrderStateVo,
) (contractAutoOrderStepOutcome, error) {
	run := step.run
	if state.Progress != ContractOrderWorking {
		return step.resolve(callContext, state)
	}

	now := run.service.now()
	laterOrderQueued, laterError := run.service.contractAutoOrderRepository.ExistsUnsettledAfter(
		callContext, run.order.StrategyBotID(), run.order.Symbol(), run.order.ID())
	if laterError != nil {
		return stepWaits, laterError
	}
	if !run.order.ShouldWithdrawEntryAt(now, laterOrderQueued, run.bot.IsRunning, run.bot.AutoOrderEnabled) {
		return stepWaits, run.service.progressWriter.save(callContext, run.order.AwaitingEntry(state, now))
	}

	cancelledState, cancelCall := run.service.contractOrderProxy.CancelOrder(
		callContext, run.credential, run.order.Symbol(), run.order.OpenClientOrderID())
	if cancelCall.Failure == ContractOrderFailureNotFound {
		cancelledState, cancelCall = run.service.contractOrderProxy.FindOrder(
			callContext, run.credential, run.order.Symbol(), run.order.OpenClientOrderID())
	}
	if cancelCall.Failure != ContractOrderFailureNone {
		return run.fail(callContext, cancelCall)
	}
	if cancelledState.Progress == ContractOrderWorking {
		return stepWaits, run.service.progressWriter.save(callContext, run.order.AwaitingEntry(cancelledState, now))
	}

	return step.resolve(callContext, cancelledState)
}

// resolve records what an entry order that will execute no more filled as the bot's position, or settles the order as unfilled.
func (step followEntryStep) resolve(
	callContext context.Context, state ContractOrderStateVo,
) (contractAutoOrderStepOutcome, error) {
	run := step.run
	resolvedOrder, resolvedPosition, settled := run.order.ResolveEntry(run.position, state, run.tickSize, run.service.now())
	if settled {
		return run.settle(callContext, resolvedOrder)
	}

	return run.record(callContext, resolvedOrder, resolvedPosition)
}
