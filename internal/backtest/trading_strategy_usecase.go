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
	tradingStrategyService  *tradingstrategy.TradingStrategyService
	signalSourceService     *BacktestSignalSourceService
	backtestService         *BacktestService
	contractBacktestService *ContractBacktestService
	backtestRunService      *BacktestRunService
	parameterSweepService   *BacktestParameterSweepService
	walkForwardService      *BacktestWalkForwardValidationService
	portfolioService        *BacktestPortfolioService
	onDemandAllowance       time.Duration
}

func NewTradingStrategyBacktestApplication(
	tradingStrategyService *tradingstrategy.TradingStrategyService,
	signalSourceService *BacktestSignalSourceService,
	backtestService *BacktestService,
	contractBacktestService *ContractBacktestService,
	backtestRunService *BacktestRunService,
	parameterSweepService *BacktestParameterSweepService,
	walkForwardService *BacktestWalkForwardValidationService,
	portfolioService *BacktestPortfolioService,
	onDemandAllowance time.Duration,
) *TradingStrategyBacktestApplication {
	return &TradingStrategyBacktestApplication{
		tradingStrategyService:  tradingStrategyService,
		signalSourceService:     signalSourceService,
		backtestService:         backtestService,
		contractBacktestService: contractBacktestService,
		backtestRunService:      backtestRunService,
		parameterSweepService:   parameterSweepService,
		walkForwardService:      walkForwardService,
		portfolioService:        portfolioService,
		onDemandAllowance:       onDemandAllowance,
	}
}

func (tradingStrategyBacktestApplication *TradingStrategyBacktestApplication) SubmitTradingStrategyBacktest(
	executionContext context.Context,
	viewerID uint,
	tradingStrategyID uint,
	requestDto TradingStrategyBacktestRequestDto,
	parameterSweep *ParameterSweepDto,
	walkForwardValidation *WalkForwardValidationDto,
	portfolio *BacktestPortfolioDto,
) (BacktestRunDto, error) {
	tradingStrategyDto, resolvedSources, authorship, resolveError := tradingStrategyBacktestApplication.
		resolveTradingStrategy(executionContext, viewerID, tradingStrategyID)
	if resolveError != nil {
		return BacktestRunDto{}, resolveError
	}

	requestDto.SignalSources = resolvedSources
	requestDto.BuyCondition = tradingStrategyDto.BuyCondition
	requestDto.SellCondition = tradingStrategyDto.SellCondition
	requestDto.TradingStrategyMarketDataKind = tradingStrategyDto.MarketDataKind
	if compositionError := tradingStrategyBacktestApplication.backtestRunService.ValidateComposition(
		BacktestRunRequestDto{
			SpotTradingStrategy:   &requestDto,
			Portfolio:             portfolio,
			ParameterSweep:        parameterSweep,
			WalkForwardValidation: walkForwardValidation,
		}); compositionError != nil {
		return BacktestRunDto{}, compositionError
	}
	runRequest := BacktestRunRequestDto{SpotTradingStrategy: &requestDto, Portfolio: portfolio}
	if portfolio != nil {
		if portfolioError := tradingStrategyBacktestApplication.portfolioService.ValidatePortfolioBacktest(
			executionContext, runRequest); portfolioError != nil {
			return BacktestRunDto{}, authorship.AttributeFailure(portfolioError)
		}
	} else if validationError := tradingStrategyBacktestApplication.backtestService.ValidateTradingStrategyBacktest(
		requestDto); validationError != nil {
		return BacktestRunDto{}, authorship.AttributeFailure(validationError)
	}

	if parameterSweep != nil {
		if sweepError := tradingStrategyBacktestApplication.parameterSweepService.ValidateSweep(
			executionContext, string(BacktestRunSpotTradingStrategy), runRequest, *parameterSweep); sweepError != nil {
			return BacktestRunDto{}, authorship.AttributeFailure(sweepError)
		}
		runRequest.ParameterSweep = parameterSweep
	}
	if walkForwardValidation != nil {
		runRequest.WalkForwardValidation = walkForwardValidation
		if walkForwardError := tradingStrategyBacktestApplication.walkForwardService.ValidateWalkForwardValidation(
			string(BacktestRunSpotTradingStrategy), runRequest); walkForwardError != nil {
			return BacktestRunDto{}, authorship.AttributeFailure(walkForwardError)
		}
	}

	return tradingStrategyBacktestApplication.backtestRunService.Submit(executionContext, viewerID,
		BacktestRunSubmissionDto{
			Kind:              string(BacktestRunSpotTradingStrategy),
			Request:           runRequest,
			TradingStrategyID: &tradingStrategyID,
			SubjectName:       tradingStrategyDto.Name,
		})
}

