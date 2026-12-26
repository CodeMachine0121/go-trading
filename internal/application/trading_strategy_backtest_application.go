package application

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// TradingStrategyBacktestApplication joins the trading strategy and backtest
// services to replay a strategy over past market data.
type TradingStrategyBacktestApplication struct {
	tradingStrategyService  *tradingstrategy.TradingStrategyService
	signalSourceService     *service.BacktestSignalSourceService
	backtestService         *service.BacktestService
	contractBacktestService *service.ContractBacktestService
	backtestRunService      *service.BacktestRunService
	parameterSweepService   *service.BacktestParameterSweepService
	walkForwardService      *service.BacktestWalkForwardValidationService
	portfolioService        *service.BacktestPortfolioService
	onDemandAllowance       time.Duration
}

func NewTradingStrategyBacktestApplication(
	tradingStrategyService *tradingstrategy.TradingStrategyService,
	signalSourceService *service.BacktestSignalSourceService,
	backtestService *service.BacktestService,
	contractBacktestService *service.ContractBacktestService,
	backtestRunService *service.BacktestRunService,
	parameterSweepService *service.BacktestParameterSweepService,
	walkForwardService *service.BacktestWalkForwardValidationService,
	portfolioService *service.BacktestPortfolioService,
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
	requestDto dto.TradingStrategyBacktestRequestDto,
	parameterSweep *dto.ParameterSweepDto,
	walkForwardValidation *dto.WalkForwardValidationDto,
	portfolio *dto.BacktestPortfolioDto,
) (dto.BacktestRunDto, error) {
	tradingStrategyDto, resolvedSources, authorship, resolveError := tradingStrategyBacktestApplication.
		resolveTradingStrategy(executionContext, viewerID, tradingStrategyID)
	if resolveError != nil {
		return dto.BacktestRunDto{}, resolveError
	}

	requestDto.SignalSources = resolvedSources
	requestDto.BuyCondition = tradingStrategyDto.BuyCondition
	requestDto.SellCondition = tradingStrategyDto.SellCondition
	requestDto.TradingStrategyMarketDataKind = tradingStrategyDto.MarketDataKind
	if compositionError := tradingStrategyBacktestApplication.backtestRunService.ValidateComposition(
		dto.BacktestRunRequestDto{
			SpotTradingStrategy:   &requestDto,
			Portfolio:             portfolio,
			ParameterSweep:        parameterSweep,
			WalkForwardValidation: walkForwardValidation,
		}); compositionError != nil {
		return dto.BacktestRunDto{}, compositionError
	}
	runRequest := dto.BacktestRunRequestDto{SpotTradingStrategy: &requestDto, Portfolio: portfolio}
	if portfolio != nil {
		if portfolioError := tradingStrategyBacktestApplication.portfolioService.ValidatePortfolioBacktest(
			executionContext, runRequest); portfolioError != nil {
			return dto.BacktestRunDto{}, authorship.AttributeFailure(portfolioError)
		}
	} else if validationError := tradingStrategyBacktestApplication.backtestService.ValidateTradingStrategyBacktest(
		requestDto); validationError != nil {
		return dto.BacktestRunDto{}, authorship.AttributeFailure(validationError)
	}

	if parameterSweep != nil {
		if sweepError := tradingStrategyBacktestApplication.parameterSweepService.ValidateSweep(
			executionContext, string(vo.BacktestRunSpotTradingStrategy), runRequest, *parameterSweep); sweepError != nil {
			return dto.BacktestRunDto{}, authorship.AttributeFailure(sweepError)
		}
		runRequest.ParameterSweep = parameterSweep
	}
	if walkForwardValidation != nil {
		runRequest.WalkForwardValidation = walkForwardValidation
		if walkForwardError := tradingStrategyBacktestApplication.walkForwardService.ValidateWalkForwardValidation(
			string(vo.BacktestRunSpotTradingStrategy), runRequest); walkForwardError != nil {
			return dto.BacktestRunDto{}, authorship.AttributeFailure(walkForwardError)
		}
	}

	return tradingStrategyBacktestApplication.backtestRunService.Submit(executionContext, viewerID,
		dto.BacktestRunSubmissionDto{
			Kind:              string(vo.BacktestRunSpotTradingStrategy),
			Request:           runRequest,
			TradingStrategyID: &tradingStrategyID,
			SubjectName:       tradingStrategyDto.Name,
		})
}

