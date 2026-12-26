package application

import (
	"context"
	"errors"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// SpotTradeLiveComparisonApplication replays a spot strategy over the stretches its live trades covered, so the person sees whether live results drift from the replay.
type SpotTradeLiveComparisonApplication struct {
	spotTradeJournalService *service.SpotTradeJournalService
	tradingStrategyService  *tradingstrategy.TradingStrategyService
	signalSourceService     *backtest.BacktestSignalSourceService
	backtestService         *backtest.BacktestService
	onDemandAllowance       time.Duration
}

func NewSpotTradeLiveComparisonApplication(
	spotTradeJournalService *service.SpotTradeJournalService,
	tradingStrategyService *tradingstrategy.TradingStrategyService,
	signalSourceService *backtest.BacktestSignalSourceService,
	backtestService *backtest.BacktestService,
	onDemandAllowance time.Duration,
) *SpotTradeLiveComparisonApplication {
	return &SpotTradeLiveComparisonApplication{
		spotTradeJournalService: spotTradeJournalService,
		tradingStrategyService:  tradingStrategyService,
		signalSourceService:     signalSourceService,
		backtestService:         backtestService,
		onDemandAllowance:       onDemandAllowance,
	}
}

// CompareWithBacktest replays one symbol at a time so a slow replay never multiplies; a failed replay costs only its own row.
func (comparisonApplication *SpotTradeLiveComparisonApplication) CompareWithBacktest(
	executionContext context.Context, viewerID uint, tradingStrategyID uint,
) (tradejournal.SpotTradeLiveComparisonDto, error) {
	plan, planError := comparisonApplication.spotTradeJournalService.PlanLiveComparison(
		executionContext, viewerID, tradingStrategyID)
	if planError != nil {
		return tradejournal.SpotTradeLiveComparisonDto{}, planError
	}

	groups := plan.Groups
	comparisonDto := tradejournal.SpotTradeLiveComparisonDto{
		TradingStrategyID:              tradingStrategyID,
		NoClosedTrades:                 len(groups) == 0,
		AverageEntrySlippagePercentage: plan.AverageEntrySlippagePercentage,
		EntrySlippageTradeCount:        plan.EntrySlippageTradeCount,
	}

	tradingStrategyDto, strategyError := comparisonApplication.tradingStrategyService.GetTradingStrategy(
		executionContext, viewerID, tradingStrategyID)
	// Live trades still pointing at the strategy prove it was the person's, so a missing one was deleted.
	if errors.Is(strategyError, tradingstrategy.ErrTradingStrategyNotFound) && len(groups) > 0 {
		comparisonDto.TradingStrategyDeleted = true
		comparisonDto.Rows = comparisonApplication.spotTradeJournalService.
			ComposeLiveComparisonForDeletedTradingStrategy(groups)

		return comparisonDto, nil
	}
	if strategyError != nil {
		return tradejournal.SpotTradeLiveComparisonDto{}, strategyError
	}
	comparisonDto.TradingStrategyName = tradingStrategyDto.Name

	resolvedSources, authorship, resolveError := comparisonApplication.signalSourceService.ResolveSignalSources(
		executionContext, viewerID, tradingStrategyDto)

	attempts := make([]tradejournal.SpotTradeBacktestAttemptDto, 0, len(groups))
	for _, group := range groups {
		if resolveError != nil {
			attempts = append(attempts, tradejournal.SpotTradeBacktestAttemptDto{FailureReason: resolveError.Error()})
			continue
		}

		requestDto := group.BacktestRequest
		requestDto.SignalSources = resolvedSources
		requestDto.BuyCondition = tradingStrategyDto.BuyCondition
		requestDto.SellCondition = tradingStrategyDto.SellCondition
		requestDto.TradingStrategyMarketDataKind = tradingStrategyDto.MarketDataKind
		requestDto.TimeAllowance = comparisonApplication.onDemandAllowance

		resultDto, replayError := comparisonApplication.backtestService.RunTradingStrategyBacktest(
			executionContext, requestDto, nil)
		if replayError != nil {
			attempts = append(attempts, tradejournal.SpotTradeBacktestAttemptDto{
				FailureReason: authorship.AttributeFailure(replayError).Error(),
			})
			continue
		}
		attempts = append(attempts, tradejournal.SpotTradeBacktestAttemptDto{Result: resultDto})
	}

	comparisonDto.Rows = comparisonApplication.spotTradeJournalService.ComposeLiveComparison(groups, attempts)

	return comparisonDto, nil
}
