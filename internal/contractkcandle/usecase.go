package contractkcandle

import (
	"context"
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// ContractKCandleUseCase reads and edits stored contract candles; fetching them belongs to
// ContractKCandleIngestionUseCase.
type ContractKCandleUseCase struct {
	contractKCandleRepository      IContractKCandleRepository
	summarizedSeriesReader         ContractKCandleSummarizedSeriesReader
	contractTradingSymbolRegistrar IContractTradingSymbolRegistrar
	now                            func() time.Time
	// roundTheClockMarket sizes merged series with the same bucket arithmetic as spot, since contracts never close.
	roundTheClockMarket market.MarketDomain
	queryMaxResults     int
}

func NewContractKCandleUseCase(
	contractKCandleRepository IContractKCandleRepository,
	contractKCandleSummaryDayRepository IContractKCandleSummaryDayRepository,
	contractTradingSymbolRegistrar IContractTradingSymbolRegistrar,
	now func() time.Time,
	marketCatalogDomain market.MarketCatalogDomain,
	queryMaxResults int,
	summaryFlight *kcandle.KCandleSummaryFlight[ContractKCandleSummaryDay],
) *ContractKCandleUseCase {
	return &ContractKCandleUseCase{
		contractKCandleRepository: contractKCandleRepository,
		summarizedSeriesReader: NewContractKCandleSummarizedSeriesReader(
			contractKCandleRepository, contractKCandleSummaryDayRepository, summaryFlight),
		contractTradingSymbolRegistrar: contractTradingSymbolRegistrar,
		now:                            now,
		roundTheClockMarket:            marketCatalogDomain.MarketOf(string(market.MarketCrypto)),
		queryMaxResults:                queryMaxResults,
	}
}

// GetSeries merges one stretch into a candle per interval bucket, earliest first, using the spot series' interval and
// size rules.
func (u *ContractKCandleUseCase) GetSeries(
	ctx context.Context, seriesQueryDto kcandle.KCandleSeriesQueryDto,
) (ContractKCandleSeriesDto, error) {
	seriesQueryDomain, err := kcandle.NewKCandleSeriesQueryDomain(
		seriesQueryDto, u.roundTheClockMarket, u.queryMaxResults)
	if err != nil {
		// Re-badged so callers recognise the contract validation sentinel.
		return ContractKCandleSeriesDto{}, fmt.Errorf(
			"%w: %w", ErrContractKCandleValidation, err)
	}

	sourceCandles, err := u.summarizedSeriesReader.Read(
		ctx, seriesQueryDomain, u.now())
	if err != nil {
		return ContractKCandleSeriesDto{}, err
	}

	return NewContractKCandleSeriesDomain(
		seriesQueryDomain.RangeQuery().Symbol(), seriesQueryDomain.Interval(), sourceCandles).ToDto(), nil
}

// Save upserts a candle by symbol and open time without requiring the symbol to be watched, so hand-placed test data
// needs no watchlist entry.
func (u *ContractKCandleUseCase) Save(
	ctx context.Context, writeDto ContractKCandleWriteDto,
) (ContractKCandleDto, error) {
	contractDomain, err := NewContractKCandleDomain(
		writeDto, u.now())
	if err != nil {
		return ContractKCandleDto{}, err
	}

	savedCandle, err := u.contractKCandleRepository.Save(
		ctx, contractDomain.ToEntity())
	if err != nil {
		return ContractKCandleDto{}, err
	}

	// Register the contract as unwatched if not already known so hand-saved candles stay discoverable without scanning
	// k_candle_contracts.
	if registerError := u.contractTradingSymbolRegistrar.RegisterAll(
		ctx, []tradingsymbol.ContractTradingSymbol{{Symbol: savedCandle.Symbol}}); registerError != nil {
		return ContractKCandleDto{}, registerError
	}

	return savedCandle.ToDto(), nil
}

// ListInRange returns candles in the range, earliest first, refusing ranges over the configured maximum.
func (u *ContractKCandleUseCase) ListInRange(
	ctx context.Context, queryDto kcandle.KCandleQueryDto,
) ([]ContractKCandleDto, error) {
	queryDomain, err := kcandle.NewKCandleQueryDomain(queryDto)
	if err != nil {
		// The shared query model answers with the spot sentinel; re-badge it or callers report a bad request as a
		// server error.
		return nil, fmt.Errorf("%w: %w", ErrContractKCandleValidation, err)
	}

	// Fetching one extra row detects "too many" without a separate count.
	contractCandles, err := u.contractKCandleRepository.ListInRange(
		ctx, queryDomain, u.queryMaxResults+1)
	if err != nil {
		return nil, err
	}

	if len(contractCandles) > u.queryMaxResults {
		return nil, fmt.Errorf(
			"%w: 時間區間過大，請縮小區間（單次最多 %d 根）",
			ErrContractKCandleValidation, u.queryMaxResults)
	}

	contractCandleDtos := make([]ContractKCandleDto, 0, len(contractCandles))
	for _, contractCandle := range contractCandles {
		contractCandleDtos = append(contractCandleDtos, contractCandle.ToDto())
	}

	return contractCandleDtos, nil
}

func (u *ContractKCandleUseCase) Get(
	ctx context.Context, symbol string, openTime time.Time,
) (ContractKCandleDto, error) {
	tradingSymbol, err := market.NewTradingSymbolDomain(symbol)
	if err != nil {
		return ContractKCandleDto{}, fmt.Errorf(
			"%w: %w", ErrContractKCandleValidation, err)
	}

	contractCandle, err := u.contractKCandleRepository.FindBySymbolAndOpenTime(
		ctx, tradingSymbol.Value(), openTime.UTC())
	if err != nil {
		return ContractKCandleDto{}, err
	}

	return contractCandle.ToDto(), nil
}

// GetLatest returns the newest stored candle for the symbol; nothing stored is reported as false rather than an error.
func (u *ContractKCandleUseCase) GetLatest(
	ctx context.Context, symbol string,
) (ContractKCandleDto, bool, error) {
	tradingSymbol, err := market.NewTradingSymbolDomain(symbol)
	if err != nil {
		return ContractKCandleDto{}, false, fmt.Errorf(
			"%w: %w", ErrContractKCandleValidation, err)
	}

	contractCandles, err := u.contractKCandleRepository.ListLatest(
		ctx, tradingSymbol.Value(), 1)
	if err != nil {
		return ContractKCandleDto{}, false, err
	}

	if len(contractCandles) == 0 {
		return ContractKCandleDto{}, false, nil
	}

	return contractCandles[0].ToDto(), true, nil
}

// Update replaces the figures of the candle named by the input's symbol and open time.
func (u *ContractKCandleUseCase) Update(
	ctx context.Context, writeDto ContractKCandleWriteDto,
) (ContractKCandleDto, error) {
	contractDomain, err := NewContractKCandleDomain(
		writeDto, u.now())
	if err != nil {
		return ContractKCandleDto{}, err
	}

	updatedCandle, err := u.contractKCandleRepository.Update(
		ctx, contractDomain.ToEntity())
	if err != nil {
		return ContractKCandleDto{}, err
	}

	return updatedCandle.ToDto(), nil
}

// Delete removes one contract candle; the spot candle of the same symbol and minute is untouched.
func (u *ContractKCandleUseCase) Delete(
	ctx context.Context, symbol string, openTime time.Time,
) error {
	tradingSymbol, err := market.NewTradingSymbolDomain(symbol)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrContractKCandleValidation, err)
	}

	return u.contractKCandleRepository.Delete(
		ctx, tradingSymbol.Value(), openTime.UTC())
}
