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

// ContractKCandleIngestionUseCase keeps stored contract K candles current, reusing KCandleIngestionDomain's window logic; contracts never close, so there are no holidays or sessions.
type ContractKCandleIngestionUseCase struct {
	ingester                    kcandle.KCandleIngester[ContractMarketKCandleVo, ContractKCandle]
	historySyncs                *kcandle.KCandleHistorySyncs[ContractKCandleHistorySyncRun]
	contractTradingSymbolReader IContractTradingSymbolReader
	now                         func() time.Time
	// roundTheClockMarket is borrowed from the catalogue, so a contract takes the spot path with no session or holiday.
	roundTheClockMarket market.MarketDomain
	roundCandleCount    int
	backfillLookback    time.Duration
	// positionStatisticUseCase fills the position statistics half of each history sync.
	positionStatisticUseCase *contractmarketdata.ContractPositionStatisticUseCase
	// replicaName marks the syncs this replica runs, so only its vanishing marks them interrupted.
	replicaName string
}

func NewContractKCandleIngestionUseCase(
	contractKCandleRepository IContractKCandleRepository,
	contractKCandleHistorySyncRunRepository IContractKCandleHistorySyncRunRepository,
	contractTradingSymbolReader IContractTradingSymbolReader,
	contractMarketDataProxy IContractMarketDataProxy,
	now func() time.Time,
	sleep func(time.Duration),
	marketCatalogDomain market.MarketCatalogDomain,
	roundCandleCount int,
	backfillLookback time.Duration,
	positionStatisticUseCase *contractmarketdata.ContractPositionStatisticUseCase,
	historySyncMaxConcurrentSyncs int,
	replicaName string,
) *ContractKCandleIngestionUseCase {
	return &ContractKCandleIngestionUseCase{
		ingester: kcandle.NewKCandleIngester(contractKCandleRepository, contractMarketDataProxy),
		historySyncs: kcandle.NewKCandleHistorySyncs(
			"contract k candle history sync", contractKCandleHistorySyncRunRepository, now, sleep,
			kcandle.NewKCandleHistorySyncCapacityDomain(historySyncMaxConcurrentSyncs)),
		contractTradingSymbolReader: contractTradingSymbolReader,
		now:                         now,
		roundTheClockMarket:         marketCatalogDomain.MarketOf(string(market.MarketCrypto)),
		roundCandleCount:            roundCandleCount,
		backfillLookback:            backfillLookback,
		positionStatisticUseCase:    positionStatisticUseCase,
		replicaName:                 replicaName,
	}
}

// RunScheduledRound fetches and upserts the newest closed candles for every watched contract, reporting per-contract failures instead of returning an error.
func (contractKCandleIngestionUseCase *ContractKCandleIngestionUseCase) RunScheduledRound(
	executionContext context.Context,
) (kcandle.KCandleIngestionReportDto, error) {
	watchedSymbols, ingestionDomain, prepareError := contractKCandleIngestionUseCase.prepareRun(
		executionContext)
	if prepareError != nil {
		return kcandle.KCandleIngestionReportDto{}, prepareError
	}

	return contractKCandleIngestionUseCase.ingestSymbols(executionContext, watchedSymbols, ingestionDomain,
		func(target kcandle.KCandleIngestionTargetVo) (market.KCandleFetchWindowVo, error) {
			return ingestionDomain.ScheduledWindow(target.Symbol, target.Market.Value()), nil
		}), nil
}

// RunBackfill closes each watched contract's gap within the lookback; up-to-date contracts are not fetched.
func (contractKCandleIngestionUseCase *ContractKCandleIngestionUseCase) RunBackfill(
	executionContext context.Context,
) (kcandle.KCandleIngestionReportDto, error) {
	watchedSymbols, ingestionDomain, prepareError := contractKCandleIngestionUseCase.prepareRun(
		executionContext)
	if prepareError != nil {
		return kcandle.KCandleIngestionReportDto{}, prepareError
	}

	return contractKCandleIngestionUseCase.ingestSymbols(executionContext, watchedSymbols, ingestionDomain,
		contractKCandleIngestionUseCase.backfillWindowOf(executionContext, ingestionDomain)), nil
}

