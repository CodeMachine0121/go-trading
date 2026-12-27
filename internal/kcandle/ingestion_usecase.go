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

// KCandleIngestionService keeps stored K candles current via a startup backfill and a periodic round, both funnelled through one path.
// The watchlist is read once at the start of each run, so changes apply on the next round and a running round keeps its list.
type KCandleIngestionService struct {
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

func NewKCandleIngestionService(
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
) *KCandleIngestionService {
	return &KCandleIngestionService{
		ingester: NewKCandleIngester(kCandleRepository, marketDataProxy),
		historySyncs: NewKCandleHistorySyncs("k candle history sync", kCandleHistorySyncRunRepository, now, sleep,
			NewKCandleHistorySyncCapacityDomain(historySyncMaxConcurrentSyncs)),
		tradingSymbolReader: tradingSymbolReader,
		now:                 now,
		marketCatalogDomain: marketCatalogDomain,
		roundCandleCount:    roundCandleCount,
		backfillLookback:    backfillLookback,
		marketClosureLedger: newKCandleIngestionMarketClosureLedger(),
		replicaName:         replicaName,
	}
}

// RunScheduledRound fetches and upserts the newest closed candles for every watched symbol, reporting per-symbol failures rather than failing the round.
func (kCandleIngestionService *KCandleIngestionService) RunScheduledRound(
	executionContext context.Context,
) (KCandleIngestionReportDto, error) {
	watchedSymbols, ingestionDomain, prepareError := kCandleIngestionService.prepareRun(executionContext)
	if prepareError != nil {
		return KCandleIngestionReportDto{}, prepareError
	}

	report := kCandleIngestionService.ingestSymbols(executionContext, watchedSymbols, ingestionDomain,
		func(target KCandleIngestionTargetVo) (market.KCandleFetchWindowVo, error) {
			return ingestionDomain.ScheduledWindow(target.Symbol, target.Market.Value()), nil
		})
	kCandleIngestionService.presumeClosedMarkets(
		report.SymbolReports, ingestionDomain.CurrentTime(), ingestionDomain.RoundCoverage())

	return report, nil
}

// RunBackfill closes each watched symbol's gap within the lookback, skipping symbols already up to date.
func (kCandleIngestionService *KCandleIngestionService) RunBackfill(
	executionContext context.Context,
) (KCandleIngestionReportDto, error) {
	watchedSymbols, ingestionDomain, prepareError := kCandleIngestionService.prepareRun(executionContext)
	if prepareError != nil {
		return KCandleIngestionReportDto{}, prepareError
	}

	report := kCandleIngestionService.ingestSymbols(executionContext, watchedSymbols, ingestionDomain,
		kCandleIngestionService.backfillWindowOf(executionContext, ingestionDomain))
	kCandleIngestionService.presumeClosedMarkets(
		report.SymbolReports, ingestionDomain.CurrentTime(), ingestionDomain.RoundCoverage())

	return report, nil
}

// RunBackfillFor closes one symbol's gap on demand, by name rather than via the watchlist, so a chart opened after the close still gets the day's candles.
// It never presumes a market shut, since one symbol's silence is not evidence about the whole market.
func (kCandleIngestionService *KCandleIngestionService) RunBackfillFor(
	executionContext context.Context, symbol string,
) (KCandleIngestionReportDto, error) {
	registeredSymbol, ingestionDomain, reachError := kCandleIngestionService.reachSymbolOnDemand(
		executionContext, symbol)
	if reachError != nil {
		return KCandleIngestionReportDto{}, reachError
	}

	return kCandleIngestionService.ingestSymbols(
		executionContext,
		[]tradingsymbol.TradingSymbol{registeredSymbol},
		ingestionDomain,
		kCandleIngestionService.backfillWindowOf(executionContext, ingestionDomain),
	), nil
}

// StartHistorySyncFor records a run and fetches the whole stretch in the background, filling holes a backfill (which starts after the latest stored candle) can never reach.
// It writes only absent candles, validates everything before recording the run, and returns immediately because a multi-year fetch outlives any request.
func (kCandleIngestionService *KCandleIngestionService) StartHistorySyncFor(
	executionContext context.Context, syncDto KCandleHistorySyncDto, ceilingDays int,
) (KCandleHistorySyncRunDto, error) {
	// Validated before any read, so a bad lookback is reported as such.
	lookback, lookbackError := NewKCandleHistoryLookbackDomain(
		syncDto.LookbackDays, ceilingDays)
	if lookbackError != nil {
		return KCandleHistorySyncRunDto{}, lookbackError
	}

	registeredSymbol, ingestionDomain, reachError := kCandleIngestionService.reachSymbolOnDemand(
		executionContext, syncDto.Symbol)
	if reachError != nil {
		return KCandleHistorySyncRunDto{}, reachError
	}

	target := KCandleIngestionTargetVo{
		Symbol: registeredSymbol.Symbol,
		Market: kCandleIngestionService.marketCatalogDomain.MarketOf(registeredSymbol.Market),
	}
	chunks := ingestionDomain.HistoryChunks(target.Symbol, target.Market.Value(), lookback.Duration())

	syncRun, startError := kCandleIngestionService.historySyncs.Start(executionContext, KCandleHistorySyncRun{
		Symbol:       target.Symbol,
		LookbackDays: syncDto.LookbackDays,
		Status:       string(KCandleHistorySyncRunning),
		ReplicaName:  kCandleIngestionService.replicaName,
		TotalChunks:  len(chunks),
		StartedAt:    ingestionDomain.CurrentTime(),
	})
	if startError != nil {
		return KCandleHistorySyncRunDto{}, startError
	}

	syncRunDomain := NewKCandleHistorySyncRunDomain(syncRun)
	go kCandleIngestionService.historySyncs.Carry(syncRunDomain, func(workContext context.Context) error {
		return kCandleIngestionService.ingester.WalkHistory(workContext, ingestionDomain, target, chunks,
			func(completedChunks int, symbolReport KCandleSymbolIngestionReportDto) {
				syncRunDomain.NoteCandles(completedChunks, symbolReport)
				kCandleIngestionService.historySyncs.SaveProgress(syncRunDomain)
			})
	})

	return syncRun.ToDto(), nil
}

func (kCandleIngestionService *KCandleIngestionService) GetHistorySyncRun(
	executionContext context.Context, id uint,
) (KCandleHistorySyncRunDto, error) {
	syncRun, findError := kCandleIngestionService.historySyncs.Get(executionContext, id)
	if findError != nil {
		return KCandleHistorySyncRunDto{}, findError
	}

	return syncRun.ToDto(), nil
}

// FailInterruptedWork fails the spot runs cut off by a replica that is gone and returns how many.
func (kCandleIngestionService *KCandleIngestionService) FailInterruptedWork(
	executionContext context.Context, liveReplicaNames []string,
) (int, error) {
	return kCandleIngestionService.historySyncs.FailInterrupted(executionContext, liveReplicaNames)
}

// reachSymbolOnDemand validates and finds the symbol for the manual fetches and drops any presumed closure, since a manual request means the source should really be asked.
func (kCandleIngestionService *KCandleIngestionService) reachSymbolOnDemand(
	executionContext context.Context, symbol string,
) (tradingsymbol.TradingSymbol, KCandleIngestionDomain, error) {
	tradingSymbolDomain, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(symbol))
	if symbolError != nil {
		return tradingsymbol.TradingSymbol{}, KCandleIngestionDomain{}, fmt.Errorf("%w: %w",
			tradingsymbol.ErrTradingSymbolNamed, symbolError)
	}

	ingestionDomain, buildError := kCandleIngestionService.buildIngestionDomain()
	if buildError != nil {
		return tradingsymbol.TradingSymbol{}, KCandleIngestionDomain{}, buildError
	}

	registeredSymbol, isRegistered, findError := kCandleIngestionService.tradingSymbolReader.
		FindBySymbol(executionContext, tradingSymbolDomain.Value())
	if findError != nil {
		return tradingsymbol.TradingSymbol{}, KCandleIngestionDomain{}, findError
	}

	// The market comes only from registration; it is deliberately never guessed from the symbol name.
	if !isRegistered {
		return tradingsymbol.TradingSymbol{}, KCandleIngestionDomain{}, fmt.Errorf("%w: %s",
			tradingsymbol.ErrTradingSymbolNotRegistered, tradingSymbolDomain.Value())
	}

	kCandleIngestionService.marketClosureLedger.reconsider(
		kCandleIngestionService.marketCatalogDomain.MarketOf(registeredSymbol.Market).Value())

	return registeredSymbol, ingestionDomain, nil
}

