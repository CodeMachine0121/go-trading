package application

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

type BacktestApplication struct {
	strategyScriptService   *strategyscript.StrategyScriptService
	backtestService         *service.BacktestService
	contractBacktestService *service.ContractBacktestService
	backtestRunService      *service.BacktestRunService
	parameterSweepService   *service.BacktestParameterSweepService
	walkForwardService      *service.BacktestWalkForwardValidationService
	portfolioService        *service.BacktestPortfolioService
}

func NewBacktestApplication(
	strategyScriptService *strategyscript.StrategyScriptService,
	backtestService *service.BacktestService,
	contractBacktestService *service.ContractBacktestService,
	backtestRunService *service.BacktestRunService,
	parameterSweepService *service.BacktestParameterSweepService,
	walkForwardService *service.BacktestWalkForwardValidationService,
	portfolioService *service.BacktestPortfolioService,
) *BacktestApplication {
	return &BacktestApplication{
		strategyScriptService:   strategyScriptService,
		backtestService:         backtestService,
		contractBacktestService: contractBacktestService,
		backtestRunService:      backtestRunService,
		parameterSweepService:   parameterSweepService,
		walkForwardService:      walkForwardService,
		portfolioService:        portfolioService,
	}
}

// SubmitBacktest queues a spot replay of the named strategy script or the caller's own algorithm, a sweep over it when one is given, or a walk-forward validation of that sweep; the value kind is ignored because a replay always reads signals.
func (backtestApplication *BacktestApplication) SubmitBacktest(
	executionContext context.Context,
	viewerID uint,
	runSubjectDomain strategyscript.RunSubjectDomain,
	requestDto dto.BacktestRequestDto,
	parameterSweep *dto.ParameterSweepDto,
	walkForwardValidation *dto.WalkForwardValidationDto,
	portfolio *dto.BacktestPortfolioDto,
) (dto.BacktestRunDto, error) {
	runnableStrategyScriptDto, resolveError := backtestApplication.resolveReplayable(
		executionContext, viewerID, runSubjectDomain, market.MarketDataKindKCandle)
	if resolveError != nil {
		return dto.BacktestRunDto{}, resolveError
	}

	requestDto.Script = runnableStrategyScriptDto.Script
	requestDto.Parameters = runnableStrategyScriptDto.Parameters
	if compositionError := backtestApplication.backtestRunService.ValidateComposition(dto.BacktestRunRequestDto{
		SpotScript:            &requestDto,
		Portfolio:             portfolio,
		ParameterSweep:        parameterSweep,
		WalkForwardValidation: walkForwardValidation,
	}); compositionError != nil {
		return dto.BacktestRunDto{}, compositionError
	}
	runRequest := dto.BacktestRunRequestDto{SpotScript: &requestDto, Portfolio: portfolio}
	if portfolio != nil {
		if portfolioError := backtestApplication.portfolioService.ValidatePortfolioBacktest(
			executionContext, runRequest); portfolioError != nil {
			return dto.BacktestRunDto{}, portfolioError
		}
	} else if validationError := backtestApplication.backtestService.ValidateBacktest(requestDto); validationError != nil {
		return dto.BacktestRunDto{}, validationError
	}

	if parameterSweep != nil {
		if sweepError := backtestApplication.parameterSweepService.ValidateSweep(
			executionContext, string(vo.BacktestRunSpotScript), runRequest, *parameterSweep); sweepError != nil {
			return dto.BacktestRunDto{}, sweepError
		}
		runRequest.ParameterSweep = parameterSweep
	}
	if walkForwardValidation != nil {
		runRequest.WalkForwardValidation = walkForwardValidation
		if walkForwardError := backtestApplication.walkForwardService.ValidateWalkForwardValidation(
			string(vo.BacktestRunSpotScript), runRequest); walkForwardError != nil {
			return dto.BacktestRunDto{}, walkForwardError
		}
	}

	strategyScriptID, subjectName := backtestApplication.subjectOf(executionContext, viewerID, runSubjectDomain)

	return backtestApplication.backtestRunService.Submit(executionContext, viewerID, dto.BacktestRunSubmissionDto{
		Kind:             string(vo.BacktestRunSpotScript),
		Request:          runRequest,
		StrategyScriptID: strategyScriptID,
		SubjectName:      subjectName,
	})
}

