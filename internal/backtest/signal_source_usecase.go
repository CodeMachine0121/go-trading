package backtest

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// BacktestSignalSourceService turns the signal sources of a trading strategy into what a replay of it runs.
type BacktestSignalSourceService struct {
	strategyScriptAccessUseCase *strategyscript.StrategyScriptAccessUseCase
}

func NewBacktestSignalSourceService(strategyScriptAccessUseCase *strategyscript.StrategyScriptAccessUseCase) *BacktestSignalSourceService {
	return &BacktestSignalSourceService{strategyScriptAccessUseCase: strategyScriptAccessUseCase}
}

// ResolveSignalSources fetches each source's script and re-checks access, since a script can be
// deleted or withdrawn after the strategy was saved; it also says whose words a failed replay can carry.
func (signalSourceService *BacktestSignalSourceService) ResolveSignalSources(
	executionContext context.Context, viewerID uint, tradingStrategyDto tradingstrategy.TradingStrategyDto,
) ([]ResolvedSignalSourceDto, strategyscript.StrategyScriptAuthorshipDomain, error) {
	resolvedSources := make([]ResolvedSignalSourceDto, 0, len(tradingStrategyDto.SignalSources))
	runnableStrategyScripts := make([]strategyscript.RunnableStrategyScriptDto, 0, len(tradingStrategyDto.SignalSources))

	for _, signalSource := range tradingStrategyDto.SignalSources {
		runnableStrategyScript, resolveError := signalSourceService.strategyScriptAccessUseCase.ResolveOwnedCalculationScript(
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
