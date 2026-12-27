package kcandle

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=kcandle -self_package=github.com/CodeMachine0121/go-trading/internal/kcandle -mock_names=IKCandleRepository=MockKCandleRepository,IKCandleSummaryDayRepository=MockKCandleSummaryDayRepository,IKCandleHistorySyncRunRepository=MockKCandleHistorySyncRunRepository,IMarketDataProxy=MockMarketDataProxy,ITradingSymbolReader=MockTradingSymbolReader,ITradingSymbolRegistrar=MockTradingSymbolRegistrar -exclude_interfaces=IOpenedCandle,ISummaryDay,ISummarizedCandleRepository,ISummaryDayRepository,IReportedKCandle,IReportedKCandleSource,IIngestedCandleRepository,IHistorySyncRunDomain,IHistorySyncRunRepository

// IKCandleRepository stores K candles; Save overwrites any candle with the same symbol and open time.
type IKCandleRepository interface {
	Save(executionContext context.Context, kCandle KCandle) (KCandle, error)
	// SaveAllIfAbsent batch-inserts only missing candles and returns how many were stored, never touching held ones (unlike Save, which replaces forming candles).
	// Batching exists because history is fetched a day (1000+ candles) at a time; an empty batch is a valid no-op.
	SaveAllIfAbsent(executionContext context.Context, kCandles []KCandle) (int, error)
	// CountInRange includes both ends; a sync compares it with the expected count to skip already-complete days.
	CountInRange(
		executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
	) (int, error)
	Update(executionContext context.Context, kCandle KCandle) (KCandle, error)
	FindOne(executionContext context.Context, symbol string, openTime time.Time) (KCandle, error)
	FindInRange(
		executionContext context.Context, query KCandleQueryDomain, limit int,
	) ([]KCandle, error)
	// FindDistinctSymbols returns each symbol with stored candles once, ordered by name.
	FindDistinctSymbols(executionContext context.Context) ([]string, error)
	// FindLatest returns newest first, the opposite order to FindInRange.
	FindLatest(executionContext context.Context, symbol string, limit int) ([]KCandle, error)
	// FindPriceExtremesInRange is the highest high and lowest low in the range, Has false when no candle falls in it.
	FindPriceExtremesInRange(
		executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
	) (PriceExtremesVo, error)
	// FindLatestBefore returns candles strictly before cutoffTime, newest first.
	FindLatestBefore(
		executionContext context.Context, symbol string, cutoffTime time.Time, limit int,
	) ([]KCandle, error)
	Delete(executionContext context.Context, symbol string, openTime time.Time) error
	// FindLatestBySymbols returns the newest candle of each symbol that has any; symbols without candles are absent and duplicates count once.
	FindLatestBySymbols(executionContext context.Context, symbols []string) ([]KCandle, error)
}

// IKCandleSummaryDayRepository keeps spot summaries a whole UTC day at a time; minute writes invalidate a day on their own, inside the same transaction.
type IKCandleSummaryDayRepository interface {
	// FindDaysInRange reads day states and their summaries from one snapshot, so an invalidation cannot strip a summarized day of its summaries mid-read.
	FindDaysInRange(
		executionContext context.Context,
		symbol string,
		interval market.AggregationIntervalVo,
		startTime time.Time,
		endTime time.Time,
	) ([]KCandleSummaryDay, error)
	// SaveSummarized stores nothing and reports false once the day's revision moved past the one it was merged at.
	SaveSummarized(executionContext context.Context, summaryDay KCandleSummaryDay) (bool, error)
}

// IOpenedCandle is a stored K candle of any market, asked only when it opened.
type IOpenedCandle interface {
	OpenedAt() time.Time
}

// ISummaryDay is a stored day of summaries of any market, handed over with its summaries in the shape of that market's
// stored minutes.
type ISummaryDay[Candle IOpenedCandle] interface {
	ToDomain() SummarizedDayDomain[Candle]
}

// ISummarizedCandleRepository is the part of a market's K candle storage that reading a series needs.
type ISummarizedCandleRepository[Candle IOpenedCandle] interface {
	FindInRange(executionContext context.Context, query KCandleQueryDomain, limit int) ([]Candle, error)
	// FindLatestBefore returns candles strictly before cutoffTime, newest first.
	FindLatestBefore(
		executionContext context.Context, symbol string, cutoffTime time.Time, limit int,
	) ([]Candle, error)
}

