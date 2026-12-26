package contractkcandle

import (
	"context"
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type KCandleContractService struct {
	kCandleContractRepository      IKCandleContractRepository
	summarizedSeriesReader         KCandleContractSummarizedSeriesReader
	contractTradingSymbolRegistrar IContractTradingSymbolRegistrar
	now                            func() time.Time
	// roundTheClockMarket sizes merged series with the same bucket arithmetic as spot, since contracts never close.
	roundTheClockMarket market.MarketDomain
	queryMaxResults     int
}

func NewKCandleContractService(
	kCandleContractRepository IKCandleContractRepository,
	kCandleContractSummaryDayRepository IKCandleContractSummaryDayRepository,
	contractTradingSymbolRegistrar IContractTradingSymbolRegistrar,
	now func() time.Time,
	marketCatalogDomain market.MarketCatalogDomain,
	queryMaxResults int,
	summaryFlight *kcandle.KCandleSummaryFlight[KCandleContractSummaryDay],
) *KCandleContractService {
	return &KCandleContractService{
		kCandleContractRepository: kCandleContractRepository,
		summarizedSeriesReader: NewKCandleContractSummarizedSeriesReader(
			kCandleContractRepository, kCandleContractSummaryDayRepository, summaryFlight),
		contractTradingSymbolRegistrar: contractTradingSymbolRegistrar,
		now:                            now,
		roundTheClockMarket:            marketCatalogDomain.MarketOf(string(market.MarketCrypto)),
		queryMaxResults:                queryMaxResults,
	}
}

// GetKCandleContractSeries merges one stretch into a candle per interval bucket, earliest first, using the spot series' interval and size rules.
func (kCandleContractService *KCandleContractService) GetKCandleContractSeries(
	executionContext context.Context, seriesQueryDto kcandle.KCandleSeriesQueryDto,
) (KCandleContractSeriesDto, error) {
	seriesQueryDomain, validationError := kcandle.NewKCandleSeriesQueryDomain(
		seriesQueryDto, kCandleContractService.roundTheClockMarket, kCandleContractService.queryMaxResults)
	if validationError != nil {
		// Re-badged so callers recognise the contract validation sentinel.
		return KCandleContractSeriesDto{}, fmt.Errorf(
			"%w: %w", ErrKCandleContractValidation, validationError)
	}

	sourceCandles, readError := kCandleContractService.summarizedSeriesReader.read(
		executionContext, seriesQueryDomain, kCandleContractService.now())
	if readError != nil {
		return KCandleContractSeriesDto{}, readError
	}

	return NewKCandleContractSeriesDomain(
		seriesQueryDomain.RangeQuery().Symbol(), seriesQueryDomain.Interval(), sourceCandles).ToDto(), nil
}

// SaveKCandleContract upserts a candle by symbol and open time without requiring the symbol to be watched, so hand-placed test data needs no watchlist entry.
func (kCandleContractService *KCandleContractService) SaveKCandleContract(
	executionContext context.Context, writeDto KCandleContractWriteDto,
) (KCandleContractDto, error) {
	contractDomain, validationError := NewKCandleContractDomain(
		writeDto, kCandleContractService.now())
	if validationError != nil {
		return KCandleContractDto{}, validationError
	}

	savedCandle, saveError := kCandleContractService.kCandleContractRepository.Save(
		executionContext, contractDomain.ToEntity())
	if saveError != nil {
		return KCandleContractDto{}, saveError
	}

	// Register the contract as unwatched if not already known so hand-saved candles stay discoverable without scanning k_candle_contracts.
	if registerError := kCandleContractService.contractTradingSymbolRegistrar.RegisterAll(
		executionContext, []tradingsymbol.ContractTradingSymbol{{Symbol: savedCandle.Symbol}}); registerError != nil {
		return KCandleContractDto{}, registerError
	}

	return savedCandle.ToDto(), nil
}

// GetKCandleContractsInRange returns candles in the range, earliest first, refusing ranges over the configured maximum.
func (kCandleContractService *KCandleContractService) GetKCandleContractsInRange(
	executionContext context.Context, queryDto kcandle.KCandleQueryDto,
) ([]KCandleContractDto, error) {
	queryDomain, validationError := kcandle.NewKCandleQueryDomain(queryDto)
	if validationError != nil {
		// The shared query model answers with the spot sentinel; re-badge it or callers report a bad request as a server error.
		return nil, fmt.Errorf("%w: %w", ErrKCandleContractValidation, validationError)
	}

	// Fetching one extra row detects "too many" without a separate count.
	contractCandles, findError := kCandleContractService.kCandleContractRepository.FindInRange(
		executionContext, queryDomain, kCandleContractService.queryMaxResults+1)
	if findError != nil {
		return nil, findError
	}

	if len(contractCandles) > kCandleContractService.queryMaxResults {
		return nil, fmt.Errorf(
			"%w: 時間區間過大，請縮小區間（單次最多 %d 根）",
			ErrKCandleContractValidation, kCandleContractService.queryMaxResults)
	}

	contractCandleDtos := make([]KCandleContractDto, 0, len(contractCandles))
	for _, contractCandle := range contractCandles {
		contractCandleDtos = append(contractCandleDtos, contractCandle.ToDto())
	}

	return contractCandleDtos, nil
}

func (kCandleContractService *KCandleContractService) GetKCandleContract(
	executionContext context.Context, symbol string, openTime time.Time,
) (KCandleContractDto, error) {
	tradingSymbol, symbolError := market.NewTradingSymbolDomain(symbol)
	if symbolError != nil {
		return KCandleContractDto{}, fmt.Errorf(
			"%w: %w", ErrKCandleContractValidation, symbolError)
	}

	contractCandle, findError := kCandleContractService.kCandleContractRepository.FindOne(
		executionContext, tradingSymbol.Value(), openTime.UTC())
	if findError != nil {
		return KCandleContractDto{}, findError
	}

	return contractCandle.ToDto(), nil
}

// GetLatestKCandleContract returns the newest stored candle for the symbol; nothing stored is reported as false rather than an error.
func (kCandleContractService *KCandleContractService) GetLatestKCandleContract(
	executionContext context.Context, symbol string,
) (KCandleContractDto, bool, error) {
	tradingSymbol, symbolError := market.NewTradingSymbolDomain(symbol)
	if symbolError != nil {
		return KCandleContractDto{}, false, fmt.Errorf(
			"%w: %w", ErrKCandleContractValidation, symbolError)
	}

	contractCandles, findError := kCandleContractService.kCandleContractRepository.FindLatest(
		executionContext, tradingSymbol.Value(), 1)
	if findError != nil {
		return KCandleContractDto{}, false, findError
	}

	if len(contractCandles) == 0 {
		return KCandleContractDto{}, false, nil
	}

	return contractCandles[0].ToDto(), true, nil
}

// UpdateKCandleContract replaces the figures of the candle named by the input's symbol and open time.
func (kCandleContractService *KCandleContractService) UpdateKCandleContract(
	executionContext context.Context, writeDto KCandleContractWriteDto,
) (KCandleContractDto, error) {
	contractDomain, validationError := NewKCandleContractDomain(
		writeDto, kCandleContractService.now())
	if validationError != nil {
		return KCandleContractDto{}, validationError
	}

	updatedCandle, updateError := kCandleContractService.kCandleContractRepository.Update(
		executionContext, contractDomain.ToEntity())
	if updateError != nil {
		return KCandleContractDto{}, updateError
	}

	return updatedCandle.ToDto(), nil
}

// DeleteKCandleContract removes one contract candle; the spot candle of the same symbol and minute is untouched.
func (kCandleContractService *KCandleContractService) DeleteKCandleContract(
	executionContext context.Context, symbol string, openTime time.Time,
) error {
	tradingSymbol, symbolError := market.NewTradingSymbolDomain(symbol)
	if symbolError != nil {
		return fmt.Errorf("%w: %w", ErrKCandleContractValidation, symbolError)
	}

	return kCandleContractService.kCandleContractRepository.Delete(
		executionContext, tradingSymbol.Value(), openTime.UTC())
}

type KCandleContractApplication struct {
	kCandleContractService *KCandleContractService
}

func NewKCandleContractApplication(
	kCandleContractService *KCandleContractService,
) *KCandleContractApplication {
	return &KCandleContractApplication{kCandleContractService: kCandleContractService}
}

func (kCandleContractApplication *KCandleContractApplication) SaveKCandleContract(
	executionContext context.Context, writeDto KCandleContractWriteDto,
) (KCandleContractDto, error) {
	return kCandleContractApplication.kCandleContractService.SaveKCandleContract(
		executionContext, writeDto)
}

func (kCandleContractApplication *KCandleContractApplication) GetKCandleContractSeries(
	executionContext context.Context, seriesQueryDto kcandle.KCandleSeriesQueryDto,
) (KCandleContractSeriesDto, error) {
	return kCandleContractApplication.kCandleContractService.GetKCandleContractSeries(
		executionContext, seriesQueryDto)
}

func (kCandleContractApplication *KCandleContractApplication) GetKCandleContractsInRange(
	executionContext context.Context, queryDto kcandle.KCandleQueryDto,
) ([]KCandleContractDto, error) {
	return kCandleContractApplication.kCandleContractService.GetKCandleContractsInRange(
		executionContext, queryDto)
}

func (kCandleContractApplication *KCandleContractApplication) GetKCandleContract(
	executionContext context.Context, symbol string, openTime time.Time,
) (KCandleContractDto, error) {
	return kCandleContractApplication.kCandleContractService.GetKCandleContract(
		executionContext, symbol, openTime)
}

func (kCandleContractApplication *KCandleContractApplication) UpdateKCandleContract(
	executionContext context.Context, writeDto KCandleContractWriteDto,
) (KCandleContractDto, error) {
	return kCandleContractApplication.kCandleContractService.UpdateKCandleContract(
		executionContext, writeDto)
}

func (kCandleContractApplication *KCandleContractApplication) DeleteKCandleContract(
	executionContext context.Context, symbol string, openTime time.Time,
) error {
	return kCandleContractApplication.kCandleContractService.DeleteKCandleContract(
		executionContext, symbol, openTime)
}
