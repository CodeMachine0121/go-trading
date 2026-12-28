package kcandle

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// KCandleIngestionUseCase keeps stored K candles current via a startup backfill and a periodic round, both funnelled through one path.
// The watchlist is read once at the start of each run, so changes apply on the next round and a running round keeps its list.
type KCandleIngestionUseCase struct {
	ingester            KCandleIngester[MarketKCandleVo, KCandle]
	historySyncs        *KCandleHistorySyncs[KCandleHistorySyncRun]
	tradingSymbolReader ITradingSymbolReader
	now                 func() time.Time
	marketCatalogDomain market.MarketCatalogDomain
	roundCandleCount    int
	backfillLookback    time.Duration
	marketClosureLedger *kCandleIngestionMarketClosureLedger
	// replicaName marks the syncs this replica runs, so only its vanishing marks them interrupted.
	replicaName string
}

func NewKCandleIngestionUseCase(
	kCandleRepository IKCandleRepository,
	kCandleHistorySyncRunRepository IKCandleHistorySyncRunRepository,
	tradingSymbolReader ITradingSymbolReader,
	marketDataProxy IMarketDataProxy,
	now func() time.Time,
	sleep func(time.Duration),
	marketCatalogDomain market.MarketCatalogDomain,
	roundCandleCount int,
	backfillLookback time.Duration,
	historySyncMaxConcurrentSyncs int,
	replicaName string,
) *KCandleIngestionUseCase {
	return &KCandleIngestionUseCase{
		ingester: NewKCandleIngester(kCandleRepository, marketDataProxy),
		historySyncs: NewKCandleHistorySyncs("k candle history sync", kCandleHistorySyncRunRepository, now, sleep,
			NewKCandleHistorySyncCapacityDomain(historySyncMaxConcurrentSyncs)),
		tradingSymbolReader: tradingSymbolReader,
		now:                 now,
		marketCatalogDomain: marketCatalogDomain,
		roundCandleCount:    roundCandleCount,
		backfillLookback:    backfillLookback,
		marketClosureLedger: newKCandleIngestionMarketClosureLedger(marketCatalogDomain),
		replicaName:         replicaName,
	}
}

// RunScheduledRound fetches and upserts the newest closed candles for every watched symbol, reporting per-symbol failures rather than failing the round.
func (kCandleIngestionUseCase *KCandleIngestionUseCase) RunScheduledRound(
	executionContext context.Context,
) (KCandleIngestionReportDto, error) {
	watchedSymbols, ingestionDomain, prepareError := kCandleIngestionUseCase.prepareRun(executionContext)
	if prepareError != nil {
		return KCandleIngestionReportDto{}, prepareError
	}

	report := kCandleIngestionUseCase.ingestSymbols(executionContext, watchedSymbols, ingestionDomain,
		func(target KCandleIngestionTargetVo) (market.KCandleFetchWindowVo, error) {
			return ingestionDomain.ScheduledWindow(target.Symbol, target.Market.Value()), nil
		})
	kCandleIngestionUseCase.marketClosureLedger.judge(report, ingestionDomain)

	return report, nil
}

// RunBackfill closes each watched symbol's gap within the lookback, skipping symbols already up to date.
func (kCandleIngestionUseCase *KCandleIngestionUseCase) RunBackfill(
	executionContext context.Context,
) (KCandleIngestionReportDto, error) {
	watchedSymbols, ingestionDomain, prepareError := kCandleIngestionUseCase.prepareRun(executionContext)
	if prepareError != nil {
		return KCandleIngestionReportDto{}, prepareError
	}

	report := kCandleIngestionUseCase.ingestSymbols(executionContext, watchedSymbols, ingestionDomain,
		kCandleIngestionUseCase.backfillWindowOf(executionContext, ingestionDomain))
	kCandleIngestionUseCase.marketClosureLedger.judge(report, ingestionDomain)

	return report, nil
}

// CatchUpSymbol closes one symbol's gap on demand, by name rather than via the watchlist, so a chart opened after the close still gets the day's candles.
// It never presumes a market shut, since one symbol's silence is not evidence about the whole market.
func (kCandleIngestionUseCase *KCandleIngestionUseCase) CatchUpSymbol(
	executionContext context.Context, symbol string,
) (KCandleIngestionReportDto, error) {
	registeredSymbol, ingestionDomain, reachError := kCandleIngestionUseCase.reachSymbolOnDemand(
		executionContext, symbol)
	if reachError != nil {
		return KCandleIngestionReportDto{}, reachError
	}

	return kCandleIngestionUseCase.ingestSymbols(
		executionContext,
		[]tradingsymbol.TradingSymbol{registeredSymbol},
		ingestionDomain,
		kCandleIngestionUseCase.backfillWindowOf(executionContext, ingestionDomain),
	), nil
}

