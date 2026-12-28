package autoorder

import "context"

// followEntryStep asks the venue how the entry order stands and acts on it.
type followEntryStep struct {
	run *orderRun
}

func (f followEntryStep) take(ctx context.Context) (contractAutoOrderStepOutcome, error) {
	run := f.run
	now := run.useCase.now()
	if run.unsealable {
		return run.settle(ctx, run.order.SettledUnsealable(now))
	}
	if !run.hasCredential {
		return run.settle(ctx, run.order.SettledWithoutKey(now))
	}

	state, findCall := run.useCase.contractOrderProxy.FindOrder(
		ctx, run.credential, run.order.Symbol(), run.order.OpenClientOrderID())
	if findCall.Failure != ContractOrderFailureNone {
		return run.fail(ctx, findCall)
	}

	return f.actOn(ctx, state)
}

// actOn resolves an entry order that will execute no more; a working one either waits for the next look or, once it must come down, is cancelled and resolved by what it filled.
// A cancel the venue cannot place means the order is no longer open, so it is looked up again; a cancel with no clear answer waits and is tried again.
func (f followEntryStep) actOn(
	ctx context.Context, state ContractOrderStateVo,
) (contractAutoOrderStepOutcome, error) {
	run := f.run
	if state.Progress != ContractOrderWorking {
		return f.resolve(ctx, state)
	}

	now := run.useCase.now()
	laterOrderQueued, laterError := run.useCase.contractAutoOrderRepository.ExistsUnsettledAfter(
		ctx, run.order.StrategyBotID(), run.order.Symbol(), run.order.ID())
	if laterError != nil {
		return stepWaits, laterError
	}
	if !run.order.ShouldWithdrawEntryAt(now, laterOrderQueued, run.bot.IsRunning, run.bot.AutoOrderEnabled) {
		return stepWaits, run.useCase.progressWriter.save(ctx, run.order.AwaitingEntry(state, now))
	}

	cancelledState, cancelCall := run.useCase.contractOrderProxy.CancelOrder(
		ctx, run.credential, run.order.Symbol(), run.order.OpenClientOrderID())
	if cancelCall.Failure == ContractOrderFailureNotFound {
		cancelledState, cancelCall = run.useCase.contractOrderProxy.FindOrder(
			ctx, run.credential, run.order.Symbol(), run.order.OpenClientOrderID())
	}
	if cancelCall.Failure != ContractOrderFailureNone {
		return run.fail(ctx, cancelCall)
	}
	if cancelledState.Progress == ContractOrderWorking {
		return stepWaits, run.useCase.progressWriter.save(ctx, run.order.AwaitingEntry(cancelledState, now))
	}

	return f.resolve(ctx, cancelledState)
}

// resolve records what an entry order that will execute no more filled as the bot's position, or settles the order as unfilled.
func (f followEntryStep) resolve(
	ctx context.Context, state ContractOrderStateVo,
) (contractAutoOrderStepOutcome, error) {
	run := f.run
	resolvedOrder, resolvedPosition, settled := run.order.ResolveEntry(run.position, state, run.tickSize, run.useCase.now())
	if settled {
		return run.settle(ctx, resolvedOrder)
	}

	return run.record(ctx, resolvedOrder, resolvedPosition)
}
