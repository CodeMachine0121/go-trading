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

func (u *TradingStrategyBacktestUseCase) Submit(
	executionContext context.Context, viewerID uint, submissionDto TradingStrategyBacktestSubmissionDto,
) (BacktestRunDto, error) {
	tradingStrategy, authorship, resolveError := u.resolveTradingStrategy(
		executionContext, viewerID, submissionDto.TradingStrategyID)
	if resolveError != nil {
		return BacktestRunDto{}, resolveError
	}

	runRequest := submissionDto.ToRunRequestDto(tradingStrategy)
	if validationError := u.backtestRunUseCase.ValidateRequest(
		executionContext, BacktestRunSpotTradingStrategy, runRequest); validationError != nil {
		return BacktestRunDto{}, authorship.AttributeFailure(validationError)
	}

	return u.backtestRunUseCase.Submit(executionContext, viewerID,
		BacktestRunSubmissionDto{
			Kind:              string(BacktestRunSpotTradingStrategy),
			Request:           runRequest,
			TradingStrategyID: &submissionDto.TradingStrategyID,
			SubjectName:       tradingStrategy.Strategy.Name,
		})
}

func (u *TradingStrategyBacktestUseCase) SubmitContract(
	executionContext context.Context, viewerID uint, submissionDto ContractTradingStrategyBacktestSubmissionDto,
) (BacktestRunDto, error) {
	tradingStrategy, authorship, resolveError := u.resolveTradingStrategy(
		executionContext, viewerID, submissionDto.TradingStrategyID)
	if resolveError != nil {
		return BacktestRunDto{}, resolveError
	}

	runRequest := submissionDto.ToRunRequestDto(tradingStrategy)
	if validationError := u.backtestRunUseCase.ValidateRequest(
		executionContext, BacktestRunContractTradingStrategy, runRequest); validationError != nil {
		return BacktestRunDto{}, authorship.AttributeFailure(validationError)
	}

	return u.backtestRunUseCase.Submit(executionContext, viewerID,
		BacktestRunSubmissionDto{
			Kind:              string(BacktestRunContractTradingStrategy),
			Request:           runRequest,
			TradingStrategyID: &submissionDto.TradingStrategyID,
			SubjectName:       tradingStrategy.Strategy.Name,
		})
}

func (u *TradingStrategyBacktestUseCase) Run(
	executionContext context.Context,
	viewerID uint,
	tradingStrategyID uint,
	requestDto TradingStrategyBacktestRequestDto,
) (BacktestResultDto, error) {
	tradingStrategy, authorship, resolveError := u.resolveTradingStrategy(
		executionContext, viewerID, tradingStrategyID)
	if resolveError != nil {
		return BacktestResultDto{}, resolveError
	}

	requestDto = tradingStrategy.ToSpotRequestDto(requestDto)
	requestDto.TimeAllowance = u.onDemandAllowance

	resultDto, replayError := u.backtestUseCase.RunTradingStrategy(
		executionContext, requestDto, nil)

	return resultDto, authorship.AttributeFailure(replayError)
}

// resolveTradingStrategy reads the viewer's strategy with every source's script; a strategy or script the viewer may not read fails like a missing one.
func (u *TradingStrategyBacktestUseCase) resolveTradingStrategy(
	executionContext context.Context, viewerID uint, tradingStrategyID uint,
) (ResolvedTradingStrategyDto, strategyscript.StrategyScriptAuthorshipDomain, error) {
	tradingStrategyDto, findError := u.tradingStrategyUseCase.
		Get(executionContext, viewerID, tradingStrategyID)
	if findError != nil {
		return ResolvedTradingStrategyDto{}, strategyscript.StrategyScriptAuthorshipDomain{}, findError
	}

	resolvedSources, authorship, resolveError := u.signalSourceUseCase.
		ResolveSignalSources(executionContext, viewerID, tradingStrategyDto)

	return ResolvedTradingStrategyDto{Strategy: tradingStrategyDto, SignalSources: resolvedSources}, authorship, resolveError
}