// prepareRun reads the clock and watchlist once so the whole run shares one list and one "now"; rules are validated before storage is touched.
func (kCandleIngestionService *KCandleIngestionService) prepareRun(
	executionContext context.Context,
) ([]tradingsymbol.TradingSymbol, KCandleIngestionDomain, error) {
	ingestionDomain, buildError := kCandleIngestionService.buildIngestionDomain()
	if buildError != nil {
		return nil, KCandleIngestionDomain{}, buildError
	}

	watchedSymbols, findError := kCandleIngestionService.tradingSymbolReader.FindWatched(
		executionContext)
	if findError != nil {
		return nil, KCandleIngestionDomain{}, findError
	}

	return watchedSymbols, ingestionDomain, nil
}

// buildIngestionDomain validates the rules against one clock reading before any watchlist or source is touched.
func (kCandleIngestionService *KCandleIngestionService) buildIngestionDomain() (
	KCandleIngestionDomain, error,
) {
	return NewKCandleIngestionDomain(
		kCandleIngestionService.now(),
		kCandleIngestionService.roundCandleCount,
		kCandleIngestionService.backfillLookback,
	)
}

// backfillWindowOf asks from each symbol's latest stored candle, bounded by the lookback.
func (kCandleIngestionService *KCandleIngestionService) backfillWindowOf(
	executionContext context.Context, ingestionDomain KCandleIngestionDomain,
) func(KCandleIngestionTargetVo) (market.KCandleFetchWindowVo, error) {
	return func(target KCandleIngestionTargetVo) (market.KCandleFetchWindowVo, error) {
		return kCandleIngestionService.ingester.BackfillWindow(executionContext, ingestionDomain, target)
	}
}

