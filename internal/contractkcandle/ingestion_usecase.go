package contractkcandle

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// ContractKCandleIngestionService keeps stored contract K candles current, reusing KCandleIngestionDomain's window logic; contracts never close, so there are no holidays or sessions.
type ContractKCandleIngestionService struct {
	kCandleContractRepository               IKCandleContractRepository
	kCandleContractHistorySyncRunRepository IKCandleContractHistorySyncRunRepository
	contractTradingSymbolReader             IContractTradingSymbolReader
	contractMarketDataProxy                 IContractMarketDataProxy
	now                                     func() time.Time
	sleep                                   func(time.Duration)
	// roundTheClockMarket is borrowed from the catalogue to reuse its expected-candle-count arithmetic.
	roundTheClockMarket market.MarketDomain
	roundCandleCount    int
	backfillLookback    time.Duration
	// positionStatisticService fills the position statistics half of each history sync.
	positionStatisticService *contractmarketdata.ContractPositionStatisticService
	historySyncCapacity      kcandle.KCandleHistorySyncCapacityDomain
	// historySyncStartMutex makes counting and recording one step, so two starts cannot both take the last place.
	historySyncStartMutex sync.Mutex
	// replicaName marks the syncs this replica runs, so only its vanishing marks them interrupted.
	replicaName string
}

func NewContractKCandleIngestionService(
	kCandleContractRepository IKCandleContractRepository,
	kCandleContractHistorySyncRunRepository IKCandleContractHistorySyncRunRepository,
	contractTradingSymbolReader IContractTradingSymbolReader,
	contractMarketDataProxy IContractMarketDataProxy,
	now func() time.Time,
	sleep func(time.Duration),
	marketCatalogDomain market.MarketCatalogDomain,
	roundCandleCount int,
	backfillLookback time.Duration,
	positionStatisticService *contractmarketdata.ContractPositionStatisticService,
	historySyncMaxConcurrentSyncs int,
	replicaName string,
) *ContractKCandleIngestionService {
	return &ContractKCandleIngestionService{
		kCandleContractRepository:               kCandleContractRepository,
		kCandleContractHistorySyncRunRepository: kCandleContractHistorySyncRunRepository,
		contractTradingSymbolReader:             contractTradingSymbolReader,
		contractMarketDataProxy:                 contractMarketDataProxy,
		now:                                     now,
		sleep:                                   sleep,
		roundTheClockMarket:                     marketCatalogDomain.MarketOf(string(market.MarketCrypto)),
		roundCandleCount:                        roundCandleCount,
		backfillLookback:                        backfillLookback,
		positionStatisticService:                positionStatisticService,
		replicaName:                             replicaName,
		historySyncCapacity:                     kcandle.NewKCandleHistorySyncCapacityDomain(historySyncMaxConcurrentSyncs),
	}
}

// RunScheduledRound fetches and upserts the newest closed candles for every watched contract, reporting per-contract failures instead of returning an error.
func (contractKCandleIngestionService *ContractKCandleIngestionService) RunScheduledRound(
	executionContext context.Context,
) (kcandle.KCandleIngestionReportDto, error) {
	watchedSymbols, ingestionDomain, prepareError := contractKCandleIngestionService.prepareRun(
		executionContext)
	if prepareError != nil {
		return kcandle.KCandleIngestionReportDto{}, prepareError
	}

	return contractKCandleIngestionService.ingestSymbols(executionContext, watchedSymbols, ingestionDomain,
		func(watchedSymbol tradingsymbol.ContractTradingSymbol) (market.KCandleFetchWindowVo, error) {
			return ingestionDomain.ScheduledWindow(watchedSymbol.Symbol, market.MarketCrypto), nil
		}), nil
}

// RunBackfill closes each watched contract's gap within the lookback; up-to-date contracts are not fetched.
func (contractKCandleIngestionService *ContractKCandleIngestionService) RunBackfill(
	executionContext context.Context,
) (kcandle.KCandleIngestionReportDto, error) {
	watchedSymbols, ingestionDomain, prepareError := contractKCandleIngestionService.prepareRun(
		executionContext)
	if prepareError != nil {
		return kcandle.KCandleIngestionReportDto{}, prepareError
	}

	return contractKCandleIngestionService.ingestSymbols(executionContext, watchedSymbols, ingestionDomain,
		contractKCandleIngestionService.backfillWindowOf(executionContext, ingestionDomain)), nil
}

