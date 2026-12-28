package kcandle

import (
	"context"
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// KCandleUseCase reads and edits stored spot candles; fetching them belongs to KCandleIngestionUseCase.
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

// Save upserts one K candle by trading symbol and open time.
func (u *KCandleUseCase) Save(
	ctx context.Context, writeDto KCandleWriteDto,
) (KCandleDto, error) {
	kCandleDomain, err := NewKCandleDomain(writeDto, u.now())
	if err != nil {
		return KCandleDto{}, err
	}

	savedKCandle, err := u.kCandleRepository.Save(ctx, kCandleDomain.ToEntity())
	if err != nil {
		return KCandleDto{}, err
	}

	// Register the symbol as unwatched if not already known so hand-saved candles stay discoverable without scanning
	// k_candles.
	if registerError := u.tradingSymbolRegistrar.RegisterAll(
		ctx, []tradingsymbol.TradingSymbol{{Symbol: savedKCandle.Symbol}}); registerError != nil {
		return KCandleDto{}, registerError
	}

	return savedKCandle.ToDto(), nil
}

// ListInRange returns candles in the range, earliest first, refusing ranges over the configured maximum.
func (u *KCandleUseCase) ListInRange(
	ctx context.Context, queryDto KCandleQueryDto,
) ([]KCandleDto, error) {
	queryDomain, err := NewKCandleQueryDomain(queryDto)
	if err != nil {
		return nil, err
	}

	kCandles, err := u.kCandleRepository.ListInRange(
		ctx, queryDomain, u.queryMaxResults+1)
	if err != nil {
		return nil, err
	}

	if len(kCandles) > u.queryMaxResults {
		return nil, fmt.Errorf(
			"%w: 時間區間過大，請縮小區間（單次最多 %d 根）",
			ErrKCandleValidation, u.queryMaxResults)
	}

	kCandleDtos := make([]KCandleDto, 0, len(kCandles))
	for _, kCandle := range kCandles {
		kCandleDtos = append(kCandleDtos, kCandle.ToDto())
	}

	return kCandleDtos, nil
}

// GetSeries merges the range into one candle per bucket, earliest first, at the requested or finest displayable
// interval, refusing too many buckets before reading.
func (u *KCandleUseCase) GetSeries(
	ctx context.Context, seriesQueryDto KCandleSeriesQueryDto,
) (KCandleSeriesDto, error) {
	// The symbol's market sizes the range; an unregistered symbol reads as the round-the-clock market rather than being
	// refused.
	registeredSymbol, _, err := u.tradingSymbolReader.
		FindBySymbol(ctx, seriesQueryDto.Symbol)
	if err != nil {
		return KCandleSeriesDto{}, err
	}

	seriesQueryDomain, err := NewKCandleSeriesQueryDomain(
		seriesQueryDto,
		u.marketCatalogDomain.MarketOf(registeredSymbol.Market),
		u.queryMaxResults,
	)
	if err != nil {
		return KCandleSeriesDto{}, err
	}

	sourceCandles, err := u.summarizedSeriesReader.Read(
		ctx, seriesQueryDomain, u.now())
	if err != nil {
		return KCandleSeriesDto{}, err
	}

	return seriesQueryDomain.SeriesOf(sourceCandles).ToDto(), nil
}

func (u *KCandleUseCase) Get(
	ctx context.Context, symbol string, openTime time.Time,
) (KCandleDto, error) {
	// No domain model validates the symbol on this path, so it is checked here to report a bad request instead of a
	// server error.
	tradingSymbol, err := market.NewTradingSymbolDomain(symbol)
	if err != nil {
		return KCandleDto{}, fmt.Errorf("%w: %w", ErrKCandleValidation, err)
	}

	kCandle, err := u.kCandleRepository.FindBySymbolAndOpenTime(
		ctx, tradingSymbol.Value(), openTime.UTC())
	if err != nil {
		return KCandleDto{}, err
	}

	return kCandle.ToDto(), nil
}

// GetLatest returns the newest stored candle for the symbol; nothing stored is reported as false rather than an error.
func (u *KCandleUseCase) GetLatest(
	ctx context.Context, symbol string,
) (KCandleDto, bool, error) {
	tradingSymbol, err := market.NewTradingSymbolDomain(symbol)
	if err != nil {
		return KCandleDto{}, false, fmt.Errorf(
			"%w: %w", ErrKCandleValidation, err)
	}

	kCandles, err := u.kCandleRepository.ListLatest(
		ctx, tradingSymbol.Value(), 1)
	if err != nil {
		return KCandleDto{}, false, err
	}

	if len(kCandles) == 0 {
		return KCandleDto{}, false, nil
	}

	return kCandles[0].ToDto(), true, nil
}

// Update replaces the figures of the candle named by the input's symbol and open time.
func (u *KCandleUseCase) Update(
	ctx context.Context, writeDto KCandleWriteDto,
) (KCandleDto, error) {
	kCandleDomain, err := NewKCandleDomain(writeDto, u.now())
	if err != nil {
		return KCandleDto{}, err
	}

	updatedKCandle, err := u.kCandleRepository.Update(ctx, kCandleDomain.ToEntity())
	if err != nil {
		return KCandleDto{}, err
	}

	return updatedKCandle.ToDto(), nil
}

func (u *KCandleUseCase) Delete(
	ctx context.Context, symbol string, openTime time.Time,
) error {
	tradingSymbol, err := market.NewTradingSymbolDomain(symbol)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrKCandleValidation, err)
	}

	return u.kCandleRepository.Delete(
		ctx, tradingSymbol.Value(), openTime.UTC())
}
