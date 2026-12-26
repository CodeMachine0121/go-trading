package contractkcandle

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=contractkcandle -self_package=github.com/CodeMachine0121/go-trading/internal/contractkcandle -mock_names=IContractMarketDataProxy=MockContractMarketDataProxy,IKCandleContractHistorySyncRunRepository=MockKCandleContractHistorySyncRunRepository,IKCandleContractRepository=MockKCandleContractRepository,IKCandleContractSummaryDayRepository=MockKCandleContractSummaryDayRepository,IContractTradingSymbolReader=MockContractTradingSymbolReader,IContractTradingSymbolRegistrar=MockContractTradingSymbolRegistrar

// IContractMarketDataProxy hides that a contract candle merges traded figures with mark price (plus paging, pacing and placeholder zeros).
// A minute missing its mark price comes back with it absent rather than dropped, so the domain can reject it and record why; the window's market is ignored.
type IContractMarketDataProxy interface {
	FetchKCandles(
		executionContext context.Context, window market.KCandleFetchWindowVo,
	) ([]ContractMarketKCandleVo, error)
	// FetchAggregatedKCandles reads the venue's own coarse candles, traded figures and mark price only.
	FetchAggregatedKCandles(
		executionContext context.Context, window kcandle.AggregatedKCandleFetchWindowVo,
	) ([]ContractMarketKCandleVo, error)
}

// IKCandleContractHistorySyncRunRepository persists runs before the first fetch, since the row is the only record of work in progress.
type IKCandleContractHistorySyncRunRepository interface {
	Save(
		executionContext context.Context, syncRun KCandleContractHistorySyncRun,
	) (KCandleContractHistorySyncRun, error)
	FindOne(
		executionContext context.Context, id uint,
	) (KCandleContractHistorySyncRun, bool, error)
	CountRunning(executionContext context.Context) (int, error)
	// FailRunningOutside closes running runs whose replica is not among liveReplicaNames, since that replica is gone and so is the fetching.
	FailRunningOutside(
		executionContext context.Context, liveReplicaNames []string, reason string, finishedAt time.Time,
	) (int, error)
}

// IKCandleContractRepository is separate from IKCandleRepository because contract candles require a mark price; instances are venue-bound, so lookups take no market.
type IKCandleContractRepository interface {
	// Save replaces any candle held for the same symbol and open time.
	Save(
		executionContext context.Context, kCandleContract KCandleContract,
	) (KCandleContract, error)
	// SaveAllIfAbsent returns how many were stored, so interrupted syncs can re-run; legacy candles lacking index/premium lines get only those filled in.
	SaveAllIfAbsent(
		executionContext context.Context, kCandleContracts []KCandleContract,
	) (int, error)
	// CountInRange counts only complete candles (both ends included) to decide whether a sync day needs fetching.
	// Minutes the venue lacks mark/index/premium for can never be stored, so such days are harmlessly re-fetched on every sync.
	CountInRange(
		executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
	) (int, error)
	Update(
		executionContext context.Context, kCandleContract KCandleContract,
	) (KCandleContract, error)
	FindOne(
		executionContext context.Context, symbol string, openTime time.Time,
	) (KCandleContract, error)
	FindInRange(
		executionContext context.Context, query kcandle.KCandleQueryDomain, limit int,
	) ([]KCandleContract, error)
	// FindDistinctSymbols returns each symbol with stored candles once, ordered by name.
	FindDistinctSymbols(executionContext context.Context) ([]string, error)
	// FindLatest returns newest first; a backfill uses it to find where to resume.
	FindLatest(
		executionContext context.Context, symbol string, limit int,
	) ([]KCandleContract, error)
	// FindLatestBefore returns candles strictly before cutoffTime, newest first.
	FindLatestBefore(
		executionContext context.Context, symbol string, cutoffTime time.Time, limit int,
	) ([]KCandleContract, error)
	Delete(executionContext context.Context, symbol string, openTime time.Time) error
	// FindPriceExtremesInRange answers the highest high and lowest low with both ends included, without reading every candle.
	FindPriceExtremesInRange(
		executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
	) (kcandle.PriceExtremesVo, error)
	// FindLatestBySymbols returns the newest candle of each symbol that has any; symbols without candles are absent and duplicates count once.
	FindLatestBySymbols(
		executionContext context.Context, symbols []string,
	) ([]KCandleContract, error)
}

type IKCandleContractSummaryDayRepository interface {
	FindDaysInRange(
		executionContext context.Context,
		symbol string,
		interval market.AggregationIntervalVo,
		startTime time.Time,
		endTime time.Time,
	) ([]KCandleContractSummaryDay, error)
	SaveSummarized(
		executionContext context.Context, summaryDay KCandleContractSummaryDay,
	) (bool, error)
}

// IContractTradingSymbolReader tells the contract K candles which contracts are followed and whether one is registered.
type IContractTradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the contract.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error)
	FindWatched(executionContext context.Context) ([]tradingsymbol.ContractTradingSymbol, error)
}

// IContractTradingSymbolRegistrar makes a contract whose K candle was saved by hand known to the system.
type IContractTradingSymbolRegistrar interface {
	// RegisterAll leaves contracts that are already registered as they are.
	RegisterAll(executionContext context.Context, contractTradingSymbols []tradingsymbol.ContractTradingSymbol) error
}