// CatchUpSymbol closes one contract's gap on demand; it looks the contract up by name because charts can open unwatched contracts.
func (contractKCandleIngestionUseCase *ContractKCandleIngestionUseCase) CatchUpSymbol(
	executionContext context.Context, symbol string,
) (kcandle.KCandleIngestionReportDto, error) {
	registeredSymbol, ingestionDomain, reachError := contractKCandleIngestionUseCase.
		reachSymbolOnDemand(executionContext, symbol)
	if reachError != nil {
		return kcandle.KCandleIngestionReportDto{}, reachError
	}

	return contractKCandleIngestionUseCase.ingestSymbols(
		executionContext,
		[]tradingsymbol.ContractTradingSymbol{registeredSymbol},
		ingestionDomain,
		contractKCandleIngestionUseCase.backfillWindowOf(executionContext, ingestionDomain),
	), nil
}

// StartSymbolHistorySync validates and records a history sync (candles, then position statistics) and returns the run before fetching starts, since years of paced requests cannot hold a connection.
func (contractKCandleIngestionUseCase *ContractKCandleIngestionUseCase) StartSymbolHistorySync(
	executionContext context.Context, syncDto kcandle.KCandleHistorySyncDto, ceilingDays int,
) (ContractKCandleHistorySyncRunDto, error) {
	lookback, lookbackError := kcandle.NewKCandleHistoryLookbackDomain(
		syncDto.LookbackDays, ceilingDays)
	if lookbackError != nil {
		return ContractKCandleHistorySyncRunDto{}, lookbackError
	}

	registeredSymbol, ingestionDomain, reachError := contractKCandleIngestionUseCase.
		reachSymbolOnDemand(executionContext, syncDto.Symbol)
	if reachError != nil {
		return ContractKCandleHistorySyncRunDto{}, reachError
	}

	target := kcandle.KCandleIngestionTargetVo{
		Symbol: registeredSymbol.Symbol, Market: contractKCandleIngestionUseCase.roundTheClockMarket,
	}
	chunks := ingestionDomain.HistoryChunks(target.Symbol, target.Market.Value(), lookback.Duration())
	// Statistics use the same clock reading and lookback so both histories cover the same stretch.
	positionStatisticHistory := contractmarketdata.NewContractPositionStatisticHistoryDomain(
		ingestionDomain.CurrentTime(), lookback.Duration())

	syncRun, startError := contractKCandleIngestionUseCase.historySyncs.Start(
		executionContext, ContractKCandleHistorySyncRun{
			Symbol:                     target.Symbol,
			LookbackDays:               syncDto.LookbackDays,
			Status:                     string(kcandle.KCandleHistorySyncRunning),
			ReplicaName:                contractKCandleIngestionUseCase.replicaName,
			TotalChunks:                len(chunks),
			StartedAt:                  ingestionDomain.CurrentTime(),
			PositionStatisticTotalDays: len(positionStatisticHistory.Days()),
		})
	if startError != nil {
		return ContractKCandleHistorySyncRunDto{}, startError
	}

	syncRunDomain := NewContractKCandleHistorySyncRunDomain(syncRun)
	go contractKCandleIngestionUseCase.historySyncs.Carry(syncRunDomain, func(workContext context.Context) error {
		walkError := contractKCandleIngestionUseCase.ingester.WalkHistory(workContext, ingestionDomain, target, chunks,
			func(completedChunks int, symbolReport kcandle.KCandleSymbolIngestionReportDto) {
				syncRunDomain.NoteCandles(completedChunks, symbolReport)
				contractKCandleIngestionUseCase.historySyncs.SaveProgress(syncRunDomain)
			})
		if walkError != nil {
			return walkError
		}

		// The candle source refusing does not skip the statistics, which come from a different source.
		return contractKCandleIngestionUseCase.positionStatisticUseCase.SyncHistory(
			workContext, target.Symbol, positionStatisticHistory,
			func(progress contractmarketdata.ContractPositionStatisticSyncProgressDto) {
				syncRunDomain.NotePositionStatistics(progress)
				contractKCandleIngestionUseCase.historySyncs.SaveProgress(syncRunDomain)
			})
	})

	return syncRun.ToDto(), nil
}

func (contractKCandleIngestionUseCase *ContractKCandleIngestionUseCase) GetSymbolHistorySync(
	executionContext context.Context, id uint,
) (ContractKCandleHistorySyncRunDto, error) {
	syncRun, findError := contractKCandleIngestionUseCase.historySyncs.Get(executionContext, id)
	if findError != nil {
		return ContractKCandleHistorySyncRunDto{}, findError
	}

	return syncRun.ToDto(), nil
}

