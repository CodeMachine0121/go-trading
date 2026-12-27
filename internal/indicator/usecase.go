package indicator

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

type IndicatorCalculationService struct {
	summarizedSeriesReader kcandle.KCandleSummarizedSeriesReader
	tradingSymbolReader    ITradingSymbolReader
	indicatorScriptProxy   IIndicatorScriptProxy
	now                    func() time.Time
	marketCatalogDomain    market.MarketCatalogDomain
	maxCandleCount         int
}

func NewIndicatorCalculationService(
	kCandleRepository kcandle.IKCandleRepository,
	kCandleSummaryDayRepository kcandle.IKCandleSummaryDayRepository,
	tradingSymbolReader ITradingSymbolReader,
	indicatorScriptProxy IIndicatorScriptProxy,
	now func() time.Time,
	marketCatalogDomain market.MarketCatalogDomain,
	maxCandleCount int,
	summaryFlight *kcandle.KCandleSummaryFlight[kcandle.KCandleSummaryDay],
) *IndicatorCalculationService {
	return &IndicatorCalculationService{
		summarizedSeriesReader: kcandle.NewKCandleSummarizedSeriesReader(
			kCandleRepository, kCandleSummaryDayRepository, summaryFlight),
		tradingSymbolReader:  tradingSymbolReader,
		indicatorScriptProxy: indicatorScriptProxy,
		now:                  now,
		marketCatalogDomain:  marketCatalogDomain,
		maxCandleCount:       maxCandleCount,
	}
}

// CalculateIndicator runs the script over the requested number of finished aggregated candles, answering over what is stored and reporting expected versus used bucket counts.
//
// Results are repeatable only for settled stretches: at the live edge a bucket may count as finished before its last candle is ingested, so callers needing a stable answer should pass a past end time.
func (indicatorCalculationService *IndicatorCalculationService) CalculateIndicator(
	executionContext context.Context, requestDto IndicatorCalculationRequestDto,
) (IndicatorCalculationResultDto, error) {
	// An unregistered symbol reads as the round-the-clock market, matching its behaviour before markets existed.
	registeredSymbol, _, findSymbolError := indicatorCalculationService.tradingSymbolReader.
		FindBySymbol(executionContext, requestDto.Symbol)
	if findSymbolError != nil {
		return IndicatorCalculationResultDto{}, findSymbolError
	}

	marketDomain := indicatorCalculationService.marketCatalogDomain.MarketOf(registeredSymbol.Market)

	now := indicatorCalculationService.now()
	calculationDomain, validationError := NewIndicatorCalculationDomain(
		requestDto,
		marketDomain,
		indicatorCalculationService.maxCandleCount,
		now,
	)
	if validationError != nil {
		return IndicatorCalculationResultDto{}, validationError
	}
	if kindError := calculationDomain.RequireSpotParameters(); kindError != nil {
		return IndicatorCalculationResultDto{}, kindError
	}

	sourceKCandles, findError := indicatorCalculationService.summarizedSeriesReader.ReadLatestBuckets(
		executionContext, calculationDomain.SourceReach(), now)
	if findError != nil {
		return IndicatorCalculationResultDto{}, findError
	}

	inputKCandleVos, selectionError := calculationDomain.SelectInputCandles(sourceKCandles)
	if selectionError != nil {
		return IndicatorCalculationResultDto{}, selectionError
	}

	indicatorValues, executionError := indicatorCalculationService.indicatorScriptProxy.Execute(
		executionContext, requestDto.Script, calculationDomain.ResultType(), inputKCandleVos,
		calculationDomain.Parameters())
	if executionError != nil {
		return IndicatorCalculationResultDto{}, executionError
	}

	// Candle open times in script order, so callers can align list values.
	openTimes := make([]time.Time, 0, len(inputKCandleVos))
	for _, inputKCandleVo := range inputKCandleVos {
		openTimes = append(openTimes, time.Unix(inputKCandleVo.OpenTimeUnixSeconds, 0).UTC())
	}

	// Both counts come from the calculation itself.
	return calculationDomain.ToResultDto(openTimes, indicatorValues), nil
}

// IndicatorCalculationApplication joins script resolution and calculation, so another person's published script can run without its source leaving the server.
type IndicatorCalculationApplication struct {
	strategyScriptAccessUseCase         *strategyscript.StrategyScriptAccessUseCase
	indicatorCalculationService         *IndicatorCalculationService
	contractIndicatorCalculationService *ContractIndicatorCalculationService
}

func NewIndicatorCalculationApplication(
	strategyScriptAccessUseCase *strategyscript.StrategyScriptAccessUseCase,
	indicatorCalculationService *IndicatorCalculationService,
	contractIndicatorCalculationService *ContractIndicatorCalculationService,
) *IndicatorCalculationApplication {
	return &IndicatorCalculationApplication{
		strategyScriptAccessUseCase:         strategyScriptAccessUseCase,
		indicatorCalculationService:         indicatorCalculationService,
		contractIndicatorCalculationService: contractIndicatorCalculationService,
	}
}

// CalculateIndicator runs either the named strategy script (through the visibility gates) or the caller's own algorithm over spot K candles.
func (indicatorCalculationApplication *IndicatorCalculationApplication) CalculateIndicator(
	executionContext context.Context,
	viewerID uint,
	runSubjectDto strategyscript.RunSubjectDto,
	requestDto IndicatorCalculationRequestDto,
) (IndicatorCalculationResultDto, error) {
	runnableRequestDto, authorship, resolveError := indicatorCalculationApplication.resolveRunnable(
		executionContext, viewerID, runSubjectDto, market.MarketDataKindKCandle, requestDto)
	if resolveError != nil {
		return IndicatorCalculationResultDto{}, resolveError
	}

	resultDto, calculateError := indicatorCalculationApplication.indicatorCalculationService.CalculateIndicator(
		executionContext, runnableRequestDto)

	return resultDto, authorship.AttributeFailure(calculateError)
}

// CalculateContractIndicator is CalculateIndicator over perpetual contract bars.
func (indicatorCalculationApplication *IndicatorCalculationApplication) CalculateContractIndicator(
	executionContext context.Context,
	viewerID uint,
	runSubjectDto strategyscript.RunSubjectDto,
	requestDto IndicatorCalculationRequestDto,
) (IndicatorCalculationResultDto, error) {
	runnableRequestDto, authorship, resolveError := indicatorCalculationApplication.resolveRunnable(
		executionContext, viewerID, runSubjectDto, market.MarketDataKindContractKCandle, requestDto)
	if resolveError != nil {
		return IndicatorCalculationResultDto{}, resolveError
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
		resolved, resolveError := indicatorCalculationApplication.strategyScriptAccessUseCase.ResolveRunnableStrategyScript(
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
