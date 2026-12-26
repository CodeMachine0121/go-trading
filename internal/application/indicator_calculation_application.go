package application

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// IndicatorCalculationApplication joins script resolution and calculation, so another person's published script can run without its source leaving the server.
type IndicatorCalculationApplication struct {
	strategyScriptService               *strategyscript.StrategyScriptService
	indicatorCalculationService         *service.IndicatorCalculationService
	contractIndicatorCalculationService *service.ContractIndicatorCalculationService
}

func NewIndicatorCalculationApplication(
	strategyScriptService *strategyscript.StrategyScriptService,
	indicatorCalculationService *service.IndicatorCalculationService,
	contractIndicatorCalculationService *service.ContractIndicatorCalculationService,
) *IndicatorCalculationApplication {
	return &IndicatorCalculationApplication{
		strategyScriptService:               strategyScriptService,
		indicatorCalculationService:         indicatorCalculationService,
		contractIndicatorCalculationService: contractIndicatorCalculationService,
	}
}

// CalculateIndicator runs either the named strategy script (through the visibility gates) or the caller's own algorithm over spot K candles.
func (indicatorCalculationApplication *IndicatorCalculationApplication) CalculateIndicator(
	executionContext context.Context,
	viewerID uint,
	runSubjectDomain strategyscript.RunSubjectDomain,
	requestDto dto.IndicatorCalculationRequestDto,
) (dto.IndicatorCalculationResultDto, error) {
	runnableRequestDto, authorship, resolveError := indicatorCalculationApplication.resolveRunnable(
		executionContext, viewerID, runSubjectDomain, market.MarketDataKindKCandle, requestDto)
	if resolveError != nil {
		return dto.IndicatorCalculationResultDto{}, resolveError
	}

	resultDto, calculateError := indicatorCalculationApplication.indicatorCalculationService.CalculateIndicator(
		executionContext, runnableRequestDto)

	return resultDto, authorship.AttributeFailure(calculateError)
}

// CalculateContractIndicator is CalculateIndicator over perpetual contract bars.
func (indicatorCalculationApplication *IndicatorCalculationApplication) CalculateContractIndicator(
	executionContext context.Context,
	viewerID uint,
	runSubjectDomain strategyscript.RunSubjectDomain,
	requestDto dto.IndicatorCalculationRequestDto,
) (dto.IndicatorCalculationResultDto, error) {
	runnableRequestDto, authorship, resolveError := indicatorCalculationApplication.resolveRunnable(
		executionContext, viewerID, runSubjectDomain, market.MarketDataKindContractKCandle, requestDto)
	if resolveError != nil {
		return dto.IndicatorCalculationResultDto{}, resolveError
	}

	resultDto, calculateError := indicatorCalculationApplication.contractIndicatorCalculationService.
		CalculateContractIndicator(executionContext, runnableRequestDto)

	return resultDto, authorship.AttributeFailure(calculateError)
}

// resolveRunnable refuses a named script built for the other market kind so it isn't misreported as broken; the caller's own algorithm is assumed to target this market.
// It also says whose words a failure of this run can carry.
func (indicatorCalculationApplication *IndicatorCalculationApplication) resolveRunnable(
	executionContext context.Context,
	viewerID uint,
	runSubjectDomain strategyscript.RunSubjectDomain,
	fedMarketDataKind market.MarketDataKindVo,
	requestDto dto.IndicatorCalculationRequestDto,
) (dto.IndicatorCalculationRequestDto, strategyscript.StrategyScriptAuthorshipDomain, error) {
	runnableStrategyScriptDto := runSubjectDomain.ToRunnableDto()

	if strategyScriptID, namesAStrategyScript := runSubjectDomain.NamedStrategyScriptID(); namesAStrategyScript {
		resolved, resolveError := indicatorCalculationApplication.strategyScriptService.ResolveRunnableStrategyScript(
			executionContext, viewerID, strategyScriptID)
		if resolveError != nil {
			return dto.IndicatorCalculationRequestDto{}, strategyscript.StrategyScriptAuthorshipDomain{}, resolveError
		}

		marketDataKind, kindError := market.NewMarketDataKindDomain(resolved.MarketDataKind)
		if kindError != nil {
			return dto.IndicatorCalculationRequestDto{}, strategyscript.StrategyScriptAuthorshipDomain{}, kindError
		}
		if mismatchError := strategyscript.NewStrategyScriptMarketDataKindDomain(marketDataKind).
			RequireRunnableAs(fedMarketDataKind); mismatchError != nil {
			return dto.IndicatorCalculationRequestDto{}, strategyscript.StrategyScriptAuthorshipDomain{}, mismatchError
		}

		runnableStrategyScriptDto = resolved
	}

	requestDto.Script = runnableStrategyScriptDto.Script
	requestDto.ResultType = runnableStrategyScriptDto.ResultType
	requestDto.Parameters = runnableStrategyScriptDto.Parameters

	return requestDto,
		strategyscript.NewStrategyScriptAuthorshipDomain([]strategyscript.RunnableStrategyScriptDto{runnableStrategyScriptDto}),
		nil
}
