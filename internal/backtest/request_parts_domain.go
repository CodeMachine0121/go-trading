package backtest

import (
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// BacktestRequestPartsDomain is a request opened by the kind of its run, so what every kind has can be read and varied without telling the kinds apart. It holds its own copy, carrying only that kind's request, and every variation is another copy, so nothing the caller could see changes.
type BacktestRequestPartsDomain struct {
	kind    BacktestRunKindVo
	request BacktestRunRequestDto
	// The pointers below lead into request's own copy.
	startTime           *time.Time
	endTime             *time.Time
	validationStartTime *time.Time
	numbers             map[ParameterSweepFieldVo]*decimal.Decimal
	// parameters and parameterValues are nil for a trading strategy, whose signalSources carry theirs.
	parameters      []strategyscript.StrategyScriptParameterWriteDto
	parameterValues *[]strategyscript.StrategyScriptParameterValueDto
	signalSources   *[]ResolvedSignalSourceDto
}

// NewBacktestRequestPartsDomain returns false when the request carries nothing of that kind.
func NewBacktestRequestPartsDomain(
	kind BacktestRunKindVo, request BacktestRunRequestDto,
) (BacktestRequestPartsDomain, bool) {
	parts := BacktestRequestPartsDomain{kind: kind, request: BacktestRunRequestDto{
		ParameterSweep: request.ParameterSweep, Portfolio: request.Portfolio, WalkForwardValidation: request.WalkForwardValidation,
	}}
	switch {
	case kind == BacktestRunSpotScript && request.SpotScript != nil:
		opened := *request.SpotScript
		parts.request.SpotScript = &opened
		parts.startTime, parts.endTime, parts.validationStartTime = &opened.StartTime, &opened.EndTime, &opened.ValidationStartTime
		parts.parameters, parts.parameterValues = opened.Parameters, &opened.ParameterValues
		parts.numbers = map[ParameterSweepFieldVo]*decimal.Decimal{
			ParameterSweepStopLossPercentage:   &opened.StopLossPercentage,
			ParameterSweepTakeProfitPercentage: &opened.TakeProfitPercentage,
			ParameterSweepEntryCostPercentage:  &opened.EntryCostPercentage,
			ParameterSweepExitCostPercentage:   &opened.ExitCostPercentage,
		}
	case kind == BacktestRunContractScript && request.ContractScript != nil:
		opened := *request.ContractScript
		parts.request.ContractScript = &opened
		parts.startTime, parts.endTime, parts.validationStartTime = &opened.StartTime, &opened.EndTime, &opened.ValidationStartTime
		parts.parameters, parts.parameterValues = opened.Parameters, &opened.ParameterValues
		parts.numbers = map[ParameterSweepFieldVo]*decimal.Decimal{
			ParameterSweepStopLossPercentage:   &opened.StopLossPercentage,
			ParameterSweepTakeProfitPercentage: &opened.TakeProfitPercentage,
			ParameterSweepEntryCostPercentage:  &opened.EntryCostPercentage,
			ParameterSweepExitCostPercentage:   &opened.ExitCostPercentage,
			ParameterSweepLeverage:             &opened.Leverage,
			ParameterSweepSlippagePercentage:   &opened.SlippagePercentage,
		}
	case kind == BacktestRunSpotTradingStrategy && request.SpotTradingStrategy != nil:
		opened := *request.SpotTradingStrategy
		parts.request.SpotTradingStrategy = &opened
		parts.startTime, parts.endTime, parts.validationStartTime = &opened.StartTime, &opened.EndTime, &opened.ValidationStartTime
		parts.signalSources = &opened.SignalSources
		parts.numbers = map[ParameterSweepFieldVo]*decimal.Decimal{
			ParameterSweepStopLossPercentage:   &opened.StopLossPercentage,
			ParameterSweepTakeProfitPercentage: &opened.TakeProfitPercentage,
			ParameterSweepEntryCostPercentage:  &opened.EntryCostPercentage,
			ParameterSweepExitCostPercentage:   &opened.ExitCostPercentage,
		}
	case kind == BacktestRunContractTradingStrategy && request.ContractTradingStrategy != nil:
		opened := *request.ContractTradingStrategy
		parts.request.ContractTradingStrategy = &opened
		parts.startTime, parts.endTime, parts.validationStartTime = &opened.StartTime, &opened.EndTime, &opened.ValidationStartTime
		parts.signalSources = &opened.SignalSources
		parts.numbers = map[ParameterSweepFieldVo]*decimal.Decimal{
			ParameterSweepStopLossPercentage:   &opened.StopLossPercentage,
			ParameterSweepTakeProfitPercentage: &opened.TakeProfitPercentage,
			ParameterSweepEntryCostPercentage:  &opened.EntryCostPercentage,
			ParameterSweepExitCostPercentage:   &opened.ExitCostPercentage,
			ParameterSweepLeverage:             &opened.Leverage,
			ParameterSweepSlippagePercentage:   &opened.SlippagePercentage,
		}
	default:
		return BacktestRequestPartsDomain{}, false
	}

	return parts, true
}

func (partsDomain BacktestRequestPartsDomain) StartTime() time.Time {
	return *partsDomain.startTime
}

func (partsDomain BacktestRequestPartsDomain) EndTime() time.Time {
	return *partsDomain.endTime
}

// ValidationStartTime is zero when the replay is not split.
func (partsDomain BacktestRequestPartsDomain) ValidationStartTime() time.Time {
	return *partsDomain.validationStartTime
}

// IsSweepable is false for a number this kind of replay does not take, such as a spot replay's leverage.
func (partsDomain BacktestRequestPartsDomain) IsSweepable(field ParameterSweepFieldVo) bool {
	_, takesNumber := partsDomain.numbers[field]

	return takesNumber || field == ParameterSweepStrategyScriptParameter
}

// ReplaysTradingStrategy tells a request whose parameters belong to its signal sources from one with a single script's.
func (partsDomain BacktestRequestPartsDomain) ReplaysTradingStrategy() bool {
	return partsDomain.signalSources != nil
}

// DeclaredParameters are the replayed script's.
func (partsDomain BacktestRequestPartsDomain) DeclaredParameters() []strategyscript.StrategyScriptParameterWriteDto {
	return partsDomain.parameters
}

// DeclaredParametersOf returns false when no signal source carries the label.
func (partsDomain BacktestRequestPartsDomain) DeclaredParametersOf(
	signalSourceLabel string,
) ([]strategyscript.StrategyScriptParameterWriteDto, bool) {
	for _, source := range *partsDomain.signalSources {
		if strings.TrimSpace(source.Label) == signalSourceLabel {
			return source.Parameters, true
		}
	}

	return nil, false
}

// WithinStretch replays only startTime to endTime, unsplit.
func (partsDomain BacktestRequestPartsDomain) WithinStretch(
	startTime time.Time, endTime time.Time,
) BacktestRunRequestDto {
	stretched, _ := NewBacktestRequestPartsDomain(partsDomain.kind, partsDomain.request)
	*stretched.startTime, *stretched.endTime, *stretched.validationStartTime = startTime, endTime, time.Time{}

	return stretched.request
}

func (partsDomain BacktestRequestPartsDomain) WithNumber(
	field ParameterSweepFieldVo, value decimal.Decimal,
) BacktestRunRequestDto {
	varied, _ := NewBacktestRequestPartsDomain(partsDomain.kind, partsDomain.request)
	*varied.numbers[field] = value

	return varied.request
}

// WithParameterValue overrides the parameter's value, adding it when the request left it at its default; with a signal source's label it varies only that source's.
func (partsDomain BacktestRequestPartsDomain) WithParameterValue(
	signalSourceLabel string, parameterName string, value decimal.Decimal,
) BacktestRunRequestDto {
	varied, _ := NewBacktestRequestPartsDomain(partsDomain.kind, partsDomain.request)
	variedValues := []*[]strategyscript.StrategyScriptParameterValueDto{varied.parameterValues}
	if varied.signalSources != nil {
		*varied.signalSources = slices.Clone(*varied.signalSources)
		variedValues = nil
		for sourceIndex, source := range *varied.signalSources {
			if strings.TrimSpace(source.Label) == signalSourceLabel {
				variedValues = append(variedValues, &(*varied.signalSources)[sourceIndex].ParameterValues)
			}
		}
	}

	variedValue := strategyscript.StrategyScriptParameterValueDto{Name: parameterName, Value: value.InexactFloat64()}
	for _, parameterValues := range variedValues {
		*parameterValues = slices.Clone(*parameterValues)
		valueIndex := slices.IndexFunc(*parameterValues, func(parameterValue strategyscript.StrategyScriptParameterValueDto) bool {
			return strings.TrimSpace(parameterValue.Name) == parameterName
		})
		if valueIndex < 0 {
			*parameterValues = append(*parameterValues, variedValue)

			continue
		}
		(*parameterValues)[valueIndex].Value = variedValue.Value
	}

	return varied.request
}