// RunBackfillFor closes one contract's gap on demand; it looks the contract up by name because charts can open unwatched contracts.
func (contractKCandleIngestionService *ContractKCandleIngestionService) RunBackfillFor(
	executionContext context.Context, symbol string,
) (kcandle.KCandleIngestionReportDto, error) {
	registeredSymbol, ingestionDomain, reachError := contractKCandleIngestionService.
		reachSymbolOnDemand(executionContext, symbol)
	if reachError != nil {
		return kcandle.KCandleIngestionReportDto{}, reachError
	}

	return contractKCandleIngestionService.ingestSymbols(
		executionContext,
		[]tradingsymbol.ContractTradingSymbol{registeredSymbol},
		ingestionDomain,
		contractKCandleIngestionService.backfillWindowOf(executionContext, ingestionDomain),
	), nil
}

// StartHistorySyncFor validates and records a history sync (candles, then position statistics) and returns the run before fetching starts, since years of paced requests cannot hold a connection.
func (contractKCandleIngestionService *ContractKCandleIngestionService) StartHistorySyncFor(
	executionContext context.Context, syncDto kcandle.KCandleHistorySyncDto, ceilingDays int,
) (KCandleContractHistorySyncRunDto, error) {
	lookback, lookbackError := kcandle.NewKCandleHistoryLookbackDomain(
		syncDto.LookbackDays, ceilingDays)
	if lookbackError != nil {
		return KCandleContractHistorySyncRunDto{}, lookbackError
	}

	registeredSymbol, ingestionDomain, reachError := contractKCandleIngestionService.
		reachSymbolOnDemand(executionContext, syncDto.Symbol)
	if reachError != nil {
		return KCandleContractHistorySyncRunDto{}, reachError
	}

	chunks := ingestionDomain.HistoryChunks(
		registeredSymbol.Symbol, market.MarketCrypto, lookback.Duration())
	// Statistics use the same clock reading and lookback so both histories cover the same stretch.
	positionStatisticHistory := contractmarketdata.NewContractPositionStatisticHistoryDomain(
		ingestionDomain.CurrentTime(), lookback.Duration())

	syncRun, saveError := contractKCandleIngestionService.recordRunningHistorySync(
		executionContext, KCandleContractHistorySyncRun{
			Symbol:                     registeredSymbol.Symbol,
			LookbackDays:               syncDto.LookbackDays,
			Status:                     string(kcandle.KCandleHistorySyncRunning),
			ReplicaName:                contractKCandleIngestionService.replicaName,
			TotalChunks:                len(chunks),
			StartedAt:                  ingestionDomain.CurrentTime(),
			PositionStatisticTotalDays: len(positionStatisticHistory.Days()),
		})
	if saveError != nil {
		// Do not start work that no one could find or a restart could sweep.
		return KCandleContractHistorySyncRunDto{}, saveError
	}

	go (&contractKCandleHistorySyncRunner{
		contractKCandleIngestionService: contractKCandleIngestionService,
		syncRun:                         syncRun,
		registeredSymbol:                registeredSymbol,
		ingestionDomain:                 ingestionDomain,
		chunks:                          chunks,
		positionStatisticHistory:        positionStatisticHistory,
		positionStatisticProgress: contractmarketdata.ContractPositionStatisticSyncProgressDto{
			TotalDays: len(positionStatisticHistory.Days()),
		},
	}).run()

	return syncRun.ToDto(), nil
}

// recordRunningHistorySync holds historySyncStartMutex from the count to the write, so the lock is released on every return.
func (contractKCandleIngestionService *ContractKCandleIngestionService) recordRunningHistorySync(
	executionContext context.Context, syncRun KCandleContractHistorySyncRun,
) (KCandleContractHistorySyncRun, error) {
	contractKCandleIngestionService.historySyncStartMutex.Lock()
	defer contractKCandleIngestionService.historySyncStartMutex.Unlock()

	runningCount, countError := contractKCandleIngestionService.kCandleContractHistorySyncRunRepository.
		CountRunning(executionContext)
	if countError != nil {
		return KCandleContractHistorySyncRun{}, countError
	}

	if admitError := contractKCandleIngestionService.historySyncCapacity.Admit(runningCount); admitError != nil {
		return KCandleContractHistorySyncRun{}, admitError
	}

	return contractKCandleIngestionService.kCandleContractHistorySyncRunRepository.Save(
		executionContext, syncRun)
}

func (contractKCandleIngestionService *ContractKCandleIngestionService) GetHistorySyncRun(
	executionContext context.Context, id uint,
) (KCandleContractHistorySyncRunDto, error) {
	syncRun, found, findError := contractKCandleIngestionService.
		kCandleContractHistorySyncRunRepository.FindOne(executionContext, id)
	if findError != nil {
		return KCandleContractHistorySyncRunDto{}, findError
	}
	if !found {
		return KCandleContractHistorySyncRunDto{}, kcandle.ErrKCandleHistorySyncRunNotFound
	}

	return syncRun.ToDto(), nil
}

