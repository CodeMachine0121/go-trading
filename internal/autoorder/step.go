package autoorder

import "context"

// IContractAutoOrderStep is one step of carrying an order out, one type for each ContractAutoOrderStepVo.
type IContractAutoOrderStep interface {
	// take performs the step for the run it belongs to and writes down what came of it; an error leaves the order for its claim to run out.
	take(callContext context.Context) (contractAutoOrderStepOutcome, error)
}

// contractAutoOrderStepOutcome is what one step leaves the order to do next: take the next step, wait for a retry, or nothing, since it is settled.
type contractAutoOrderStepOutcome int

const (
	stepContinues contractAutoOrderStepOutcome = iota
	stepWaits
	stepSettled
)
