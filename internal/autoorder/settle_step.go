package autoorder

import "context"

// settleStep ends an order that did all it set out to do, or that has nothing it could do.
type settleStep struct {
	run *orderRun
}

func (step settleStep) take(callContext context.Context) (contractAutoOrderStepOutcome, error) {
	return step.run.settle(callContext, step.run.order.Settled(step.run.position, step.run.useCase.now()))
}