// ingestSymbols runs every symbol concurrently with a plain WaitGroup, since an errgroup would cancel the others on one failure; each goroutine writes only its own result slot.
// A symbol whose market is presumed closed for the day is reported without being asked about.
func (kCandleIngestionService *KCandleIngestionService) ingestSymbols(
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
				Symbol: symbol.Symbol, Market: kCandleIngestionService.marketCatalogDomain.MarketOf(symbol.Market),
			}
			if kCandleIngestionService.marketClosureLedger.isPresumedClosed(
				target.Market.Value(), target.Market.TradingDateOf(ingestionDomain.CurrentTime())) {
				symbolReports[index] = NewKCandleSymbolIngestionReportDomain(
					target.Symbol, target.Market.Value()).ToDto()

				return
			}

			symbolReports[index] = kCandleIngestionService.ingester.IngestWindow(
				executionContext, ingestionDomain, target, windowOf)
		})
	}
	waitGroup.Wait()

	return KCandleIngestionReportDto{SymbolReports: symbolReports}
}

// presumeClosedMarkets latches a market shut for the day when every asked symbol answered with no candles, so holidays need no maintained calendar; unreachable sources never count.
// Only overwriting runs may feed it, which is why the history sync bypasses ingestSymbols.
func (kCandleIngestionService *KCandleIngestionService) presumeClosedMarkets(
	symbolReports []KCandleSymbolIngestionReportDto,
	currentTime time.Time,
	roundCoverage time.Duration,
) {
	askedMarkets := make(map[market.MarketVo]bool)
	marketsThatProduced := make(map[market.MarketVo]bool)
	for _, symbolReport := range symbolReports {
		if !symbolReport.WasAsked {
			continue
		}

		market := market.MarketVo(symbolReport.Market)
		askedMarkets[market] = true
		if symbolReport.StoredCount > 0 || len(symbolReport.SkippedKCandles) > 0 {
			marketsThatProduced[market] = true
		}
	}

	for market := range askedMarkets {
		if marketsThatProduced[market] {
			continue
		}

		marketDomain := kCandleIngestionService.marketCatalogDomain.MarketOf(string(market))
		// Round-the-clock markets have no holidays.
		if marketDomain.NeverCloses() {
			continue
		}

		// Silence counts only after the session has run at least as long as the round covers, otherwise one late candle after the open looks like a holiday.
		if marketDomain.SessionElapsedAt(currentTime) < roundCoverage {
			continue
		}

		kCandleIngestionService.marketClosureLedger.presumeClosed(
			market, marketDomain.TradingDateOf(currentTime))
	}
}

type KCandleIngestionApplication struct {
	kCandleIngestionService *KCandleIngestionService
}

func NewKCandleIngestionApplication(
	kCandleIngestionService *KCandleIngestionService,
) *KCandleIngestionApplication {
	return &KCandleIngestionApplication{kCandleIngestionService: kCandleIngestionService}
}

func (kCandleIngestionApplication *KCandleIngestionApplication) RunBackfill(
	executionContext context.Context,
) (KCandleIngestionReportDto, error) {
	return kCandleIngestionApplication.kCandleIngestionService.RunBackfill(executionContext)
}

func (kCandleIngestionApplication *KCandleIngestionApplication) CatchUpSymbol(
	executionContext context.Context, symbol string,
) (KCandleIngestionReportDto, error) {
	return kCandleIngestionApplication.kCandleIngestionService.RunBackfillFor(
		executionContext, symbol)
}

func (kCandleIngestionApplication *KCandleIngestionApplication) RunScheduledRound(
	executionContext context.Context,
) (KCandleIngestionReportDto, error) {
	return kCandleIngestionApplication.kCandleIngestionService.RunScheduledRound(executionContext)
}

// StartSymbolHistorySync starts filling missing minutes in a stretch of one symbol's history, leaving held candles untouched, and returns the run to watch.
func (kCandleIngestionApplication *KCandleIngestionApplication) StartSymbolHistorySync(
	executionContext context.Context, syncDto KCandleHistorySyncDto, lookbackCeilingDays int,
) (KCandleHistorySyncRunDto, error) {
	return kCandleIngestionApplication.kCandleIngestionService.StartHistorySyncFor(
		executionContext, syncDto, lookbackCeilingDays)
}

func (kCandleIngestionApplication *KCandleIngestionApplication) GetSymbolHistorySync(
	executionContext context.Context, id uint,
) (KCandleHistorySyncRunDto, error) {
	return kCandleIngestionApplication.kCandleIngestionService.GetHistorySyncRun(
		executionContext, id)
}
