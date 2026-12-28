package indicator

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// IndicatorCalculationUseCase joins script resolution and calculation, so another person's published script can run
// without its source leaving the server.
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

// Calculate runs either the named strategy script (through the visibility gates) or the caller's own algorithm over
// spot K candles.
func (u *IndicatorCalculationUseCase) Calculate(
	ctx context.Context,
	viewerID uint,
	runSubjectDto strategyscript.RunSubjectDto,
	requestDto IndicatorCalculationRequestDto,
) (IndicatorCalculationResultDto, error) {
	runnableRequestDto, authorship, err := u.resolveRunnable(
		ctx, viewerID, runSubjectDto, market.MarketDataKindKCandle, requestDto)
	if err != nil {
		return IndicatorCalculationResultDto{}, err
	}

	resultDto, err := u.spotIndicatorCalculationUseCase.Calculate(
		ctx, runnableRequestDto)

	return resultDto, authorship.AttributeFailure(err)
}

// CalculateContract is Calculate over perpetual contract bars.
func (u *IndicatorCalculationUseCase) CalculateContract(
	ctx context.Context,
	viewerID uint,
	runSubjectDto strategyscript.RunSubjectDto,
	requestDto IndicatorCalculationRequestDto,
) (IndicatorCalculationResultDto, error) {
	runnableRequestDto, authorship, err := u.resolveRunnable(
		ctx, viewerID, runSubjectDto, market.MarketDataKindContractKCandle, requestDto)
	if err != nil {
		return IndicatorCalculationResultDto{}, err
	}

	resultDto, err := u.contractIndicatorCalculationUseCase.
		Calculate(ctx, runnableRequestDto)

	return resultDto, authorship.AttributeFailure(err)
}

// resolveRunnable refuses a named script built for the other market kind so it isn't misreported as broken; the
// caller's own algorithm is assumed to target this market. It also says whose words a failure of this run can carry.
func (u *IndicatorCalculationUseCase) resolveRunnable(
	ctx context.Context,
	viewerID uint,
	runSubjectDto strategyscript.RunSubjectDto,
	fedMarketDataKind market.MarketDataKindVo,
	requestDto IndicatorCalculationRequestDto,
) (IndicatorCalculationRequestDto, strategyscript.StrategyScriptAuthorshipDomain, error) {
	runSubjectDomain, err := runSubjectDto.ToDomain()
	if err != nil {
		return IndicatorCalculationRequestDto{}, strategyscript.StrategyScriptAuthorshipDomain{}, err
	}
	runnableStrategyScriptDto := runSubjectDomain.ToRunnableDto()

	if strategyScriptID, namesAStrategyScript := runSubjectDomain.NamedStrategyScriptID(); namesAStrategyScript {
		resolved, resolveError := u.strategyScriptAccessUseCase.ResolveRunnable(
			ctx, viewerID, strategyScriptID)
		if resolveError != nil {
			return IndicatorCalculationRequestDto{}, strategyscript.StrategyScriptAuthorshipDomain{}, resolveError
		}

		marketDataKind, kindError := market.NewMarketDataKindDomain(resolved.MarketDataKind)
		if kindError != nil {
			return IndicatorCalculationRequestDto{}, strategyscript.StrategyScriptAuthorshipDomain{}, kindError
		}
		if mismatchError := strategyscript.NewStrategyScriptMarketDataKindDomain(marketDataKind).
			CheckRunnableAs(fedMarketDataKind); mismatchError != nil {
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
