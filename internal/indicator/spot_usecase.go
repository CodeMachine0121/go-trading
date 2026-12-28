package indicator

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// SpotIndicatorCalculationUseCase runs an already resolved script over spot bars; a person's run and a bot's round both
// go through it.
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

// Calculate runs the script over the requested number of finished aggregated candles, answering over what is stored and
// reporting expected versus used bucket counts.
//
// Results are repeatable only for settled stretches: at the live edge a bucket may count as finished before its last
// candle is ingested, so callers needing a stable answer should pass a past end time.
func (u *SpotIndicatorCalculationUseCase) Calculate(
	ctx context.Context, requestDto IndicatorCalculationRequestDto,
) (IndicatorCalculationResultDto, error) {
	// An unregistered symbol reads as the round-the-clock market, matching its behaviour before markets existed.
	registeredSymbol, _, err := u.tradingSymbolReader.
		FindBySymbol(ctx, requestDto.Symbol)
	if err != nil {
		return IndicatorCalculationResultDto{}, err
	}

	marketDomain := u.marketCatalogDomain.MarketOf(registeredSymbol.Market)

	now := u.now()
	calculationDomain, err := NewIndicatorCalculationDomain(
		requestDto,
		marketDomain,
		u.maxCandleCount,
		now,
	)
	if err != nil {
		return IndicatorCalculationResultDto{}, err
	}
	if kindError := calculationDomain.CheckSpotParameters(); kindError != nil {
		return IndicatorCalculationResultDto{}, kindError
	}

	sourceKCandles, err := u.summarizedSeriesReader.ReadLatestBuckets(
		ctx, calculationDomain.SourceReach(), now)
	if err != nil {
		return IndicatorCalculationResultDto{}, err
	}

	inputKCandleVos, err := calculationDomain.SelectInputCandles(sourceKCandles)
	if err != nil {
		return IndicatorCalculationResultDto{}, err
	}

	indicatorValues, err := u.indicatorScriptProxy.Execute(
		ctx, requestDto.Script, calculationDomain.ResultType(), inputKCandleVos,
		calculationDomain.Parameters())
	if err != nil {
		return IndicatorCalculationResultDto{}, err
	}

	// Candle open times in script order, so callers can align list values.
	openTimes := make([]time.Time, 0, len(inputKCandleVos))
	for _, inputKCandleVo := range inputKCandleVos {
		openTimes = append(openTimes, time.Unix(inputKCandleVo.OpenTimeUnixSeconds, 0).UTC())
	}

	// Both counts come from the calculation itself.
	return calculationDomain.ToResultDto(openTimes, indicatorValues), nil
}
