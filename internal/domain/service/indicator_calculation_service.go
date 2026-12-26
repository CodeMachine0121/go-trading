package service

import (
	"context"
	"time"

	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type IndicatorCalculationService struct {
	summarizedSeriesReader  KCandleSummarizedSeriesReader
	tradingSymbolRepository tradingsymbol.ITradingSymbolRepository
	indicatorScriptProxy    domaininterface.IIndicatorScriptProxy
	clockProxy              domaininterface.IClockProxy
	marketCatalogDomain     market.MarketCatalogDomain
	maxCandleCount          int
}

func NewIndicatorCalculationService(
	kCandleRepository domaininterface.IKCandleRepository,
	kCandleSummaryDayRepository domaininterface.IKCandleSummaryDayRepository,
	tradingSymbolRepository tradingsymbol.ITradingSymbolRepository,
	indicatorScriptProxy domaininterface.IIndicatorScriptProxy,
	clockProxy domaininterface.IClockProxy,
	marketCatalogDomain market.MarketCatalogDomain,
	maxCandleCount int,
	summaryFlight *KCandleSummaryFlight[entities.KCandleSummaryDay],
) *IndicatorCalculationService {
	return &IndicatorCalculationService{
		summarizedSeriesReader: NewKCandleSummarizedSeriesReader(
			kCandleRepository, kCandleSummaryDayRepository, summaryFlight),
		tradingSymbolRepository: tradingSymbolRepository,
		indicatorScriptProxy:    indicatorScriptProxy,
		clockProxy:              clockProxy,
		marketCatalogDomain:     marketCatalogDomain,
		maxCandleCount:          maxCandleCount,
	}
}

// CalculateIndicator runs the script over the requested number of finished aggregated candles, answering over what is stored and reporting expected versus used bucket counts.
//
// Results are repeatable only for settled stretches: at the live edge a bucket may count as finished before its last candle is ingested, so callers needing a stable answer should pass a past end time.
func (indicatorCalculationService *IndicatorCalculationService) CalculateIndicator(
	executionContext context.Context, requestDto dto.IndicatorCalculationRequestDto,
) (dto.IndicatorCalculationResultDto, error) {
	// An unregistered symbol reads as the round-the-clock market, matching its behaviour before markets existed.
	registeredSymbol, _, findSymbolError := indicatorCalculationService.tradingSymbolRepository.
		FindBySymbol(executionContext, requestDto.Symbol)
	if findSymbolError != nil {
		return dto.IndicatorCalculationResultDto{}, findSymbolError
	}

	marketDomain := indicatorCalculationService.marketCatalogDomain.MarketOf(registeredSymbol.Market)

	now := indicatorCalculationService.clockProxy.Now()
	calculationDomain, validationError := domains.NewIndicatorCalculationDomain(
		requestDto,
		marketDomain,
		indicatorCalculationService.maxCandleCount,
		now,
	)
	if validationError != nil {
		return dto.IndicatorCalculationResultDto{}, validationError
	}
	if kindError := calculationDomain.RequireSpotParameters(); kindError != nil {
		return dto.IndicatorCalculationResultDto{}, kindError
	}

	sourceKCandles, findError := indicatorCalculationService.summarizedSeriesReader.ReadLatestBuckets(
		executionContext, calculationDomain.SourceReach(), now)
	if findError != nil {
		return dto.IndicatorCalculationResultDto{}, findError
	}

	inputKCandleVos, selectionError := calculationDomain.SelectInputCandles(sourceKCandles)
	if selectionError != nil {
		return dto.IndicatorCalculationResultDto{}, selectionError
	}

	indicatorValues, executionError := indicatorCalculationService.indicatorScriptProxy.Execute(
		executionContext, requestDto.Script, calculationDomain.ResultType(), inputKCandleVos,
		calculationDomain.Parameters())
	if executionError != nil {
		return dto.IndicatorCalculationResultDto{}, executionError
	}

	// Candle open times in script order, so callers can align list values.
	openTimes := make([]time.Time, 0, len(inputKCandleVos))
	for _, inputKCandleVo := range inputKCandleVos {
		openTimes = append(openTimes, time.Unix(inputKCandleVo.OpenTimeUnixSeconds, 0).UTC())
	}

	// Both counts come from the calculation itself.
	return calculationDomain.ToResultDto(openTimes, indicatorValues), nil
}
