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
	ingester                                kcandle.KCandleIngester[ContractMarketKCandleVo, KCandleContract]
	kCandleContractHistorySyncRunRepository IKCandleContractHistorySyncRunRepository
	contractTradingSymbolReader             IContractTradingSymbolReader
	now                                     func() time.Time
	sleep                                   func(time.Duration)
	// roundTheClockMarket is borrowed from the catalogue, so a contract takes the spot path with no session or holiday.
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
		ingester:                                kcandle.NewKCandleIngester(kCandleContractRepository, contractMarketDataProxy),
		kCandleContractHistorySyncRunRepository: kCandleContractHistorySyncRunRepository,
		contractTradingSymbolReader:             contractTradingSymbolReader,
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
		func(target kcandle.KCandleIngestionTargetVo) (market.KCandleFetchWindowVo, error) {
			return ingestionDomain.ScheduledWindow(target.Symbol, target.Market.Value()), nil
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
		registeredSymbol.Symbol, contractKCandleIngestionService.roundTheClockMarket.Value(), lookback.Duration())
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
		target: kcandle.KCandleIngestionTargetVo{
			Symbol: registeredSymbol.Symbol, Market: contractKCandleIngestionService.roundTheClockMarket,
		},
		ingestionDomain:          ingestionDomain,
		chunks:                   chunks,
		positionStatisticHistory: positionStatisticHistory,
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

// FailInterruptedWork fails the contract runs cut off by the last shutdown and returns how many.
func (contractKCandleIngestionService *ContractKCandleIngestionService) FailInterruptedWork(
	executionContext context.Context, liveReplicaNames []string,
) (int, error) {
	return contractKCandleIngestionService.kCandleContractHistorySyncRunRepository.FailRunningOutside(
		executionContext, liveReplicaNames, contractKCandleHistorySyncInterrupted,
		contractKCandleIngestionService.now())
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

// backfillWindowOf starts where each contract's history left off, capped by the lookback.
func (contractKCandleIngestionService *ContractKCandleIngestionService) backfillWindowOf(
	executionContext context.Context, ingestionDomain kcandle.KCandleIngestionDomain,
) func(kcandle.KCandleIngestionTargetVo) (market.KCandleFetchWindowVo, error) {
	return func(target kcandle.KCandleIngestionTargetVo) (market.KCandleFetchWindowVo, error) {
		return contractKCandleIngestionService.ingester.BackfillWindow(executionContext, ingestionDomain, target)
	}
}

// ingestSymbols uses a plain WaitGroup, not errgroup, so one failing contract does not cancel the rest.
func (contractKCandleIngestionService *ContractKCandleIngestionService) ingestSymbols(
	executionContext context.Context,
	symbols []tradingsymbol.ContractTradingSymbol,
	ingestionDomain kcandle.KCandleIngestionDomain,
	windowOf func(target kcandle.KCandleIngestionTargetVo) (market.KCandleFetchWindowVo, error),
) kcandle.KCandleIngestionReportDto {
	symbolReports := make([]kcandle.KCandleSymbolIngestionReportDto, len(symbols))

	var waitGroup sync.WaitGroup
	for index, symbol := range symbols {
		waitGroup.Go(func() {
			symbolReports[index] = contractKCandleIngestionService.ingester.IngestWindow(
				executionContext, ingestionDomain, kcandle.KCandleIngestionTargetVo{
					Symbol: symbol.Symbol, Market: contractKCandleIngestionService.roundTheClockMarket,
				}, windowOf)
		})
	}
	waitGroup.Wait()

	return kcandle.KCandleIngestionReportDto{SymbolReports: symbolReports}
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
