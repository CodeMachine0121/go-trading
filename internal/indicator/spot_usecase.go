package indicator

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// SpotIndicatorCalculationUseCase runs an already resolved script over spot bars; a person's run and a bot's round both go through it.
type SpotIndicatorCalculationUseCase struct {
	summarizedSeriesReader kcandle.KCandleSummarizedSeriesReader
	tradingSymbolReader    ITradingSymbolReader
	indicatorScriptProxy   IIndicatorScriptProxy
	now                    func() time.Time
	marketCatalogDomain    market.MarketCatalogDomain
	maxCandleCount         int
}

func NewSpotIndicatorCalculationUseCase(
	kCandleRepository kcandle.IKCandleRepository,
	kCandleSummaryDayRepository kcandle.IKCandleSummaryDayRepository,
	tradingSymbolReader ITradingSymbolReader,
	indicatorScriptProxy IIndicatorScriptProxy,
	now func() time.Time,
	marketCatalogDomain market.MarketCatalogDomain,
	maxCandleCount int,
	summaryFlight *kcandle.KCandleSummaryFlight[kcandle.KCandleSummaryDay],
) *SpotIndicatorCalculationUseCase {
	return &SpotIndicatorCalculationUseCase{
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
func (spotIndicatorCalculationUseCase *SpotIndicatorCalculationUseCase) CalculateIndicator(
	executionContext context.Context, requestDto IndicatorCalculationRequestDto,
) (IndicatorCalculationResultDto, error) {
	// An unregistered symbol reads as the round-the-clock market, matching its behaviour before markets existed.
	registeredSymbol, _, findSymbolError := spotIndicatorCalculationUseCase.tradingSymbolReader.
		FindBySymbol(executionContext, requestDto.Symbol)
	if findSymbolError != nil {
		return IndicatorCalculationResultDto{}, findSymbolError
	}

	marketDomain := spotIndicatorCalculationUseCase.marketCatalogDomain.MarketOf(registeredSymbol.Market)

	now := spotIndicatorCalculationUseCase.now()
	calculationDomain, validationError := NewIndicatorCalculationDomain(
		requestDto,
		marketDomain,
		spotIndicatorCalculationUseCase.maxCandleCount,
		now,
	)
	if validationError != nil {
		return IndicatorCalculationResultDto{}, validationError
	}
	if kindError := calculationDomain.RequireSpotParameters(); kindError != nil {
		return IndicatorCalculationResultDto{}, kindError
	}

	sourceKCandles, findError := spotIndicatorCalculationUseCase.summarizedSeriesReader.ReadLatestBuckets(
		executionContext, calculationDomain.SourceReach(), now)
	if findError != nil {
		return IndicatorCalculationResultDto{}, findError
	}

	inputKCandleVos, selectionError := calculationDomain.SelectInputCandles(sourceKCandles)
	if selectionError != nil {
		return IndicatorCalculationResultDto{}, selectionError
	}

	indicatorValues, executionError := spotIndicatorCalculationUseCase.indicatorScriptProxy.Execute(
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
