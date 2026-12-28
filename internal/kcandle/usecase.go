package kcandle

import (
	"context"
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type KCandleUseCase struct {
	kCandleRepository      IKCandleRepository
	summarizedSeriesReader KCandleSummarizedSeriesReader
	tradingSymbolReader    ITradingSymbolReader
	tradingSymbolRegistrar ITradingSymbolRegistrar
	now                    func() time.Time
	marketCatalogDomain    market.MarketCatalogDomain
	queryMaxResults        int
}

func NewKCandleUseCase(
	kCandleRepository IKCandleRepository,
	kCandleSummaryDayRepository IKCandleSummaryDayRepository,
	tradingSymbolReader ITradingSymbolReader,
	tradingSymbolRegistrar ITradingSymbolRegistrar,
	now func() time.Time,
	marketCatalogDomain market.MarketCatalogDomain,
	queryMaxResults int,
	summaryFlight *KCandleSummaryFlight[KCandleSummaryDay],
) *KCandleUseCase {
	return &KCandleUseCase{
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
func (kCandleUseCase *KCandleUseCase) SaveKCandle(
	executionContext context.Context, writeDto KCandleWriteDto,
) (KCandleDto, error) {
	kCandleDomain, validationError := NewKCandleDomain(writeDto, kCandleUseCase.now())
	if validationError != nil {
		return KCandleDto{}, validationError
	}

	savedKCandle, saveError := kCandleUseCase.kCandleRepository.Save(executionContext, kCandleDomain.ToEntity())
	if saveError != nil {
		return KCandleDto{}, saveError
	}

	// Register the symbol as unwatched if not already known so hand-saved candles stay discoverable without scanning k_candles.
	if registerError := kCandleUseCase.tradingSymbolRegistrar.RegisterAll(
		executionContext, []tradingsymbol.TradingSymbol{{Symbol: savedKCandle.Symbol}}); registerError != nil {
		return KCandleDto{}, registerError
	}

	return savedKCandle.ToDto(), nil
}

// GetKCandlesInRange returns candles in the range, earliest first, refusing ranges over the configured maximum.
func (kCandleUseCase *KCandleUseCase) GetKCandlesInRange(
	executionContext context.Context, queryDto KCandleQueryDto,
) ([]KCandleDto, error) {
	queryDomain, validationError := NewKCandleQueryDomain(queryDto)
	if validationError != nil {
		return nil, validationError
	}

	kCandles, findError := kCandleUseCase.kCandleRepository.ListInRange(
		executionContext, queryDomain, kCandleUseCase.queryMaxResults+1)
	if findError != nil {
		return nil, findError
	}

	if len(kCandles) > kCandleUseCase.queryMaxResults {
		return nil, fmt.Errorf(
			"%w: 時間區間過大，請縮小區間（單次最多 %d 根）",
			ErrKCandleValidation, kCandleUseCase.queryMaxResults)
	}

	kCandleDtos := make([]KCandleDto, 0, len(kCandles))
	for _, kCandle := range kCandles {
		kCandleDtos = append(kCandleDtos, kCandle.ToDto())
	}

	return kCandleDtos, nil
}

// GetKCandleSeries merges the range into one candle per bucket, earliest first, at the requested or finest displayable interval, refusing too many buckets before reading.
func (kCandleUseCase *KCandleUseCase) GetKCandleSeries(
	executionContext context.Context, seriesQueryDto KCandleSeriesQueryDto,
) (KCandleSeriesDto, error) {
	// The symbol's market sizes the range; an unregistered symbol reads as the round-the-clock market rather than being refused.
	registeredSymbol, _, findSymbolError := kCandleUseCase.tradingSymbolReader.
		FindBySymbol(executionContext, seriesQueryDto.Symbol)
	if findSymbolError != nil {
		return KCandleSeriesDto{}, findSymbolError
	}

	seriesQueryDomain, validationError := NewKCandleSeriesQueryDomain(
		seriesQueryDto,
		kCandleUseCase.marketCatalogDomain.MarketOf(registeredSymbol.Market),
		kCandleUseCase.queryMaxResults,
	)
	if validationError != nil {
		return KCandleSeriesDto{}, validationError
	}

	sourceCandles, readError := kCandleUseCase.summarizedSeriesReader.Read(
		executionContext, seriesQueryDomain, kCandleUseCase.now())
	if readError != nil {
		return KCandleSeriesDto{}, readError
	}

	return seriesQueryDomain.SeriesOf(sourceCandles).ToDto(), nil
}

func (kCandleUseCase *KCandleUseCase) GetKCandle(
	executionContext context.Context, symbol string, openTime time.Time,
) (KCandleDto, error) {
	// No domain model validates the symbol on this path, so it is checked here to report a bad request instead of a server error.
	tradingSymbol, symbolError := market.NewTradingSymbolDomain(symbol)
	if symbolError != nil {
		return KCandleDto{}, fmt.Errorf("%w: %w", ErrKCandleValidation, symbolError)
	}

	kCandle, findError := kCandleUseCase.kCandleRepository.FindBySymbolAndOpenTime(
		executionContext, tradingSymbol.Value(), openTime.UTC())
	if findError != nil {
		return KCandleDto{}, findError
	}

	return kCandle.ToDto(), nil
}

// GetLatestKCandle returns the newest stored candle for the symbol; nothing stored is reported as false rather than an error.
func (kCandleUseCase *KCandleUseCase) GetLatestKCandle(
	executionContext context.Context, symbol string,
) (KCandleDto, bool, error) {
	tradingSymbol, symbolError := market.NewTradingSymbolDomain(symbol)
	if symbolError != nil {
		return KCandleDto{}, false, fmt.Errorf(
			"%w: %w", ErrKCandleValidation, symbolError)
	}

	kCandles, findError := kCandleUseCase.kCandleRepository.ListLatest(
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
func (kCandleUseCase *KCandleUseCase) UpdateKCandle(
	executionContext context.Context, writeDto KCandleWriteDto,
) (KCandleDto, error) {
	kCandleDomain, validationError := NewKCandleDomain(writeDto, kCandleUseCase.now())
	if validationError != nil {
		return KCandleDto{}, validationError
	}

	updatedKCandle, updateError := kCandleUseCase.kCandleRepository.Update(executionContext, kCandleDomain.ToEntity())
	if updateError != nil {
		return KCandleDto{}, updateError
	}

	return updatedKCandle.ToDto(), nil
}

func (kCandleUseCase *KCandleUseCase) DeleteKCandle(
	executionContext context.Context, symbol string, openTime time.Time,
) error {
	tradingSymbol, symbolError := market.NewTradingSymbolDomain(symbol)
	if symbolError != nil {
		return fmt.Errorf("%w: %w", ErrKCandleValidation, symbolError)
	}

	return kCandleUseCase.kCandleRepository.Delete(
		executionContext, tradingSymbol.Value(), openTime.UTC())
}