func (backtestApplication *BacktestApplication) SubmitContractBacktest(
	executionContext context.Context,
	viewerID uint,
	runSubjectDomain strategyscript.RunSubjectDomain,
	requestDto dto.ContractBacktestRequestDto,
	parameterSweep *dto.ParameterSweepDto,
	walkForwardValidation *dto.WalkForwardValidationDto,
) (dto.BacktestRunDto, error) {
	runnableStrategyScriptDto, resolveError := backtestApplication.resolveReplayable(
		executionContext, viewerID, runSubjectDomain, market.MarketDataKindContractKCandle)
	if resolveError != nil {
		return dto.BacktestRunDto{}, resolveError
	}

	requestDto.Script = runnableStrategyScriptDto.Script
	requestDto.Parameters = runnableStrategyScriptDto.Parameters
	if validationError := backtestApplication.contractBacktestService.ValidateContractBacktest(
		executionContext, requestDto); validationError != nil {
		return dto.BacktestRunDto{}, validationError
	}

	runRequest := dto.BacktestRunRequestDto{ContractScript: &requestDto}
	if parameterSweep != nil {
		if sweepError := backtestApplication.parameterSweepService.ValidateSweep(
			executionContext, string(vo.BacktestRunContractScript), runRequest, *parameterSweep); sweepError != nil {
			return dto.BacktestRunDto{}, sweepError
		}
		runRequest.ParameterSweep = parameterSweep
	}
	if walkForwardValidation != nil {
		runRequest.WalkForwardValidation = walkForwardValidation
		if walkForwardError := backtestApplication.walkForwardService.ValidateWalkForwardValidation(
			string(vo.BacktestRunContractScript), runRequest); walkForwardError != nil {
			return dto.BacktestRunDto{}, walkForwardError
		}
	}

	strategyScriptID, subjectName := backtestApplication.subjectOf(executionContext, viewerID, runSubjectDomain)

	return backtestApplication.backtestRunService.Submit(executionContext, viewerID, dto.BacktestRunSubmissionDto{
		Kind:             string(vo.BacktestRunContractScript),
		Request:          runRequest,
		StrategyScriptID: strategyScriptID,
		SubjectName:      subjectName,
	})
}

// resolveReplayable returns the written script or the visible named one, refusing a named script built for the other market kind rather than reporting it as malformed.
func (backtestApplication *BacktestApplication) resolveReplayable(
	executionContext context.Context,
	viewerID uint,
	runSubjectDomain strategyscript.RunSubjectDomain,
	replayedMarketDataKind market.MarketDataKindVo,
) (strategyscript.RunnableStrategyScriptDto, error) {
	strategyScriptID, namesAStrategyScript := runSubjectDomain.NamedStrategyScriptID()
	if !namesAStrategyScript {
		return runSubjectDomain.ToRunnableDto(), nil
	}

	resolved, resolveError := backtestApplication.strategyScriptService.ResolveRunnableStrategyScript(
		executionContext, viewerID, strategyScriptID)
	if resolveError != nil {
		return strategyscript.RunnableStrategyScriptDto{}, resolveError
	}

	marketDataKind, kindError := market.NewMarketDataKindDomain(resolved.MarketDataKind)
	if kindError != nil {
		return strategyscript.RunnableStrategyScriptDto{}, kindError
	}
	if mismatchError := strategyscript.NewStrategyScriptMarketDataKindDomain(marketDataKind).
		RequireReplayableAs(replayedMarketDataKind); mismatchError != nil {
		return strategyscript.RunnableStrategyScriptDto{}, mismatchError
	}

	usage, usageError := strategyscript.NewStrategyScriptUsageDomain(resolved.Usage)
	if usageError != nil {
		return strategyscript.RunnableStrategyScriptDto{}, usageError
	}
	if calculationError := usage.RequireCalculation("回測"); calculationError != nil {
		return strategyscript.RunnableStrategyScriptDto{}, calculationError
	}

	return resolved, nil
}

// subjectOf names the run after the script it replays; an unsaved algorithm or a script the viewer cannot read by name has no name to give.
func (backtestApplication *BacktestApplication) subjectOf(
	executionContext context.Context, viewerID uint, runSubjectDomain strategyscript.RunSubjectDomain,
) (*uint, string) {
	strategyScriptID, namesAStrategyScript := runSubjectDomain.NamedStrategyScriptID()
	if !namesAStrategyScript {
		return nil, ""
	}

	strategyScriptDto, readError := backtestApplication.strategyScriptService.GetStrategyScript(
		executionContext, viewerID, strategyScriptID)
	if readError != nil {
		return &strategyScriptID, ""
	}

	return &strategyScriptID, strategyScriptDto.Name
}
