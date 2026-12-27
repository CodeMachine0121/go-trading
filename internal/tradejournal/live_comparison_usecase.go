package tradejournal

import (
	"context"
	"errors"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// ContractTradeLiveComparisonUseCase replays a strategy over the stretches its live trades covered, so the person sees whether live results drift from the replay.
type ContractTradeLiveComparisonUseCase struct {
	contractTradeJournalUseCase *ContractTradeJournalUseCase
	tradingStrategyUseCase      *tradingstrategy.TradingStrategyUseCase
	signalSourceUseCase         *backtest.BacktestSignalSourceUseCase
	contractBacktestUseCase     *backtest.ContractBacktestUseCase
	onDemandAllowance           time.Duration
}

func NewContractTradeLiveComparisonUseCase(
	contractTradeJournalUseCase *ContractTradeJournalUseCase,
	tradingStrategyUseCase *tradingstrategy.TradingStrategyUseCase,
	signalSourceUseCase *backtest.BacktestSignalSourceUseCase,
	contractBacktestUseCase *backtest.ContractBacktestUseCase,
	onDemandAllowance time.Duration,
) *ContractTradeLiveComparisonUseCase {
	return &ContractTradeLiveComparisonUseCase{
		contractTradeJournalUseCase: contractTradeJournalUseCase,
		tradingStrategyUseCase:      tradingStrategyUseCase,
		signalSourceUseCase:         signalSourceUseCase,
		contractBacktestUseCase:     contractBacktestUseCase,
		onDemandAllowance:           onDemandAllowance,
	}
}

// CompareWithBacktest replays one symbol at a time so a slow replay never multiplies; a failed replay costs only its own row.
func (comparisonUseCase *ContractTradeLiveComparisonUseCase) CompareWithBacktest(
	executionContext context.Context, viewerID uint, tradingStrategyID uint,
) (ContractTradeLiveComparisonDto, error) {
	plan, planError := comparisonUseCase.contractTradeJournalUseCase.PlanLiveComparison(
		executionContext, viewerID, tradingStrategyID)
	if planError != nil {
		return ContractTradeLiveComparisonDto{}, planError
	}

	groups := plan.Groups
	comparisonDto := ContractTradeLiveComparisonDto{
		TradingStrategyID:              tradingStrategyID,
		NoClosedTrades:                 len(groups) == 0,
		AverageEntrySlippagePercentage: plan.AverageEntrySlippagePercentage,
		EntrySlippageTradeCount:        plan.EntrySlippageTradeCount,
	}

	tradingStrategyDto, strategyError := comparisonUseCase.tradingStrategyUseCase.GetTradingStrategy(
		executionContext, viewerID, tradingStrategyID)
	// Live trades still pointing at the strategy prove it was the person's, so a missing one was deleted.
	if errors.Is(strategyError, tradingstrategy.ErrTradingStrategyNotFound) && len(groups) > 0 {
		comparisonDto.TradingStrategyDeleted = true
		comparisonDto.Rows = NewContractTradeLiveComparisonDomain(nil, decimal.Zero).ComposeForDeletedTradingStrategy(groups)

		return comparisonDto, nil
	}
	if strategyError != nil {
		return ContractTradeLiveComparisonDto{}, strategyError
	}
	comparisonDto.TradingStrategyName = tradingStrategyDto.Name

	resolvedSources, authorship, resolveError := comparisonUseCase.signalSourceUseCase.ResolveSignalSources(
		executionContext, viewerID, tradingStrategyDto)

	attempts := make([]ContractTradeBacktestAttemptDto, 0, len(groups))
	for _, group := range groups {
		if resolveError != nil {
			attempts = append(attempts, ContractTradeBacktestAttemptDto{FailureReason: resolveError.Error()})
			continue
		}

		resultDto, replayError := comparisonUseCase.contractBacktestUseCase.RunContractTradingStrategyBacktest(
			executionContext, group.RequestFor(tradingStrategyDto, resolvedSources, comparisonUseCase.onDemandAllowance), nil)
		if replayError != nil {
			attempts = append(attempts, ContractTradeBacktestAttemptDto{
				FailureReason: authorship.AttributeFailure(replayError).Error(),
			})
			continue
		}
		attempts = append(attempts, ContractTradeBacktestAttemptDto{Result: resultDto})
	}

	comparisonDto.Rows = NewContractTradeLiveComparisonDomain(nil, decimal.Zero).Compose(groups, attempts)

	return comparisonDto, nil
}

// SpotTradeLiveComparisonUseCase replays a spot strategy over the stretches its live trades covered, so the person sees whether live results drift from the replay.
type SpotTradeLiveComparisonUseCase struct {
	spotTradeJournalUseCase *SpotTradeJournalUseCase
	tradingStrategyUseCase  *tradingstrategy.TradingStrategyUseCase
	signalSourceUseCase     *backtest.BacktestSignalSourceUseCase
	backtestUseCase         *backtest.BacktestUseCase
	onDemandAllowance       time.Duration
}

func NewSpotTradeLiveComparisonUseCase(
	spotTradeJournalUseCase *SpotTradeJournalUseCase,
	tradingStrategyUseCase *tradingstrategy.TradingStrategyUseCase,
	signalSourceUseCase *backtest.BacktestSignalSourceUseCase,
	backtestUseCase *backtest.BacktestUseCase,
	onDemandAllowance time.Duration,
) *SpotTradeLiveComparisonUseCase {
	return &SpotTradeLiveComparisonUseCase{
		spotTradeJournalUseCase: spotTradeJournalUseCase,
		tradingStrategyUseCase:  tradingStrategyUseCase,
		signalSourceUseCase:     signalSourceUseCase,
		backtestUseCase:         backtestUseCase,
		onDemandAllowance:       onDemandAllowance,
	}
}

// CompareWithBacktest replays one symbol at a time so a slow replay never multiplies; a failed replay costs only its own row.
func (comparisonUseCase *SpotTradeLiveComparisonUseCase) CompareWithBacktest(
	executionContext context.Context, viewerID uint, tradingStrategyID uint,
) (SpotTradeLiveComparisonDto, error) {
	plan, planError := comparisonUseCase.spotTradeJournalUseCase.PlanLiveComparison(
		executionContext, viewerID, tradingStrategyID)
	if planError != nil {
		return SpotTradeLiveComparisonDto{}, planError
	}

	groups := plan.Groups
	comparisonDto := SpotTradeLiveComparisonDto{
		TradingStrategyID:              tradingStrategyID,
		NoClosedTrades:                 len(groups) == 0,
		AverageEntrySlippagePercentage: plan.AverageEntrySlippagePercentage,
		EntrySlippageTradeCount:        plan.EntrySlippageTradeCount,
	}

	tradingStrategyDto, strategyError := comparisonUseCase.tradingStrategyUseCase.GetTradingStrategy(
		executionContext, viewerID, tradingStrategyID)
	// Live trades still pointing at the strategy prove it was the person's, so a missing one was deleted.
	if errors.Is(strategyError, tradingstrategy.ErrTradingStrategyNotFound) && len(groups) > 0 {
		comparisonDto.TradingStrategyDeleted = true
		comparisonDto.Rows = NewSpotTradeLiveComparisonDomain(nil).ComposeForDeletedTradingStrategy(groups)

		return comparisonDto, nil
	}
	if strategyError != nil {
		return SpotTradeLiveComparisonDto{}, strategyError
	}
	comparisonDto.TradingStrategyName = tradingStrategyDto.Name

	resolvedSources, authorship, resolveError := comparisonUseCase.signalSourceUseCase.ResolveSignalSources(
		executionContext, viewerID, tradingStrategyDto)

	attempts := make([]SpotTradeBacktestAttemptDto, 0, len(groups))
	for _, group := range groups {
		if resolveError != nil {
			attempts = append(attempts, SpotTradeBacktestAttemptDto{FailureReason: resolveError.Error()})
			continue
		}

		resultDto, replayError := comparisonUseCase.backtestUseCase.RunTradingStrategyBacktest(
			executionContext, group.RequestFor(tradingStrategyDto, resolvedSources, comparisonUseCase.onDemandAllowance), nil)
		if replayError != nil {
			attempts = append(attempts, SpotTradeBacktestAttemptDto{
				FailureReason: authorship.AttributeFailure(replayError).Error(),
			})
			continue
		}
		attempts = append(attempts, SpotTradeBacktestAttemptDto{Result: resultDto})
	}

	comparisonDto.Rows = NewSpotTradeLiveComparisonDomain(nil).Compose(groups, attempts)

	return comparisonDto, nil
}