func (tradingStrategyBacktestApplication *TradingStrategyBacktestApplication) SubmitContractTradingStrategyBacktest(
	executionContext context.Context,
	viewerID uint,
	tradingStrategyID uint,
	requestDto ContractTradingStrategyBacktestRequestDto,
	parameterSweep *ParameterSweepDto,
	walkForwardValidation *WalkForwardValidationDto,
) (BacktestRunDto, error) {
	tradingStrategyDto, resolvedSources, authorship, resolveError := tradingStrategyBacktestApplication.
		resolveTradingStrategy(executionContext, viewerID, tradingStrategyID)
	if resolveError != nil {
		return BacktestRunDto{}, resolveError
	}

	requestDto.SignalSources = resolvedSources
	requestDto.BuyCondition = tradingStrategyDto.BuyCondition
	requestDto.SellCondition = tradingStrategyDto.SellCondition
	requestDto.TradingStrategyMarketDataKind = tradingStrategyDto.MarketDataKind
	if validationError := tradingStrategyBacktestApplication.contractBacktestService.
		ValidateContractTradingStrategyBacktest(executionContext, requestDto); validationError != nil {
		return BacktestRunDto{}, authorship.AttributeFailure(validationError)
	}

	runRequest := BacktestRunRequestDto{ContractTradingStrategy: &requestDto}
	if parameterSweep != nil {
		if sweepError := tradingStrategyBacktestApplication.parameterSweepService.ValidateSweep(
			executionContext, string(BacktestRunContractTradingStrategy), runRequest, *parameterSweep); sweepError != nil {
			return BacktestRunDto{}, authorship.AttributeFailure(sweepError)
		}
		runRequest.ParameterSweep = parameterSweep
	}
	if walkForwardValidation != nil {
		runRequest.WalkForwardValidation = walkForwardValidation
		if walkForwardError := tradingStrategyBacktestApplication.walkForwardService.ValidateWalkForwardValidation(
			string(BacktestRunContractTradingStrategy), runRequest); walkForwardError != nil {
			return BacktestRunDto{}, authorship.AttributeFailure(walkForwardError)
		}
	}

	return tradingStrategyBacktestApplication.backtestRunService.Submit(executionContext, viewerID,
		BacktestRunSubmissionDto{
			Kind:              string(BacktestRunContractTradingStrategy),
			Request:           runRequest,
			TradingStrategyID: &tradingStrategyID,
			SubjectName:       tradingStrategyDto.Name,
		})
}

func (tradingStrategyBacktestApplication *TradingStrategyBacktestApplication) RunTradingStrategyBacktest(
	executionContext context.Context,
	viewerID uint,
	tradingStrategyID uint,
	requestDto TradingStrategyBacktestRequestDto,
) (BacktestResultDto, error) {
	tradingStrategyDto, resolvedSources, authorship, resolveError := tradingStrategyBacktestApplication.
		resolveTradingStrategy(executionContext, viewerID, tradingStrategyID)
	if resolveError != nil {
		return BacktestResultDto{}, resolveError
	}

	requestDto.SignalSources = resolvedSources
	requestDto.BuyCondition = tradingStrategyDto.BuyCondition
	requestDto.SellCondition = tradingStrategyDto.SellCondition
	requestDto.TradingStrategyMarketDataKind = tradingStrategyDto.MarketDataKind
	requestDto.TimeAllowance = tradingStrategyBacktestApplication.onDemandAllowance

	resultDto, replayError := tradingStrategyBacktestApplication.backtestService.RunTradingStrategyBacktest(
		executionContext, requestDto, nil)

	return resultDto, authorship.AttributeFailure(replayError)
}

// resolveTradingStrategy reads the viewer's strategy with every source's script; a strategy or script the viewer may not read fails like a missing one.
func (tradingStrategyBacktestApplication *TradingStrategyBacktestApplication) resolveTradingStrategy(
	executionContext context.Context, viewerID uint, tradingStrategyID uint,
) (tradingstrategy.TradingStrategyDto, []ResolvedSignalSourceDto, strategyscript.StrategyScriptAuthorshipDomain, error) {
	tradingStrategyDto, findError := tradingStrategyBacktestApplication.tradingStrategyService.
		GetTradingStrategy(executionContext, viewerID, tradingStrategyID)
	if findError != nil {
		return tradingstrategy.TradingStrategyDto{}, nil, strategyscript.StrategyScriptAuthorshipDomain{}, findError
	}

	resolvedSources, authorship, resolveError := tradingStrategyBacktestApplication.signalSourceService.
		ResolveSignalSources(executionContext, viewerID, tradingStrategyDto)

	return tradingStrategyDto, resolvedSources, authorship, resolveError
}
