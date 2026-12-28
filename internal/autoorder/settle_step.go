package autoorder

import "context"

// settleStep ends an order that did all it set out to do, or that has nothing it could do.
type settleStep struct {
	run *orderRun
}

func (s settleStep) take(callContext context.Context) (contractAutoOrderStepOutcome, error) {
	return s.run.settle(callContext, s.run.order.Settled(s.run.position, s.run.useCase.now()))
}
