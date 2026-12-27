package symbolscreening

import (
	"context"
	"errors"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// symbolScreening replays one run's script over symbols, all over the same period and with the same margin ladders. Every
// error it answers means the run itself stopped; what goes wrong with one symbol is told in that symbol's outcome.
type symbolScreening struct {
	marketDataUseCase       *SymbolScreeningMarketDataUseCase
	contractBacktestService *backtest.ContractBacktestService
	snapshot                SymbolScreeningSnapshotDto
	period                  SymbolScreeningPeriodDomain
	marginTiersBySymbol     map[string][]contractmarketdata.ContractMaintenanceMarginTierVo
}

// judge takes a candidate through the gates in order, and hands back the trades of one that was replayed.
func (screening symbolScreening) judge(
	screeningContext context.Context, candidate SymbolScreeningCandidateDomain,
) (SymbolScreeningCandidateDomain, []position.ContractClosedTradeDto, error) {
	symbol := candidate.Symbol()
	marketData, prepareError := screening.marketDataUseCase.Prepare(
		screeningContext, symbol, screening.period, screening.marginTiersBySymbol[symbol])
	if stopped := screening.stopCause(screeningContext); stopped != nil {
		return candidate, nil, stopped
	}
	if prepareError != nil {
		return candidate.Unfinished(prepareError.Error(), SymbolScreeningFindingsDto{}), nil, nil
	}

	passed, reason, findings := NewSymbolScreeningBasicConditionDomain(
		marketData, screening.period, screening.snapshot.MinimumAverageDailyQuoteVolume).Judge()
	if !passed {
		return candidate.Rejected(SymbolScreeningStageBasicCondition, reason, findings), nil, nil
	}

	results, replayError := screening.replay(screeningContext, marketData)
	if stopped := screening.stopCause(screeningContext); stopped != nil {
		return candidate, nil, stopped
	}
	if replayError != nil {
		return candidate.Unfinished(replayError.Error(), findings), nil, nil
	}

	closedTrades := screening.period.ClosedTradesOf(results)
	passed, reason, findings = NewSymbolScreeningPortabilityDomain(
		screening.period.Segments(), results, screening.snapshot.MinimumTradeCount).Judge(findings)
	if !passed {
		return candidate.Rejected(SymbolScreeningStagePortability, reason, findings), closedTrades, nil
	}

	return candidate.Passed(findings), closedTrades, nil
}

// baseline replays the symbols passed candidates are compared with, up to the first one that cannot be replayed.
func (screening symbolScreening) baseline(screeningContext context.Context) (SymbolScreeningBaselineDomain, error) {
	baseline := NewSymbolScreeningBaselineDomain(screening.period)
	for _, symbol := range screening.snapshot.BaselineSymbols {
		marketData, replayError := screening.marketDataUseCase.Prepare(
			screeningContext, symbol, screening.period, screening.marginTiersBySymbol[symbol])
		results := []backtest.ContractBacktestResultDto{}
		switch {
		case replayError != nil:
		case !marketData.IsTrading():
			replayError = ErrSymbolScreeningSymbolNotTrading
		default:
			results, replayError = screening.replay(screeningContext, marketData)
		}
		if stopped := screening.stopCause(screeningContext); stopped != nil {
			return baseline, stopped
		}
		if replayError != nil {
			return baseline.Unavailable(symbol, replayError), nil
		}
		baseline = baseline.Including(results)
	}

	return baseline, nil
}

// replay runs every segment of the period, and answers nothing when one of them fails.
func (screening symbolScreening) replay(
	screeningContext context.Context, marketData SymbolScreeningMarketDataDomain,
) ([]backtest.ContractBacktestResultDto, error) {
	results := []backtest.ContractBacktestResultDto{}
	for _, request := range screening.period.ReplayRequests(marketData.Symbol()) {
		result, replayError := screening.contractBacktestService.RunContractBacktestOn(
			screeningContext, request, marketData.ReplayInput(), nil)
		if replayError != nil {
			return nil, replayError
		}
		results = append(results, result)
	}

	return results, nil
}

// stopCause is nil while the run may go on. Whatever failed once it is not, failed because of the stop.
func (screening symbolScreening) stopCause(screeningContext context.Context) error {
	if screeningContext.Err() == nil {
		return nil
	}
	if cause := context.Cause(screeningContext); errors.Is(cause, backtest.ErrBacktestTimeAllowanceSpent) {
		return cause
	}

	return errSymbolScreeningRunEndedElsewhere
}