// FailInterruptedHistorySyncs fails the contract runs cut off by the last shutdown and returns how many.
func (contractKCandleIngestionService *ContractKCandleIngestionService) FailInterruptedHistorySyncs(
	executionContext context.Context, liveReplicaNames []string,
) (int, error) {
	return contractKCandleIngestionService.kCandleContractHistorySyncRunRepository.FailRunningOutside(
		executionContext, liveReplicaNames, contractKCandleHistorySyncInterrupted,
		contractKCandleIngestionService.now())
}

// syncSymbolHistory walks the stretch chunk by chunk, skipping chunks already complete; stretches without mark prices are never complete and so are always refetched (costing requests, not correctness).
func (contractKCandleIngestionService *ContractKCandleIngestionService) syncSymbolHistory(
	executionContext context.Context,
	registeredSymbol tradingsymbol.ContractTradingSymbol,
	ingestionDomain kcandle.KCandleIngestionDomain,
	chunks []market.KCandleFetchWindowVo,
	recordProgress func(completedChunks int, symbolReport kcandle.KCandleSymbolIngestionReportDto),
) error {
	symbolReport := contractKCandleIngestionService.newReportFor(registeredSymbol.Symbol)

	// Progress is reported through recordProgress so partial work is already recorded if the walk stops.
	for chunkIndex, chunk := range chunks {
		recordProgress(chunkIndex, symbolReport.ToDto())

		alreadyHeld, countError := contractKCandleIngestionService.kCandleContractRepository.
			CountInRange(executionContext, registeredSymbol.Symbol, chunk.StartTime, chunk.EndTime)
		if countError != nil {
			recordProgress(chunkIndex, symbolReport.ToDto())

			return countError
		}

		if alreadyHeld >= contractKCandleIngestionService.roundTheClockMarket.
			TradingKCandleCountBetween(chunk.StartTime, chunk.EndTime) {
			continue
		}

		reportedCandles, fetchError := contractKCandleIngestionService.contractMarketDataProxy.
			FetchKCandles(executionContext, chunk)
		if fetchError != nil {
			// Abandon the rest: a refusing source will keep refusing, and hammering it risks a ban.
			symbolReport.NoteFetchFailure(fetchError.Error())
			recordProgress(chunkIndex, symbolReport.ToDto())

			return nil
		}

		symbolReport.NoteAsked()

		judgedCandles, skippedCandles := contractKCandleIngestionService.judge(
			reportedCandles, ingestionDomain)
		symbolReport.NoteSkipped(skippedCandles...)

		storedCount, saveError := contractKCandleIngestionService.kCandleContractRepository.
			SaveAllIfAbsent(executionContext, judgedCandles)
		if saveError != nil {
			recordProgress(chunkIndex, symbolReport.ToDto())

			return saveError
		}

		symbolReport.NoteStored(storedCount)
	}

	recordProgress(len(chunks), symbolReport.ToDto())

	return nil
}

// reachSymbolOnDemand validates the name, settles the rules and finds the registration for the on-demand fetches.
func (contractKCandleIngestionService *ContractKCandleIngestionService) reachSymbolOnDemand(
	executionContext context.Context, symbol string,
) (tradingsymbol.ContractTradingSymbol, kcandle.KCandleIngestionDomain, error) {
	contractSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(symbol))
	if symbolError != nil {
		return tradingsymbol.ContractTradingSymbol{}, kcandle.KCandleIngestionDomain{},
			fmt.Errorf("%w: %w", tradingsymbol.ErrTradingSymbolNamed, symbolError)
	}

	ingestionDomain, buildError := contractKCandleIngestionService.buildIngestionDomain()
	if buildError != nil {
		return tradingsymbol.ContractTradingSymbol{}, kcandle.KCandleIngestionDomain{}, buildError
	}

	registeredSymbol, isRegistered, findError := contractKCandleIngestionService.
		contractTradingSymbolReader.FindBySymbol(executionContext, contractSymbol.Value())
	if findError != nil {
		return tradingsymbol.ContractTradingSymbol{}, kcandle.KCandleIngestionDomain{}, findError
	}

	if !isRegistered {
		return tradingsymbol.ContractTradingSymbol{}, kcandle.KCandleIngestionDomain{},
			fmt.Errorf("%w: %s", tradingsymbol.ErrTradingSymbolNotRegistered, contractSymbol.Value())
	}

	return registeredSymbol, ingestionDomain, nil
}

