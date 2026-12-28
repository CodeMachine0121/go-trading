package contractkcandle

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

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

// IContractKCandleHistorySyncRunRepository persists runs before the first fetch, since the row is the only record of work in progress.
type IContractKCandleHistorySyncRunRepository interface {
	Save(
		executionContext context.Context, syncRun ContractKCandleHistorySyncRun,
	) (ContractKCandleHistorySyncRun, error)
	FindByID(
		executionContext context.Context, id uint,
	) (ContractKCandleHistorySyncRun, bool, error)
	CountRunning(executionContext context.Context) (int, error)
	// FailRunningOutside closes running runs whose replica is not among liveReplicaNames, since that replica is gone and so is the fetching.
	FailRunningOutside(
		executionContext context.Context, liveReplicaNames []string, reason string, finishedAt time.Time,
	) (int, error)
}

// IContractKCandleRepository is separate from IKCandleRepository because contract candles require a mark price; instances are venue-bound, so lookups take no market.
type IContractKCandleRepository interface {
	// Save replaces any candle held for the same symbol and open time.
	Save(
		executionContext context.Context, contractKCandle ContractKCandle,
	) (ContractKCandle, error)
	// SaveAllIfAbsent returns how many were stored, so interrupted syncs can re-run; legacy candles lacking index/premium lines get only those filled in.
	SaveAllIfAbsent(
		executionContext context.Context, contractKCandles []ContractKCandle,
	) (int, error)
	// CountInRange counts only complete candles (both ends included) to decide whether a sync day needs fetching.
	// Minutes the venue lacks mark/index/premium for can never be stored, so such days are harmlessly re-fetched on every sync.
	CountInRange(
		executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
	) (int, error)
	Update(
		executionContext context.Context, contractKCandle ContractKCandle,
	) (ContractKCandle, error)
	FindBySymbolAndOpenTime(
		executionContext context.Context, symbol string, openTime time.Time,
	) (ContractKCandle, error)
	ListInRange(
		executionContext context.Context, query kcandle.KCandleQueryDomain, limit int,
	) ([]ContractKCandle, error)
	// ListDistinctSymbols returns each symbol with stored candles once, ordered by name.
	ListDistinctSymbols(executionContext context.Context) ([]string, error)
	// ListLatest returns newest first; a backfill uses it to find where to resume.
	ListLatest(
		executionContext context.Context, symbol string, limit int,
	) ([]ContractKCandle, error)
	// ListLatestBefore returns candles strictly before cutoffTime, newest first.
	ListLatestBefore(
		executionContext context.Context, symbol string, cutoffTime time.Time, limit int,
	) ([]ContractKCandle, error)
	Delete(executionContext context.Context, symbol string, openTime time.Time) error
	// FindPriceExtremesInRange answers the highest high and lowest low with both ends included, without reading every candle.
	FindPriceExtremesInRange(
		executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
	) (kcandle.PriceExtremesVo, error)
	// ListLatestBySymbols returns the newest candle of each symbol that has any; symbols without candles are absent and duplicates count once.
	ListLatestBySymbols(
		executionContext context.Context, symbols []string,
	) ([]ContractKCandle, error)
}

type IContractKCandleSummaryDayRepository interface {
	ListDaysInRange(
		executionContext context.Context,
		symbol string,
		interval market.AggregationIntervalVo,
		startTime time.Time,
		endTime time.Time,
	) ([]ContractKCandleSummaryDay, error)
	SaveSummarized(
		executionContext context.Context, summaryDay ContractKCandleSummaryDay,
	) (bool, error)
}

// IContractTradingSymbolReader tells the contract K candles which contracts are followed and whether one is registered.
type IContractTradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the contract.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error)
	ListWatched(executionContext context.Context) ([]tradingsymbol.ContractTradingSymbol, error)
}

// IContractTradingSymbolRegistrar makes a contract whose K candle was saved by hand known to the system.
type IContractTradingSymbolRegistrar interface {
	// RegisterAll leaves contracts that are already registered as they are.
	RegisterAll(executionContext context.Context, contractTradingSymbols []tradingsymbol.ContractTradingSymbol) error
}
