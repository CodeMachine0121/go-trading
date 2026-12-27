package backtest

import (
	"fmt"
)

// ParameterSweepTrialDomain is one cell that will run, judged before the sweep is accepted.
type ParameterSweepTrialDomain struct {
	request BacktestRunRequestDto
	// description says which value or combination is refused when the cell is.
	description string
}

func NewParameterSweepTrialDomain(request BacktestRunRequestDto, description string) ParameterSweepTrialDomain {
	return ParameterSweepTrialDomain{request: request, description: description}
}

func (trialDomain ParameterSweepTrialDomain) Request() BacktestRunRequestDto {
	return trialDomain.request
}

func (trialDomain ParameterSweepTrialDomain) RefusedFor(refusal error) error {
	return fmt.Errorf("%w: %s——%w", ErrParameterSweepInvalid, trialDomain.description, refusal)
}
