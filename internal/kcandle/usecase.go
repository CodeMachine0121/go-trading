package kcandle

import (
	"context"
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type KCandleService struct {
	kCandleRepository      IKCandleRepository
	summarizedSeriesReader KCandleSummarizedSeriesReader
	tradingSymbolReader    ITradingSymbolReader
	tradingSymbolRegistrar ITradingSymbolRegistrar
	now                    func() time.Time
	marketCatalogDomain    market.MarketCatalogDomain
	queryMaxResults        int
}

func NewKCandleService(
	kCandleRepository IKCandleRepository,
	kCandleSummaryDayRepository IKCandleSummaryDayRepository,
	tradingSymbolReader ITradingSymbolReader,
	tradingSymbolRegistrar ITradingSymbolRegistrar,
	now func() time.Time,
	marketCatalogDomain market.MarketCatalogDomain,
	queryMaxResults int,
	summaryFlight *KCandleSummaryFlight[KCandleSummaryDay],
) *KCandleService {
	return &KCandleService{
		kCandleRepository: kCandleRepository,
		summarizedSeriesReader: NewKCandleSummarizedSeriesReader(
			kCandleRepository, kCandleSummaryDayRepository, summaryFlight),
		tradingSymbolReader:    tradingSymbolReader,
		tradingSymbolRegistrar: tradingSymbolRegistrar,
		now:                    now,
		marketCatalogDomain:    marketCatalogDomain,
		queryMaxResults:        queryMaxResults,
	}
}

// SaveKCandle upserts one K candle by trading symbol and open time.
func (kCandleService *KCandleService) SaveKCandle(
	executionContext context.Context, writeDto KCandleWriteDto,
) (KCandleDto, error) {
	kCandleDomain, validationError := NewKCandleDomain(writeDto, kCandleService.now())
	if validationError != nil {
		return KCandleDto{}, validationError
	}

	savedKCandle, saveError := kCandleService.kCandleRepository.Save(executionContext, kCandleDomain.ToEntity())
	if saveError != nil {
		return KCandleDto{}, saveError
	}

	// Register the symbol as unwatched if not already known so hand-saved candles stay discoverable without scanning k_candles.
	if registerError := kCandleService.tradingSymbolRegistrar.RegisterAll(
		executionContext, []tradingsymbol.TradingSymbol{{Symbol: savedKCandle.Symbol}}); registerError != nil {
		return KCandleDto{}, registerError
	}

	return savedKCandle.ToDto(), nil
}

// GetKCandlesInRange returns candles in the range, earliest first, refusing ranges over the configured maximum.
func (kCandleService *KCandleService) GetKCandlesInRange(
	executionContext context.Context, queryDto KCandleQueryDto,
) ([]KCandleDto, error) {
	queryDomain, validationError := NewKCandleQueryDomain(queryDto)
	if validationError != nil {
		return nil, validationError
	}

	kCandles, findError := kCandleService.kCandleRepository.FindInRange(
		executionContext, queryDomain, kCandleService.queryMaxResults+1)
	if findError != nil {
		return nil, findError
	}

	if len(kCandles) > kCandleService.queryMaxResults {
		return nil, fmt.Errorf(
			"%w: 時間區間過大，請縮小區間（單次最多 %d 根）",
			ErrKCandleValidation, kCandleService.queryMaxResults)
	}

	kCandleDtos := make([]KCandleDto, 0, len(kCandles))
	for _, kCandle := range kCandles {
		kCandleDtos = append(kCandleDtos, kCandle.ToDto())
	}

	return kCandleDtos, nil
}

// GetKCandleSeries merges the range into one candle per bucket, earliest first, at the requested or finest displayable interval, refusing too many buckets before reading.
func (kCandleService *KCandleService) GetKCandleSeries(
	executionContext context.Context, seriesQueryDto KCandleSeriesQueryDto,
) (KCandleSeriesDto, error) {
	// The symbol's market sizes the range; an unregistered symbol reads as the round-the-clock market rather than being refused.
	registeredSymbol, _, findSymbolError := kCandleService.tradingSymbolReader.
		FindBySymbol(executionContext, seriesQueryDto.Symbol)
	if findSymbolError != nil {
		return KCandleSeriesDto{}, findSymbolError
	}

	seriesQueryDomain, validationError := NewKCandleSeriesQueryDomain(
		seriesQueryDto,
		kCandleService.marketCatalogDomain.MarketOf(registeredSymbol.Market),
		kCandleService.queryMaxResults,
	)
	if validationError != nil {
		return KCandleSeriesDto{}, validationError
	}

	sourceCandles, readError := kCandleService.summarizedSeriesReader.read(
		executionContext, seriesQueryDomain, kCandleService.now())
	if readError != nil {
		return KCandleSeriesDto{}, readError
	}

	return seriesQueryDomain.SeriesOf(sourceCandles).ToDto(), nil
}

func (kCandleService *KCandleService) GetKCandle(
	executionContext context.Context, symbol string, openTime time.Time,
) (KCandleDto, error) {
	// No domain model validates the symbol on this path, so it is checked here to report a bad request instead of a server error.
	tradingSymbol, symbolError := market.NewTradingSymbolDomain(symbol)
	if symbolError != nil {
		return KCandleDto{}, fmt.Errorf("%w: %w", ErrKCandleValidation, symbolError)
	}

	kCandle, findError := kCandleService.kCandleRepository.FindOne(
		executionContext, tradingSymbol.Value(), openTime.UTC())
	if findError != nil {
		return KCandleDto{}, findError
	}

	return kCandle.ToDto(), nil
}

// GetLatestKCandle returns the newest stored candle for the symbol; nothing stored is reported as false rather than an error.
func (kCandleService *KCandleService) GetLatestKCandle(
	executionContext context.Context, symbol string,
) (KCandleDto, bool, error) {
	tradingSymbol, symbolError := market.NewTradingSymbolDomain(symbol)
	if symbolError != nil {
		return KCandleDto{}, false, fmt.Errorf(
			"%w: %w", ErrKCandleValidation, symbolError)
	}

	kCandles, findError := kCandleService.kCandleRepository.FindLatest(
		executionContext, tradingSymbol.Value(), 1)
	if findError != nil {
		return KCandleDto{}, false, findError
	}

	if len(kCandles) == 0 {
		return KCandleDto{}, false, nil
	}

	return kCandles[0].ToDto(), true, nil
}

// UpdateKCandle replaces the figures of the candle named by the input's symbol and open time.
func (kCandleService *KCandleService) UpdateKCandle(
	executionContext context.Context, writeDto KCandleWriteDto,
) (KCandleDto, error) {
	kCandleDomain, validationError := NewKCandleDomain(writeDto, kCandleService.now())
	if validationError != nil {
		return KCandleDto{}, validationError
	}

	updatedKCandle, updateError := kCandleService.kCandleRepository.Update(executionContext, kCandleDomain.ToEntity())
	if updateError != nil {
		return KCandleDto{}, updateError
	}

	return updatedKCandle.ToDto(), nil
}

func (kCandleService *KCandleService) DeleteKCandle(
	executionContext context.Context, symbol string, openTime time.Time,
) error {
	tradingSymbol, symbolError := market.NewTradingSymbolDomain(symbol)
	if symbolError != nil {
		return fmt.Errorf("%w: %w", ErrKCandleValidation, symbolError)
	}

	return kCandleService.kCandleRepository.Delete(
		executionContext, tradingSymbol.Value(), openTime.UTC())
}

type KCandleApplication struct {
	kCandleService *KCandleService
}

func NewKCandleApplication(kCandleService *KCandleService) *KCandleApplication {
	return &KCandleApplication{kCandleService: kCandleService}
}

func (kCandleApplication *KCandleApplication) SaveKCandle(
	executionContext context.Context, writeDto KCandleWriteDto,
) (KCandleDto, error) {
	return kCandleApplication.kCandleService.SaveKCandle(executionContext, writeDto)
}

func (kCandleApplication *KCandleApplication) GetKCandlesInRange(
	executionContext context.Context, queryDto KCandleQueryDto,
) ([]KCandleDto, error) {
	return kCandleApplication.kCandleService.GetKCandlesInRange(executionContext, queryDto)
}

func (kCandleApplication *KCandleApplication) GetKCandleSeries(
	executionContext context.Context, seriesQueryDto KCandleSeriesQueryDto,
) (KCandleSeriesDto, error) {
	return kCandleApplication.kCandleService.GetKCandleSeries(executionContext, seriesQueryDto)
}

func (kCandleApplication *KCandleApplication) GetKCandle(
	executionContext context.Context, symbol string, openTime time.Time,
) (KCandleDto, error) {
	return kCandleApplication.kCandleService.GetKCandle(executionContext, symbol, openTime)
}

func (kCandleApplication *KCandleApplication) UpdateKCandle(
	executionContext context.Context, writeDto KCandleWriteDto,
) (KCandleDto, error) {
	return kCandleApplication.kCandleService.UpdateKCandle(executionContext, writeDto)
}

func (kCandleApplication *KCandleApplication) DeleteKCandle(
	executionContext context.Context, symbol string, openTime time.Time,
) error {
	return kCandleApplication.kCandleService.DeleteKCandle(executionContext, symbol, openTime)
}
