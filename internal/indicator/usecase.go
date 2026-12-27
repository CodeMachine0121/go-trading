package indicator

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// IndicatorCalculationUseCase joins script resolution and calculation, so another person's published script can run without its source leaving the server.
type IndicatorCalculationUseCase struct {
	strategyScriptAccessUseCase         *strategyscript.StrategyScriptAccessUseCase
	spotIndicatorCalculationUseCase     *SpotIndicatorCalculationUseCase
	contractIndicatorCalculationUseCase *ContractIndicatorCalculationUseCase
}

func NewIndicatorCalculationUseCase(
	strategyScriptAccessUseCase *strategyscript.StrategyScriptAccessUseCase,
	spotIndicatorCalculationUseCase *SpotIndicatorCalculationUseCase,
	contractIndicatorCalculationUseCase *ContractIndicatorCalculationUseCase,
) *IndicatorCalculationUseCase {
	return &IndicatorCalculationUseCase{
		strategyScriptAccessUseCase:         strategyScriptAccessUseCase,
		spotIndicatorCalculationUseCase:     spotIndicatorCalculationUseCase,
		contractIndicatorCalculationUseCase: contractIndicatorCalculationUseCase,
	}
}

// CalculateIndicator runs either the named strategy script (through the visibility gates) or the caller's own algorithm over spot K candles.
func (indicatorCalculationUseCase *IndicatorCalculationUseCase) CalculateIndicator(
	executionContext context.Context,
	viewerID uint,
	runSubjectDto strategyscript.RunSubjectDto,
	requestDto IndicatorCalculationRequestDto,
) (IndicatorCalculationResultDto, error) {
	runnableRequestDto, authorship, resolveError := indicatorCalculationUseCase.resolveRunnable(
		executionContext, viewerID, runSubjectDto, market.MarketDataKindKCandle, requestDto)
	if resolveError != nil {
		return IndicatorCalculationResultDto{}, resolveError
	}

	resultDto, calculateError := indicatorCalculationUseCase.spotIndicatorCalculationUseCase.CalculateIndicator(
		executionContext, runnableRequestDto)

	return resultDto, authorship.AttributeFailure(calculateError)
}

// CalculateContractIndicator is CalculateIndicator over perpetual contract bars.
func (indicatorCalculationUseCase *IndicatorCalculationUseCase) CalculateContractIndicator(
	executionContext context.Context,
	viewerID uint,
	runSubjectDto strategyscript.RunSubjectDto,
	requestDto IndicatorCalculationRequestDto,
) (IndicatorCalculationResultDto, error) {
	runnableRequestDto, authorship, resolveError := indicatorCalculationUseCase.resolveRunnable(
		executionContext, viewerID, runSubjectDto, market.MarketDataKindContractKCandle, requestDto)
	if resolveError != nil {
		return IndicatorCalculationResultDto{}, resolveError
	}

	resultDto, calculateError := indicatorCalculationUseCase.contractIndicatorCalculationUseCase.
		CalculateContractIndicator(executionContext, runnableRequestDto)

	return resultDto, authorship.AttributeFailure(calculateError)
}

// resolveRunnable refuses a named script built for the other market kind so it isn't misreported as broken; the caller's own algorithm is assumed to target this market.
// It also says whose words a failure of this run can carry.
func (indicatorCalculationUseCase *IndicatorCalculationUseCase) resolveRunnable(
	executionContext context.Context,
	viewerID uint,
	runSubjectDto strategyscript.RunSubjectDto,
	fedMarketDataKind market.MarketDataKindVo,
	requestDto IndicatorCalculationRequestDto,
) (IndicatorCalculationRequestDto, strategyscript.StrategyScriptAuthorshipDomain, error) {
	runSubjectDomain, subjectError := runSubjectDto.ToDomain()
	if subjectError != nil {
		return IndicatorCalculationRequestDto{}, strategyscript.StrategyScriptAuthorshipDomain{}, subjectError
	}
	runnableStrategyScriptDto := runSubjectDomain.ToRunnableDto()

	if strategyScriptID, namesAStrategyScript := runSubjectDomain.NamedStrategyScriptID(); namesAStrategyScript {
		resolved, resolveError := indicatorCalculationUseCase.strategyScriptAccessUseCase.ResolveRunnableStrategyScript(
			executionContext, viewerID, strategyScriptID)
		if resolveError != nil {
			return IndicatorCalculationRequestDto{}, strategyscript.StrategyScriptAuthorshipDomain{}, resolveError
		}

		marketDataKind, kindError := market.NewMarketDataKindDomain(resolved.MarketDataKind)
		if kindError != nil {
			return IndicatorCalculationRequestDto{}, strategyscript.StrategyScriptAuthorshipDomain{}, kindError
		}
		if mismatchError := strategyscript.NewStrategyScriptMarketDataKindDomain(marketDataKind).
			RequireRunnableAs(fedMarketDataKind); mismatchError != nil {
			return IndicatorCalculationRequestDto{}, strategyscript.StrategyScriptAuthorshipDomain{}, mismatchError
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
