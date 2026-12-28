package contractkcandle

import (
	"context"
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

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

// GetContractKCandleSeries merges one stretch into a candle per interval bucket, earliest first, using the spot series' interval and size rules.
func (contractKCandleUseCase *ContractKCandleUseCase) GetContractKCandleSeries(
	executionContext context.Context, seriesQueryDto kcandle.KCandleSeriesQueryDto,
) (ContractKCandleSeriesDto, error) {
	seriesQueryDomain, validationError := kcandle.NewKCandleSeriesQueryDomain(
		seriesQueryDto, contractKCandleUseCase.roundTheClockMarket, contractKCandleUseCase.queryMaxResults)
	if validationError != nil {
		// Re-badged so callers recognise the contract validation sentinel.
		return ContractKCandleSeriesDto{}, fmt.Errorf(
			"%w: %w", ErrContractKCandleValidation, validationError)
	}

	sourceCandles, readError := contractKCandleUseCase.summarizedSeriesReader.Read(
		executionContext, seriesQueryDomain, contractKCandleUseCase.now())
	if readError != nil {
		return ContractKCandleSeriesDto{}, readError
	}

	return NewContractKCandleSeriesDomain(
		seriesQueryDomain.RangeQuery().Symbol(), seriesQueryDomain.Interval(), sourceCandles).ToDto(), nil
}

// SaveContractKCandle upserts a candle by symbol and open time without requiring the symbol to be watched, so hand-placed test data needs no watchlist entry.
func (contractKCandleUseCase *ContractKCandleUseCase) SaveContractKCandle(
	executionContext context.Context, writeDto ContractKCandleWriteDto,
) (ContractKCandleDto, error) {
	contractDomain, validationError := NewContractKCandleDomain(
		writeDto, contractKCandleUseCase.now())
	if validationError != nil {
		return ContractKCandleDto{}, validationError
	}

	savedCandle, saveError := contractKCandleUseCase.contractKCandleRepository.Save(
		executionContext, contractDomain.ToEntity())
	if saveError != nil {
		return ContractKCandleDto{}, saveError
	}

	// Register the contract as unwatched if not already known so hand-saved candles stay discoverable without scanning k_candle_contracts.
	if registerError := contractKCandleUseCase.contractTradingSymbolRegistrar.RegisterAll(
		executionContext, []tradingsymbol.ContractTradingSymbol{{Symbol: savedCandle.Symbol}}); registerError != nil {
		return ContractKCandleDto{}, registerError
	}

	return savedCandle.ToDto(), nil
}

// GetContractKCandlesInRange returns candles in the range, earliest first, refusing ranges over the configured maximum.
func (contractKCandleUseCase *ContractKCandleUseCase) GetContractKCandlesInRange(
	executionContext context.Context, queryDto kcandle.KCandleQueryDto,
) ([]ContractKCandleDto, error) {
	queryDomain, validationError := kcandle.NewKCandleQueryDomain(queryDto)
	if validationError != nil {
		// The shared query model answers with the spot sentinel; re-badge it or callers report a bad request as a server error.
		return nil, fmt.Errorf("%w: %w", ErrContractKCandleValidation, validationError)
	}

	// Fetching one extra row detects "too many" without a separate count.
	contractCandles, findError := contractKCandleUseCase.contractKCandleRepository.ListInRange(
		executionContext, queryDomain, contractKCandleUseCase.queryMaxResults+1)
	if findError != nil {
		return nil, findError
	}

	if len(contractCandles) > contractKCandleUseCase.queryMaxResults {
		return nil, fmt.Errorf(
			"%w: 時間區間過大，請縮小區間（單次最多 %d 根）",
			ErrContractKCandleValidation, contractKCandleUseCase.queryMaxResults)
	}

	contractCandleDtos := make([]ContractKCandleDto, 0, len(contractCandles))
	for _, contractCandle := range contractCandles {
		contractCandleDtos = append(contractCandleDtos, contractCandle.ToDto())
	}

	return contractCandleDtos, nil
}

func (contractKCandleUseCase *ContractKCandleUseCase) GetContractKCandle(
	executionContext context.Context, symbol string, openTime time.Time,
) (ContractKCandleDto, error) {
	tradingSymbol, symbolError := market.NewTradingSymbolDomain(symbol)
	if symbolError != nil {
		return ContractKCandleDto{}, fmt.Errorf(
			"%w: %w", ErrContractKCandleValidation, symbolError)
	}

	contractCandle, findError := contractKCandleUseCase.contractKCandleRepository.FindBySymbolAndOpenTime(
		executionContext, tradingSymbol.Value(), openTime.UTC())
	if findError != nil {
		return ContractKCandleDto{}, findError
	}

	return contractCandle.ToDto(), nil
}

// GetLatestContractKCandle returns the newest stored candle for the symbol; nothing stored is reported as false rather than an error.
func (contractKCandleUseCase *ContractKCandleUseCase) GetLatestContractKCandle(
	executionContext context.Context, symbol string,
) (ContractKCandleDto, bool, error) {
	tradingSymbol, symbolError := market.NewTradingSymbolDomain(symbol)
	if symbolError != nil {
		return ContractKCandleDto{}, false, fmt.Errorf(
			"%w: %w", ErrContractKCandleValidation, symbolError)
	}

	contractCandles, findError := contractKCandleUseCase.contractKCandleRepository.ListLatest(
		executionContext, tradingSymbol.Value(), 1)
	if findError != nil {
		return ContractKCandleDto{}, false, findError
	}

	if len(contractCandles) == 0 {
		return ContractKCandleDto{}, false, nil
	}

	return contractCandles[0].ToDto(), true, nil
}

// UpdateContractKCandle replaces the figures of the candle named by the input's symbol and open time.
func (contractKCandleUseCase *ContractKCandleUseCase) UpdateContractKCandle(
	executionContext context.Context, writeDto ContractKCandleWriteDto,
) (ContractKCandleDto, error) {
	contractDomain, validationError := NewContractKCandleDomain(
		writeDto, contractKCandleUseCase.now())
	if validationError != nil {
		return ContractKCandleDto{}, validationError
	}

	updatedCandle, updateError := contractKCandleUseCase.contractKCandleRepository.Update(
		executionContext, contractDomain.ToEntity())
	if updateError != nil {
		return ContractKCandleDto{}, updateError
	}

	return updatedCandle.ToDto(), nil
}

// DeleteContractKCandle removes one contract candle; the spot candle of the same symbol and minute is untouched.
func (contractKCandleUseCase *ContractKCandleUseCase) DeleteContractKCandle(
	executionContext context.Context, symbol string, openTime time.Time,
) error {
	tradingSymbol, symbolError := market.NewTradingSymbolDomain(symbol)
	if symbolError != nil {
		return fmt.Errorf("%w: %w", ErrContractKCandleValidation, symbolError)
	}

	return contractKCandleUseCase.contractKCandleRepository.Delete(
		executionContext, tradingSymbol.Value(), openTime.UTC())
}