// StartSymbolHistorySync records a run and fetches the whole stretch in the background, filling holes a backfill (which starts after the latest stored candle) can never reach.
// It writes only absent candles, validates everything before recording the run, and returns immediately because a multi-year fetch outlives any request.
func (kCandleIngestionUseCase *KCandleIngestionUseCase) StartSymbolHistorySync(
	executionContext context.Context, syncDto KCandleHistorySyncDto, ceilingDays int,
) (KCandleHistorySyncRunDto, error) {
	// Validated before any read, so a bad lookback is reported as such.
	lookback, lookbackError := NewKCandleHistoryLookbackDomain(
		syncDto.LookbackDays, ceilingDays)
	if lookbackError != nil {
		return KCandleHistorySyncRunDto{}, lookbackError
	}

	registeredSymbol, ingestionDomain, reachError := kCandleIngestionUseCase.reachSymbolOnDemand(
		executionContext, syncDto.Symbol)
	if reachError != nil {
		return KCandleHistorySyncRunDto{}, reachError
	}

	target := KCandleIngestionTargetVo{
		Symbol: registeredSymbol.Symbol,
		Market: kCandleIngestionUseCase.marketCatalogDomain.MarketOf(registeredSymbol.Market),
	}
	chunks := ingestionDomain.HistoryChunks(target.Symbol, target.Market.Value(), lookback.Duration())

	syncRun, startError := kCandleIngestionUseCase.historySyncs.Start(executionContext, KCandleHistorySyncRun{
		Symbol:       target.Symbol,
		LookbackDays: syncDto.LookbackDays,
		Status:       string(KCandleHistorySyncRunning),
		ReplicaName:  kCandleIngestionUseCase.replicaName,
		TotalChunks:  len(chunks),
		StartedAt:    ingestionDomain.CurrentTime(),
	})
	if startError != nil {
		return KCandleHistorySyncRunDto{}, startError
	}

	syncRunDomain := NewKCandleHistorySyncRunDomain(syncRun)
	go kCandleIngestionUseCase.historySyncs.Carry(syncRunDomain, func(workContext context.Context) error {
		return kCandleIngestionUseCase.ingester.WalkHistory(workContext, ingestionDomain, target, chunks,
			func(completedChunks int, symbolReport KCandleSymbolIngestionReportDto) {
				syncRunDomain.NoteCandles(completedChunks, symbolReport)
				kCandleIngestionUseCase.historySyncs.SaveProgress(syncRunDomain)
			})
	})

	return syncRun.ToDto(), nil
}

func (kCandleIngestionUseCase *KCandleIngestionUseCase) GetSymbolHistorySync(
	executionContext context.Context, id uint,
) (KCandleHistorySyncRunDto, error) {
	syncRun, findError := kCandleIngestionUseCase.historySyncs.Get(executionContext, id)
	if findError != nil {
		return KCandleHistorySyncRunDto{}, findError
	}

	return syncRun.ToDto(), nil
}

// FailInterruptedWork fails the spot runs cut off by a replica that is gone and returns how many.
func (kCandleIngestionUseCase *KCandleIngestionUseCase) FailInterruptedWork(
	executionContext context.Context, liveReplicaNames []string,
) (int, error) {
	return kCandleIngestionUseCase.historySyncs.FailInterrupted(executionContext, liveReplicaNames)
}

