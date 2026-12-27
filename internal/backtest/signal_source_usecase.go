package backtest

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// BacktestSignalSourceUseCase turns the signal sources of a trading strategy into what a replay of it runs.
type BacktestSignalSourceUseCase struct {
	strategyScriptAccessUseCase *strategyscript.StrategyScriptAccessUseCase
}

func NewBacktestSignalSourceUseCase(strategyScriptAccessUseCase *strategyscript.StrategyScriptAccessUseCase) *BacktestSignalSourceUseCase {
	return &BacktestSignalSourceUseCase{strategyScriptAccessUseCase: strategyScriptAccessUseCase}
}

// ResolveSignalSources fetches each source's script and re-checks access, since a script can be
// deleted or withdrawn after the strategy was saved; it also says whose words a failed replay can carry.
func (signalSourceUseCase *BacktestSignalSourceUseCase) ResolveSignalSources(
	executionContext context.Context, viewerID uint, tradingStrategyDto tradingstrategy.TradingStrategyDto,
) ([]ResolvedSignalSourceDto, strategyscript.StrategyScriptAuthorshipDomain, error) {
	resolvedSources := make([]ResolvedSignalSourceDto, 0, len(tradingStrategyDto.SignalSources))
	runnableStrategyScripts := make([]strategyscript.RunnableStrategyScriptDto, 0, len(tradingStrategyDto.SignalSources))

	for _, signalSource := range tradingStrategyDto.SignalSources {
		runnableStrategyScript, resolveError := signalSourceUseCase.strategyScriptAccessUseCase.ResolveOwnedCalculationScript(
			executionContext, viewerID, signalSource.StrategyScriptID)
		if resolveError != nil {
			return nil, strategyscript.StrategyScriptAuthorshipDomain{}, resolveError
		}

		runnableStrategyScripts = append(runnableStrategyScripts, runnableStrategyScript)
		resolvedSources = append(resolvedSources, ResolvedSignalSourceDto{
			Label:               signalSource.Label,
			AggregationInterval: signalSource.AggregationInterval,
			Script:              runnableStrategyScript.Script,
			MarketDataKind:      runnableStrategyScript.MarketDataKind,
			Parameters:          runnableStrategyScript.Parameters,
			ParameterValues:     signalSource.ParameterValues,
		})
	}

	return resolvedSources, strategyscript.NewStrategyScriptAuthorshipDomain(runnableStrategyScripts), nil
}