// FailInterruptedWork fails the contract runs cut off by a replica that is gone and returns how many.
func (contractKCandleIngestionUseCase *ContractKCandleIngestionUseCase) FailInterruptedWork(
	executionContext context.Context, liveReplicaNames []string,
) (int, error) {
	return contractKCandleIngestionUseCase.historySyncs.FailInterrupted(executionContext, liveReplicaNames)
}

// reachSymbolOnDemand validates the name, settles the rules and finds the registration for the on-demand fetches.
func (contractKCandleIngestionUseCase *ContractKCandleIngestionUseCase) reachSymbolOnDemand(
	executionContext context.Context, symbol string,
) (tradingsymbol.ContractTradingSymbol, kcandle.KCandleIngestionDomain, error) {
	contractSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(symbol))
	if symbolError != nil {
		return tradingsymbol.ContractTradingSymbol{}, kcandle.KCandleIngestionDomain{},
			fmt.Errorf("%w: %w", tradingsymbol.ErrTradingSymbolNamed, symbolError)
	}

	ingestionDomain, buildError := contractKCandleIngestionUseCase.buildIngestionDomain()
	if buildError != nil {
		return tradingsymbol.ContractTradingSymbol{}, kcandle.KCandleIngestionDomain{}, buildError
	}

	registeredSymbol, isRegistered, findError := contractKCandleIngestionUseCase.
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
func (contractKCandleIngestionUseCase *ContractKCandleIngestionUseCase) prepareRun(
	executionContext context.Context,
) ([]tradingsymbol.ContractTradingSymbol, kcandle.KCandleIngestionDomain, error) {
	ingestionDomain, buildError := contractKCandleIngestionUseCase.buildIngestionDomain()
	if buildError != nil {
		return nil, kcandle.KCandleIngestionDomain{}, buildError
	}

	watchedSymbols, findError := contractKCandleIngestionUseCase.contractTradingSymbolReader.
		FindWatched(executionContext)
	if findError != nil {
		return nil, kcandle.KCandleIngestionDomain{}, findError
	}

	return watchedSymbols, ingestionDomain, nil
}

func (contractKCandleIngestionUseCase *ContractKCandleIngestionUseCase) buildIngestionDomain() (
	kcandle.KCandleIngestionDomain, error,
) {
	return kcandle.NewKCandleIngestionDomain(
		contractKCandleIngestionUseCase.now(),
		contractKCandleIngestionUseCase.roundCandleCount,
		contractKCandleIngestionUseCase.backfillLookback,
	)
}

// backfillWindowOf starts where each contract's history left off, capped by the lookback.
func (contractKCandleIngestionUseCase *ContractKCandleIngestionUseCase) backfillWindowOf(
	executionContext context.Context, ingestionDomain kcandle.KCandleIngestionDomain,
) func(kcandle.KCandleIngestionTargetVo) (market.KCandleFetchWindowVo, error) {
	return func(target kcandle.KCandleIngestionTargetVo) (market.KCandleFetchWindowVo, error) {
		return contractKCandleIngestionUseCase.ingester.BackfillWindow(executionContext, ingestionDomain, target)
	}
}

// ingestSymbols uses a plain WaitGroup, not errgroup, so one failing contract does not cancel the rest.
func (contractKCandleIngestionUseCase *ContractKCandleIngestionUseCase) ingestSymbols(
	executionContext context.Context,
	symbols []tradingsymbol.ContractTradingSymbol,
	ingestionDomain kcandle.KCandleIngestionDomain,
	windowOf func(target kcandle.KCandleIngestionTargetVo) (market.KCandleFetchWindowVo, error),
) kcandle.KCandleIngestionReportDto {
	symbolReports := make([]kcandle.KCandleSymbolIngestionReportDto, len(symbols))

	var waitGroup sync.WaitGroup
	for index, symbol := range symbols {
		waitGroup.Go(func() {
			symbolReports[index] = contractKCandleIngestionUseCase.ingester.IngestWindow(
				executionContext, ingestionDomain, kcandle.KCandleIngestionTargetVo{
					Symbol: symbol.Symbol, Market: contractKCandleIngestionUseCase.roundTheClockMarket,
				}, windowOf)
		})
	}
	waitGroup.Wait()

	return kcandle.KCandleIngestionReportDto{SymbolReports: symbolReports}
}
