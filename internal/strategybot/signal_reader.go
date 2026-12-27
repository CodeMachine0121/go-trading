package strategybot

import (
	"context"
	"sync"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// strategyBotObservationWindowLength is one minute because that is the shortest window
// holding exactly one slot at every coarseness, so a round reads only the newest finished candle.
const strategyBotObservationWindowLength = time.Minute

// signalReader asks a round's signal sources what they say about one symbol.
type signalReader struct {
	spotIndicatorCalculationUseCase     *indicator.SpotIndicatorCalculationUseCase
	contractIndicatorCalculationUseCase *indicator.ContractIndicatorCalculationUseCase
	now                                 func() time.Time
	// orderFlowPreparationAllowance bounds gathering footprints within a round, so a slow first gather skips the round instead of overrunning it.
	orderFlowPreparationAllowance time.Duration
}

// read asks every source at the same time and answers in the sources' order. It fails with the first source's failure, since a
// condition read against partial signals would quietly come out false.
func (reader signalReader) read(
	executionContext context.Context, round StrategyBotWatchedSymbolRoundDomain, rules StrategyBotRulesDto,
) ([]StrategyBotSourceSignalDto, error) {
	endTime := reader.now()

	// A contract bot's sources are contract scripts (enforced on save), so they are fed contract bars.
	calculateSignal := reader.spotIndicatorCalculationUseCase.CalculateIndicator
	if round.IsOnContract() {
		calculateSignal = reader.contractIndicatorCalculationUseCase.CalculateContractIndicator
	}

	sourceSignals := make([]StrategyBotSourceSignalDto, len(rules.TradingStrategy.SignalSources))
	sourceErrors := make([]error, len(rules.TradingStrategy.SignalSources))
	waitGroup := sync.WaitGroup{}
	for index, signalSource := range rules.TradingStrategy.SignalSources {
		waitGroup.Go(func() {
			result, calculateError := calculateSignal(executionContext, indicator.IndicatorCalculationRequestDto{
				Symbol:              round.Symbol(),
				StartTime:           endTime.Add(-strategyBotObservationWindowLength),
				EndTime:             endTime,
				Script:              rules.Scripts[index].Script,
				AggregationInterval: signalSource.AggregationInterval,
				// Forced to signal (restating the save-time rule) so a script whose body
				// disagrees with its declaration fails here instead of yielding an untradeable number.
				ResultType:      string(strategyscript.IndicatorResultTypeSignal),
				Parameters:      rules.Scripts[index].Parameters,
				ParameterValues: signalSource.ParameterValues,
				// Only contract scripts may declare order flow, so a spot calculation never reads it.
				OrderFlowPreparationAllowance: reader.orderFlowPreparationAllowance,
			})
			sourceErrors[index] = calculateError
			sourceSignals[index] = StrategyBotSourceSignalDto{
				Label: signalSource.Label, AggregationInterval: signalSource.AggregationInterval, Signal: result.Signal,
			}
		})
	}
	waitGroup.Wait()

	for _, sourceError := range sourceErrors {
		if sourceError != nil {
			return nil, sourceError
		}
	}

	return sourceSignals, nil
}