func (tradingStrategyBacktestApplication *TradingStrategyBacktestApplication) SubmitContractTradingStrategyBacktest(
	executionContext context.Context,
	viewerID uint,
	tradingStrategyID uint,
	requestDto dto.ContractTradingStrategyBacktestRequestDto,
	parameterSweep *dto.ParameterSweepDto,
	walkForwardValidation *dto.WalkForwardValidationDto,
) (dto.BacktestRunDto, error) {
	tradingStrategyDto, resolvedSources, authorship, resolveError := tradingStrategyBacktestApplication.
		resolveTradingStrategy(executionContext, viewerID, tradingStrategyID)
	if resolveError != nil {
		return dto.BacktestRunDto{}, resolveError
	}

	requestDto.SignalSources = resolvedSources
	requestDto.BuyCondition = tradingStrategyDto.BuyCondition
	requestDto.SellCondition = tradingStrategyDto.SellCondition
	requestDto.TradingStrategyMarketDataKind = tradingStrategyDto.MarketDataKind
	if validationError := tradingStrategyBacktestApplication.contractBacktestService.
		ValidateContractTradingStrategyBacktest(executionContext, requestDto); validationError != nil {
		return dto.BacktestRunDto{}, authorship.AttributeFailure(validationError)
	}

	runRequest := dto.BacktestRunRequestDto{ContractTradingStrategy: &requestDto}
	if parameterSweep != nil {
		if sweepError := tradingStrategyBacktestApplication.parameterSweepService.ValidateSweep(
			executionContext, string(vo.BacktestRunContractTradingStrategy), runRequest, *parameterSweep); sweepError != nil {
			return dto.BacktestRunDto{}, authorship.AttributeFailure(sweepError)
		}
		runRequest.ParameterSweep = parameterSweep
	}
	if walkForwardValidation != nil {
		runRequest.WalkForwardValidation = walkForwardValidation
		if walkForwardError := tradingStrategyBacktestApplication.walkForwardService.ValidateWalkForwardValidation(
			string(vo.BacktestRunContractTradingStrategy), runRequest); walkForwardError != nil {
			return dto.BacktestRunDto{}, authorship.AttributeFailure(walkForwardError)
		}
	}

	return tradingStrategyBacktestApplication.backtestRunService.Submit(executionContext, viewerID,
		dto.BacktestRunSubmissionDto{
			Kind:              string(vo.BacktestRunContractTradingStrategy),
			Request:           runRequest,
			TradingStrategyID: &tradingStrategyID,
			SubjectName:       tradingStrategyDto.Name,
		})
}

func (tradingStrategyBacktestApplication *TradingStrategyBacktestApplication) RunTradingStrategyBacktest(
	executionContext context.Context,
	viewerID uint,
	tradingStrategyID uint,
	requestDto dto.TradingStrategyBacktestRequestDto,
) (dto.BacktestResultDto, error) {
	tradingStrategyDto, resolvedSources, authorship, resolveError := tradingStrategyBacktestApplication.
		resolveTradingStrategy(executionContext, viewerID, tradingStrategyID)
	if resolveError != nil {
		return dto.BacktestResultDto{}, resolveError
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
) (tradingstrategy.TradingStrategyDto, []dto.ResolvedSignalSourceDto, strategyscript.StrategyScriptAuthorshipDomain, error) {
	tradingStrategyDto, findError := tradingStrategyBacktestApplication.tradingStrategyService.
		GetTradingStrategy(executionContext, viewerID, tradingStrategyID)
	if findError != nil {
		return tradingstrategy.TradingStrategyDto{}, nil, strategyscript.StrategyScriptAuthorshipDomain{}, findError
	}

	resolvedSources, authorship, resolveError := tradingStrategyBacktestApplication.signalSourceService.
		ResolveSignalSources(executionContext, viewerID, tradingStrategyDto)

	return tradingStrategyDto, resolvedSources, authorship, resolveError
}