// backfillWindowOf starts where the contract's history left off, capped by the lookback.
func (contractKCandleIngestionService *ContractKCandleIngestionService) backfillWindowOf(
	executionContext context.Context, ingestionDomain kcandle.KCandleIngestionDomain,
) func(tradingsymbol.ContractTradingSymbol) (market.KCandleFetchWindowVo, error) {
	return func(watchedSymbol tradingsymbol.ContractTradingSymbol) (market.KCandleFetchWindowVo, error) {
		latestStored, findError := contractKCandleIngestionService.kCandleContractRepository.
			FindLatest(executionContext, watchedSymbol.Symbol, 1)
		if findError != nil {
			return market.KCandleFetchWindowVo{}, findError
		}

		if len(latestStored) == 0 {
			return ingestionDomain.BackfillWindow(
				watchedSymbol.Symbol, market.MarketCrypto, time.Time{}), nil
		}

		return ingestionDomain.BackfillWindow(
			watchedSymbol.Symbol, market.MarketCrypto, latestStored[0].OpenTime), nil
	}
}

// prepareRun reads the clock and watchlist once so the whole run shares them.
func (contractKCandleIngestionService *ContractKCandleIngestionService) prepareRun(
	executionContext context.Context,
) ([]tradingsymbol.ContractTradingSymbol, kcandle.KCandleIngestionDomain, error) {
	ingestionDomain, buildError := contractKCandleIngestionService.buildIngestionDomain()
	if buildError != nil {
		return nil, kcandle.KCandleIngestionDomain{}, buildError
	}

	watchedSymbols, findError := contractKCandleIngestionService.contractTradingSymbolReader.
		FindWatched(executionContext)
	if findError != nil {
		return nil, kcandle.KCandleIngestionDomain{}, findError
	}

	return watchedSymbols, ingestionDomain, nil
}

func (contractKCandleIngestionService *ContractKCandleIngestionService) buildIngestionDomain() (
	kcandle.KCandleIngestionDomain, error,
) {
	return kcandle.NewKCandleIngestionDomain(
		contractKCandleIngestionService.now(),
		contractKCandleIngestionService.roundCandleCount,
		contractKCandleIngestionService.backfillLookback,
	)
}

// ingestSymbols uses a plain WaitGroup, not errgroup, so one failing contract does not cancel the rest.
func (contractKCandleIngestionService *ContractKCandleIngestionService) ingestSymbols(
	executionContext context.Context,
	watchedSymbols []tradingsymbol.ContractTradingSymbol,
	ingestionDomain kcandle.KCandleIngestionDomain,
	windowOf func(watchedSymbol tradingsymbol.ContractTradingSymbol) (market.KCandleFetchWindowVo, error),
) kcandle.KCandleIngestionReportDto {
	symbolReports := make([]kcandle.KCandleSymbolIngestionReportDto, len(watchedSymbols))

	var waitGroup sync.WaitGroup
	for index, watchedSymbol := range watchedSymbols {
		waitGroup.Go(func() {
			symbolReports[index] = contractKCandleIngestionService.ingestSymbol(
				executionContext, watchedSymbol, ingestionDomain, windowOf)
		})
	}
	waitGroup.Wait()

	return kcandle.KCandleIngestionReportDto{SymbolReports: symbolReports}
}

// ingestSymbol ends on a source error, while a rule-breaking candle (including a missing mark price) only skips itself.
func (contractKCandleIngestionService *ContractKCandleIngestionService) ingestSymbol(
	executionContext context.Context,
	watchedSymbol tradingsymbol.ContractTradingSymbol,
	ingestionDomain kcandle.KCandleIngestionDomain,
	windowOf func(watchedSymbol tradingsymbol.ContractTradingSymbol) (market.KCandleFetchWindowVo, error),
) kcandle.KCandleSymbolIngestionReportDto {
	symbolReport := contractKCandleIngestionService.newReportFor(watchedSymbol.Symbol)

	window, windowError := windowOf(watchedSymbol)
	if windowError != nil {
		symbolReport.NoteFetchFailure(windowError.Error())

		return symbolReport.ToDto()
	}

	// No session clamping: a perpetual contract trades every minute.
	if window.IsEmpty() {
		return symbolReport.ToDto()
	}

	reportedCandles, fetchError := contractKCandleIngestionService.contractMarketDataProxy.
		FetchKCandles(executionContext, window)
	if fetchError != nil {
		symbolReport.NoteFetchFailure(fetchError.Error())

		return symbolReport.ToDto()
	}

	symbolReport.NoteAsked()

	judgedCandles, skippedCandles := contractKCandleIngestionService.judge(
		reportedCandles, ingestionDomain)
	symbolReport.NoteSkipped(skippedCandles...)

	for _, judgedCandle := range judgedCandles {
		if _, saveError := contractKCandleIngestionService.kCandleContractRepository.Save(
			executionContext, judgedCandle); saveError != nil {
			symbolReport.NoteSkipped(kcandle.SkippedKCandleDto{
				OpenTime: judgedCandle.OpenTime.UTC(),
				Reason:   saveError.Error(),
			})
			continue
		}

		symbolReport.NoteStored(1)
	}

	return symbolReport.ToDto()
}

