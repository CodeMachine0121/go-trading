package backtest

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// TradingStrategyBacktestApplication joins the trading strategy and backtest
// services to replay a strategy over past market data.
type TradingStrategyBacktestApplication struct {
	tradingStrategyUseCase *tradingstrategy.TradingStrategyUseCase
	signalSourceService    *BacktestSignalSourceService
	backtestService        *BacktestService
	backtestRunService     *BacktestRunService
	onDemandAllowance      time.Duration
}

func NewTradingStrategyBacktestApplication(
	tradingStrategyUseCase *tradingstrategy.TradingStrategyUseCase,
	signalSourceService *BacktestSignalSourceService,
	backtestService *BacktestService,
	backtestRunService *BacktestRunService,
	onDemandAllowance time.Duration,
) *TradingStrategyBacktestApplication {
	return &TradingStrategyBacktestApplication{
		tradingStrategyUseCase: tradingStrategyUseCase,
		signalSourceService:    signalSourceService,
		backtestService:        backtestService,
		backtestRunService:     backtestRunService,
		onDemandAllowance:      onDemandAllowance,
	}
}

func (tradingStrategyBacktestApplication *TradingStrategyBacktestApplication) SubmitTradingStrategyBacktest(
	executionContext context.Context, viewerID uint, submissionDto TradingStrategyBacktestSubmissionDto,
) (BacktestRunDto, error) {
	tradingStrategy, authorship, resolveError := tradingStrategyBacktestApplication.resolveTradingStrategy(
		executionContext, viewerID, submissionDto.TradingStrategyID)
	if resolveError != nil {
		return BacktestRunDto{}, resolveError
	}

	runRequest := submissionDto.ToRunRequestDto(tradingStrategy)
	if validationError := tradingStrategyBacktestApplication.backtestRunService.ValidateRequest(
		executionContext, BacktestRunSpotTradingStrategy, runRequest); validationError != nil {
		return BacktestRunDto{}, authorship.AttributeFailure(validationError)
	}

	return tradingStrategyBacktestApplication.backtestRunService.Submit(executionContext, viewerID,
		BacktestRunSubmissionDto{
			Kind:              string(BacktestRunSpotTradingStrategy),
			Request:           runRequest,
			TradingStrategyID: &submissionDto.TradingStrategyID,
			SubjectName:       tradingStrategy.Strategy.Name,
		})
}

func (tradingStrategyBacktestApplication *TradingStrategyBacktestApplication) SubmitContractTradingStrategyBacktest(
	executionContext context.Context, viewerID uint, submissionDto ContractTradingStrategyBacktestSubmissionDto,
) (BacktestRunDto, error) {
	tradingStrategy, authorship, resolveError := tradingStrategyBacktestApplication.resolveTradingStrategy(
		executionContext, viewerID, submissionDto.TradingStrategyID)
	if resolveError != nil {
		return BacktestRunDto{}, resolveError
	}

	runRequest := submissionDto.ToRunRequestDto(tradingStrategy)
	if validationError := tradingStrategyBacktestApplication.backtestRunService.ValidateRequest(
		executionContext, BacktestRunContractTradingStrategy, runRequest); validationError != nil {
		return BacktestRunDto{}, authorship.AttributeFailure(validationError)
	}

	return tradingStrategyBacktestApplication.backtestRunService.Submit(executionContext, viewerID,
		BacktestRunSubmissionDto{
			Kind:              string(BacktestRunContractTradingStrategy),
			Request:           runRequest,
			TradingStrategyID: &submissionDto.TradingStrategyID,
			SubjectName:       tradingStrategy.Strategy.Name,
		})
}

func (tradingStrategyBacktestApplication *TradingStrategyBacktestApplication) RunTradingStrategyBacktest(
	executionContext context.Context,
	viewerID uint,
	tradingStrategyID uint,
	requestDto TradingStrategyBacktestRequestDto,
) (BacktestResultDto, error) {
	tradingStrategy, authorship, resolveError := tradingStrategyBacktestApplication.resolveTradingStrategy(
		executionContext, viewerID, tradingStrategyID)
	if resolveError != nil {
		return BacktestResultDto{}, resolveError
	}

	requestDto = tradingStrategy.ToSpotRequestDto(requestDto)
	requestDto.TimeAllowance = tradingStrategyBacktestApplication.onDemandAllowance

	resultDto, replayError := tradingStrategyBacktestApplication.backtestService.RunTradingStrategyBacktest(
		executionContext, requestDto, nil)

	return resultDto, authorship.AttributeFailure(replayError)
}

// resolveTradingStrategy reads the viewer's strategy with every source's script; a strategy or script the viewer may not read fails like a missing one.
func (tradingStrategyBacktestApplication *TradingStrategyBacktestApplication) resolveTradingStrategy(
	executionContext context.Context, viewerID uint, tradingStrategyID uint,
) (ResolvedTradingStrategyDto, strategyscript.StrategyScriptAuthorshipDomain, error) {
	tradingStrategyDto, findError := tradingStrategyBacktestApplication.tradingStrategyUseCase.
		GetTradingStrategy(executionContext, viewerID, tradingStrategyID)
	if findError != nil {
		return ResolvedTradingStrategyDto{}, strategyscript.StrategyScriptAuthorshipDomain{}, findError
	}

	resolvedSources, authorship, resolveError := tradingStrategyBacktestApplication.signalSourceService.
		ResolveSignalSources(executionContext, viewerID, tradingStrategyDto)

	return ResolvedTradingStrategyDto{Strategy: tradingStrategyDto, SignalSources: resolvedSources}, authorship, resolveError
}
