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
	ctx context.Context, viewerID uint, submissionDto TradingStrategyBacktestSubmissionDto,
) (BacktestRunDto, error) {
	tradingStrategy, authorship, err := u.resolveTradingStrategy(
		ctx, viewerID, submissionDto.TradingStrategyID)
	if err != nil {
		return BacktestRunDto{}, err
	}

	runRequest := submissionDto.ToRunRequestDto(tradingStrategy)
	if validationError := u.backtestRunUseCase.ValidateRequest(
		ctx, BacktestRunSpotTradingStrategy, runRequest); validationError != nil {
		return BacktestRunDto{}, authorship.AttributeFailure(validationError)
	}

	return u.backtestRunUseCase.Submit(ctx, viewerID,
		BacktestRunSubmissionDto{
			Kind:              string(BacktestRunSpotTradingStrategy),
			Request:           runRequest,
			TradingStrategyID: &submissionDto.TradingStrategyID,
			SubjectName:       tradingStrategy.Strategy.Name,
		})
}

func (u *TradingStrategyBacktestUseCase) SubmitContract(
	ctx context.Context, viewerID uint, submissionDto ContractTradingStrategyBacktestSubmissionDto,
) (BacktestRunDto, error) {
	tradingStrategy, authorship, err := u.resolveTradingStrategy(
		ctx, viewerID, submissionDto.TradingStrategyID)
	if err != nil {
		return BacktestRunDto{}, err
	}

	runRequest := submissionDto.ToRunRequestDto(tradingStrategy)
	if validationError := u.backtestRunUseCase.ValidateRequest(
		ctx, BacktestRunContractTradingStrategy, runRequest); validationError != nil {
		return BacktestRunDto{}, authorship.AttributeFailure(validationError)
	}

	return u.backtestRunUseCase.Submit(ctx, viewerID,
		BacktestRunSubmissionDto{
			Kind:              string(BacktestRunContractTradingStrategy),
			Request:           runRequest,
			TradingStrategyID: &submissionDto.TradingStrategyID,
			SubjectName:       tradingStrategy.Strategy.Name,
		})
}

func (u *TradingStrategyBacktestUseCase) Run(
	ctx context.Context,
	viewerID uint,
	tradingStrategyID uint,
	requestDto TradingStrategyBacktestRequestDto,
) (BacktestResultDto, error) {
	tradingStrategy, authorship, err := u.resolveTradingStrategy(
		ctx, viewerID, tradingStrategyID)
	if err != nil {
		return BacktestResultDto{}, err
	}

	requestDto = tradingStrategy.ToSpotRequestDto(requestDto)
	requestDto.TimeAllowance = u.onDemandAllowance

	resultDto, err := u.backtestUseCase.RunTradingStrategy(
		ctx, requestDto, nil)

	return resultDto, authorship.AttributeFailure(err)
}

// resolveTradingStrategy reads the viewer's strategy with every source's script; a strategy or script the viewer may
// not read fails like a missing one.
func (u *TradingStrategyBacktestUseCase) resolveTradingStrategy(
	ctx context.Context, viewerID uint, tradingStrategyID uint,
) (ResolvedTradingStrategyDto, strategyscript.StrategyScriptAuthorshipDomain, error) {
	tradingStrategyDto, err := u.tradingStrategyUseCase.
		Get(ctx, viewerID, tradingStrategyID)
	if err != nil {
		return ResolvedTradingStrategyDto{}, strategyscript.StrategyScriptAuthorshipDomain{}, err
	}

	resolvedSources, authorship, err := u.signalSourceUseCase.
		ResolveSignalSources(ctx, viewerID, tradingStrategyDto)

	return ResolvedTradingStrategyDto{Strategy: tradingStrategyDto, SignalSources: resolvedSources}, authorship, err
}
