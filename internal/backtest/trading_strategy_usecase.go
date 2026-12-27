package backtest

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// TradingStrategyBacktestUseCase joins the trading strategy and backtest
// services to replay a strategy over past market data.
type TradingStrategyBacktestUseCase struct {
	tradingStrategyUseCase *tradingstrategy.TradingStrategyUseCase
	signalSourceUseCase    *BacktestSignalSourceUseCase
	backtestUseCase        *BacktestUseCase
	backtestRunUseCase     *BacktestRunUseCase
	onDemandAllowance      time.Duration
}

func NewTradingStrategyBacktestUseCase(
	tradingStrategyUseCase *tradingstrategy.TradingStrategyUseCase,
	signalSourceUseCase *BacktestSignalSourceUseCase,
	backtestUseCase *BacktestUseCase,
	backtestRunUseCase *BacktestRunUseCase,
	onDemandAllowance time.Duration,
) *TradingStrategyBacktestUseCase {
	return &TradingStrategyBacktestUseCase{
		tradingStrategyUseCase: tradingStrategyUseCase,
		signalSourceUseCase:    signalSourceUseCase,
		backtestUseCase:        backtestUseCase,
		backtestRunUseCase:     backtestRunUseCase,
		onDemandAllowance:      onDemandAllowance,
	}
}

func (tradingStrategyBacktestUseCase *TradingStrategyBacktestUseCase) SubmitTradingStrategyBacktest(
	executionContext context.Context, viewerID uint, submissionDto TradingStrategyBacktestSubmissionDto,
) (BacktestRunDto, error) {
	tradingStrategy, authorship, resolveError := tradingStrategyBacktestUseCase.resolveTradingStrategy(
		executionContext, viewerID, submissionDto.TradingStrategyID)
	if resolveError != nil {
		return BacktestRunDto{}, resolveError
	}

	runRequest := submissionDto.ToRunRequestDto(tradingStrategy)
	if validationError := tradingStrategyBacktestUseCase.backtestRunUseCase.ValidateRequest(
		executionContext, BacktestRunSpotTradingStrategy, runRequest); validationError != nil {
		return BacktestRunDto{}, authorship.AttributeFailure(validationError)
	}

	return tradingStrategyBacktestUseCase.backtestRunUseCase.Submit(executionContext, viewerID,
		BacktestRunSubmissionDto{
			Kind:              string(BacktestRunSpotTradingStrategy),
			Request:           runRequest,
			TradingStrategyID: &submissionDto.TradingStrategyID,
			SubjectName:       tradingStrategy.Strategy.Name,
		})
}

func (tradingStrategyBacktestUseCase *TradingStrategyBacktestUseCase) SubmitContractTradingStrategyBacktest(
	executionContext context.Context, viewerID uint, submissionDto ContractTradingStrategyBacktestSubmissionDto,
) (BacktestRunDto, error) {
	tradingStrategy, authorship, resolveError := tradingStrategyBacktestUseCase.resolveTradingStrategy(
		executionContext, viewerID, submissionDto.TradingStrategyID)
	if resolveError != nil {
		return BacktestRunDto{}, resolveError
	}

	runRequest := submissionDto.ToRunRequestDto(tradingStrategy)
	if validationError := tradingStrategyBacktestUseCase.backtestRunUseCase.ValidateRequest(
		executionContext, BacktestRunContractTradingStrategy, runRequest); validationError != nil {
		return BacktestRunDto{}, authorship.AttributeFailure(validationError)
	}

	return tradingStrategyBacktestUseCase.backtestRunUseCase.Submit(executionContext, viewerID,
		BacktestRunSubmissionDto{
			Kind:              string(BacktestRunContractTradingStrategy),
			Request:           runRequest,
			TradingStrategyID: &submissionDto.TradingStrategyID,
			SubjectName:       tradingStrategy.Strategy.Name,
		})
}

func (tradingStrategyBacktestUseCase *TradingStrategyBacktestUseCase) RunTradingStrategyBacktest(
	executionContext context.Context,
	viewerID uint,
	tradingStrategyID uint,
	requestDto TradingStrategyBacktestRequestDto,
) (BacktestResultDto, error) {
	tradingStrategy, authorship, resolveError := tradingStrategyBacktestUseCase.resolveTradingStrategy(
		executionContext, viewerID, tradingStrategyID)
	if resolveError != nil {
		return BacktestResultDto{}, resolveError
	}

	requestDto = tradingStrategy.ToSpotRequestDto(requestDto)
	requestDto.TimeAllowance = tradingStrategyBacktestUseCase.onDemandAllowance

	resultDto, replayError := tradingStrategyBacktestUseCase.backtestUseCase.RunTradingStrategyBacktest(
		executionContext, requestDto, nil)

	return resultDto, authorship.AttributeFailure(replayError)
}

// resolveTradingStrategy reads the viewer's strategy with every source's script; a strategy or script the viewer may not read fails like a missing one.
func (tradingStrategyBacktestUseCase *TradingStrategyBacktestUseCase) resolveTradingStrategy(
	executionContext context.Context, viewerID uint, tradingStrategyID uint,
) (ResolvedTradingStrategyDto, strategyscript.StrategyScriptAuthorshipDomain, error) {
	tradingStrategyDto, findError := tradingStrategyBacktestUseCase.tradingStrategyUseCase.
		GetTradingStrategy(executionContext, viewerID, tradingStrategyID)
	if findError != nil {
		return ResolvedTradingStrategyDto{}, strategyscript.StrategyScriptAuthorshipDomain{}, findError
	}

	resolvedSources, authorship, resolveError := tradingStrategyBacktestUseCase.signalSourceUseCase.
		ResolveSignalSources(executionContext, viewerID, tradingStrategyDto)

	return ResolvedTradingStrategyDto{Strategy: tradingStrategyDto, SignalSources: resolvedSources}, authorship, resolveError
}