// newReportFor names the round-the-clock market so the report never shows a blank market.
func (contractKCandleIngestionService *ContractKCandleIngestionService) newReportFor(
	symbol string,
) *kcandle.KCandleSymbolIngestionReportDomain {
	return kcandle.NewKCandleSymbolIngestionReportDomain(
		symbol, contractKCandleIngestionService.roundTheClockMarket.Value())
}

// judge applies the contract K candle rules, which is the only place a missing mark price turns into a skipped candle.
func (contractKCandleIngestionService *ContractKCandleIngestionService) judge(
	reportedCandles []ContractMarketKCandleVo, ingestionDomain kcandle.KCandleIngestionDomain,
) ([]KCandleContract, []kcandle.SkippedKCandleDto) {
	latestClosedOpenTime := ingestionDomain.LatestClosedOpenTime()

	judgedCandles := make([]KCandleContract, 0, len(reportedCandles))
	skippedCandles := make([]kcandle.SkippedKCandleDto, 0)

	for _, reportedCandle := range reportedCandles {
		// The still-running minute is not stored; its figures, mark price included, are provisional.
		if reportedCandle.OpenTime.After(latestClosedOpenTime) {
			continue
		}

		contractDomain, validationError := NewKCandleContractDomain(
			reportedCandle.ToWriteDto(), ingestionDomain.CurrentTime())
		if validationError != nil {
			skippedCandles = append(skippedCandles, kcandle.SkippedKCandleDto{
				OpenTime: reportedCandle.OpenTime.UTC(),
				Reason:   validationError.Error(),
			})
			continue
		}

		judgedCandles = append(judgedCandles, contractDomain.ToEntity())
	}

	return judgedCandles, skippedCandles
}

type KCandleContractIngestionApplication struct {
	contractKCandleIngestionService *ContractKCandleIngestionService
}

func NewKCandleContractIngestionApplication(
	contractKCandleIngestionService *ContractKCandleIngestionService,
) *KCandleContractIngestionApplication {
	return &KCandleContractIngestionApplication{
		contractKCandleIngestionService: contractKCandleIngestionService,
	}
}

func (kCandleContractIngestionApplication *KCandleContractIngestionApplication) RunBackfill(
	executionContext context.Context,
) (kcandle.KCandleIngestionReportDto, error) {
	return kCandleContractIngestionApplication.contractKCandleIngestionService.RunBackfill(
		executionContext)
}

func (kCandleContractIngestionApplication *KCandleContractIngestionApplication) CatchUpSymbol(
	executionContext context.Context, symbol string,
) (kcandle.KCandleIngestionReportDto, error) {
	return kCandleContractIngestionApplication.contractKCandleIngestionService.RunBackfillFor(
		executionContext, symbol)
}

func (kCandleContractIngestionApplication *KCandleContractIngestionApplication) RunScheduledRound(
	executionContext context.Context,
) (kcandle.KCandleIngestionReportDto, error) {
	return kCandleContractIngestionApplication.contractKCandleIngestionService.RunScheduledRound(
		executionContext)
}

// StartSymbolHistorySync starts filling missing minutes in a stretch of one contract's history and returns the run to watch; the ceiling is passed in from the composition root.
func (kCandleContractIngestionApplication *KCandleContractIngestionApplication) StartSymbolHistorySync(
	executionContext context.Context, syncDto kcandle.KCandleHistorySyncDto, lookbackCeilingDays int,
) (KCandleContractHistorySyncRunDto, error) {
	return kCandleContractIngestionApplication.contractKCandleIngestionService.StartHistorySyncFor(
		executionContext, syncDto, lookbackCeilingDays)
}

func (kCandleContractIngestionApplication *KCandleContractIngestionApplication) GetSymbolHistorySync(
	executionContext context.Context, id uint,
) (KCandleContractHistorySyncRunDto, error) {
	return kCandleContractIngestionApplication.contractKCandleIngestionService.GetHistorySyncRun(
		executionContext, id)
}