// reachSymbolOnDemand validates and finds the symbol for the manual fetches and drops any presumed closure, since a manual request means the source should really be asked.
func (kCandleIngestionUseCase *KCandleIngestionUseCase) reachSymbolOnDemand(
	executionContext context.Context, symbol string,
) (tradingsymbol.TradingSymbol, KCandleIngestionDomain, error) {
	tradingSymbolDomain, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(symbol))
	if symbolError != nil {
		return tradingsymbol.TradingSymbol{}, KCandleIngestionDomain{}, fmt.Errorf("%w: %w",
			tradingsymbol.ErrTradingSymbolNamed, symbolError)
	}

	ingestionDomain, buildError := kCandleIngestionUseCase.buildIngestionDomain()
	if buildError != nil {
		return tradingsymbol.TradingSymbol{}, KCandleIngestionDomain{}, buildError
	}

	registeredSymbol, isRegistered, findError := kCandleIngestionUseCase.tradingSymbolReader.
		FindBySymbol(executionContext, tradingSymbolDomain.Value())
	if findError != nil {
		return tradingsymbol.TradingSymbol{}, KCandleIngestionDomain{}, findError
	}

	// The market comes only from registration; it is deliberately never guessed from the symbol name.
	if !isRegistered {
		return tradingsymbol.TradingSymbol{}, KCandleIngestionDomain{}, fmt.Errorf("%w: %s",
			tradingsymbol.ErrTradingSymbolNotRegistered, tradingSymbolDomain.Value())
	}

	kCandleIngestionUseCase.marketClosureLedger.reconsider(
		kCandleIngestionUseCase.marketCatalogDomain.MarketOf(registeredSymbol.Market).Value())

	return registeredSymbol, ingestionDomain, nil
}

// prepareRun reads the clock and watchlist once so the whole run shares one list and one "now"; rules are validated before storage is touched.
func (kCandleIngestionUseCase *KCandleIngestionUseCase) prepareRun(
	executionContext context.Context,
) ([]tradingsymbol.TradingSymbol, KCandleIngestionDomain, error) {
	ingestionDomain, buildError := kCandleIngestionUseCase.buildIngestionDomain()
	if buildError != nil {
		return nil, KCandleIngestionDomain{}, buildError
	}

	watchedSymbols, findError := kCandleIngestionUseCase.tradingSymbolReader.ListWatched(
		executionContext)
	if findError != nil {
		return nil, KCandleIngestionDomain{}, findError
	}

	return watchedSymbols, ingestionDomain, nil
}

// buildIngestionDomain validates the rules against one clock reading before any watchlist or source is touched.
func (kCandleIngestionUseCase *KCandleIngestionUseCase) buildIngestionDomain() (
	KCandleIngestionDomain, error,
) {
	return NewKCandleIngestionDomain(
		kCandleIngestionUseCase.now(),
		kCandleIngestionUseCase.roundCandleCount,
		kCandleIngestionUseCase.backfillLookback,
	)
}

// backfillWindowOf asks from each symbol's latest stored candle, bounded by the lookback.
func (kCandleIngestionUseCase *KCandleIngestionUseCase) backfillWindowOf(
	executionContext context.Context, ingestionDomain KCandleIngestionDomain,
) func(KCandleIngestionTargetVo) (market.KCandleFetchWindowVo, error) {
	return func(target KCandleIngestionTargetVo) (market.KCandleFetchWindowVo, error) {
		return kCandleIngestionUseCase.ingester.BackfillWindow(executionContext, ingestionDomain, target)
	}
}

// ingestSymbols runs every symbol concurrently with a plain WaitGroup, since an errgroup would cancel the others on one failure; each goroutine writes only its own result slot.
// A symbol whose market is presumed closed for the day is reported without being asked about.
func (kCandleIngestionUseCase *KCandleIngestionUseCase) ingestSymbols(
	executionContext context.Context,
	symbols []tradingsymbol.TradingSymbol,
	ingestionDomain KCandleIngestionDomain,
	windowOf func(target KCandleIngestionTargetVo) (market.KCandleFetchWindowVo, error),
) KCandleIngestionReportDto {
	symbolReports := make([]KCandleSymbolIngestionReportDto, len(symbols))

	var waitGroup sync.WaitGroup
	for index, symbol := range symbols {
		waitGroup.Go(func() {
			target := KCandleIngestionTargetVo{
				Symbol: symbol.Symbol, Market: kCandleIngestionUseCase.marketCatalogDomain.MarketOf(symbol.Market),
			}
			if kCandleIngestionUseCase.marketClosureLedger.isPresumedClosed(
				target.Market, ingestionDomain.CurrentTime()) {
				symbolReports[index] = NewKCandleSymbolIngestionReportDomain(
					target.Symbol, target.Market.Value()).ToDto()

				return
			}

			symbolReports[index] = kCandleIngestionUseCase.ingester.IngestWindow(
				executionContext, ingestionDomain, target, windowOf)
		})
	}
	waitGroup.Wait()

	return KCandleIngestionReportDto{SymbolReports: symbolReports}
}