// ISummaryDayRepository is a market's stored days of summaries, under the promises of IKCandleSummaryDayRepository.
type ISummaryDayRepository[SummaryDay any] interface {
	FindDaysInRange(
		executionContext context.Context,
		symbol string,
		interval market.AggregationIntervalVo,
		startTime time.Time,
		endTime time.Time,
	) ([]SummaryDay, error)
	SaveSummarized(executionContext context.Context, summaryDay SummaryDay) (bool, error)
}

// IReportedKCandle is a K candle as some market's source reported it, turned into that market's stored candle.
type IReportedKCandle[Candle IOpenedCandle] interface {
	OpenedAt() time.Time
	// ToStoredCandle refuses a candle that breaks its market's rules as of currentTime.
	ToStoredCandle(currentTime time.Time) (Candle, error)
}

// IReportedKCandleSource fetches one window of a market's K candles as its source reports them.
type IReportedKCandleSource[Reported any] interface {
	FetchKCandles(executionContext context.Context, window market.KCandleFetchWindowVo) ([]Reported, error)
}

// IIngestedCandleRepository is the part of a market's K candle storage that fetching needs, under the promises of
// IKCandleRepository.
type IIngestedCandleRepository[Candle IOpenedCandle] interface {
	Save(executionContext context.Context, candle Candle) (Candle, error)
	SaveAllIfAbsent(executionContext context.Context, candles []Candle) (int, error)
	CountInRange(
		executionContext context.Context, symbol string, startTime time.Time, endTime time.Time,
	) (int, error)
	FindLatest(executionContext context.Context, symbol string, limit int) ([]Candle, error)
}

// IKCandleHistorySyncRunRepository persists runs before fetching and updates them as they go, since syncs outlive the request that started them.
type IKCandleHistorySyncRunRepository interface {
	Save(
		executionContext context.Context, syncRun KCandleHistorySyncRun,
	) (KCandleHistorySyncRun, error)
	FindOne(
		executionContext context.Context, id uint,
	) (KCandleHistorySyncRun, bool, error)
	// CountRunning is the source of truth for the concurrency limit, since runs live only as rows.
	CountRunning(executionContext context.Context) (int, error)
	// FailRunningOutside marks running runs failed whose replica is not among liveReplicaNames, since that replica is gone and so is the fetching.
	FailRunningOutside(
		executionContext context.Context, liveReplicaNames []string, reason string, finishedAt time.Time,
	) (int, error)
}

// IHistorySyncRunDomain is one market's history sync under way, told as the row that market keeps of it.
type IHistorySyncRunDomain[Run any] interface {
	ID() uint
	// InProgress is the row with the progress made so far.
	InProgress() Run
	Ended(ending KCandleHistorySyncEndingVo) Run
}

// IHistorySyncRunRepository is a market's history sync runs, under the promises of IKCandleHistorySyncRunRepository.
type IHistorySyncRunRepository[Run any] interface {
	Save(executionContext context.Context, syncRun Run) (Run, error)
	FindOne(executionContext context.Context, id uint) (Run, bool, error)
	CountRunning(executionContext context.Context) (int, error)
	FailRunningOutside(
		executionContext context.Context, liveReplicaNames []string, reason string, finishedAt time.Time,
	) (int, error)
}

// IMarketDataProxy fetches K candles for one window, hiding the source's address, symbol spelling, wire format, paging and timeouts.
type IMarketDataProxy interface {
	FetchKCandles(
		executionContext context.Context, window market.KCandleFetchWindowVo,
	) ([]MarketKCandleVo, error)
}

// ITradingSymbolReader tells the K candles which market a symbol trades on and which symbols are followed.
type ITradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the symbol.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error)
	FindWatched(executionContext context.Context) ([]tradingsymbol.TradingSymbol, error)
}

// ITradingSymbolRegistrar makes a symbol whose K candle was saved by hand known to the system.
type ITradingSymbolRegistrar interface {
	// RegisterAll leaves symbols that are already registered as they are.
	RegisterAll(executionContext context.Context, tradingSymbols []tradingsymbol.TradingSymbol) error
}
