package indicator

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

type IndicatorCalculationRequestDto struct {
	Symbol string
	// StartTime begins the stretch; the value count depends on the symbol's open trading
	// hours, not just span divided by interval.
	StartTime time.Time
	Script    string
	// AggregationInterval is raw caller input; the domain parses it, including the empty case.
	AggregationInterval string
	// ResultType is raw caller input; the domain parses it, including the empty case.
	ResultType string
	// EndTime is also the moment computed up to; zero means now.
	EndTime time.Time
	// Parameters travel with the run because the script may never have been saved.
	Parameters []strategyscript.StrategyScriptParameterWriteDto
	// ParameterValues override declared defaults; omitted ones keep their declared value.
	ParameterValues []strategyscript.StrategyScriptParameterValueDto
	// OrderFlowPreparationAllowance bounds gathering order flow for a contract script; zero means no bound. Only bot rounds set it, since they would rather skip a round than run late.
	OrderFlowPreparationAllowance time.Duration
}
