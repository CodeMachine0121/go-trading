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

// ContractKCandleIngestionUseCase keeps stored contract K candles current, reusing KCandleIngestionDomain's window
// logic; contracts never close, so there are no holidays or sessions.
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

// RunScheduledRound fetches and upserts the newest closed candles for every watched contract, reporting per-contract
// failures instead of returning an error.
func (u *ContractKCandleIngestionUseCase) RunScheduledRound(
	ctx context.Context,
) (kcandle.KCandleIngestionReportDto, error) {
	watchedSymbols, ingestionDomain, err := u.prepareRun(
		ctx)
	if err != nil {
		return kcandle.KCandleIngestionReportDto{}, err
	}

	return u.ingestSymbols(ctx, watchedSymbols, ingestionDomain,
		func(target kcandle.KCandleIngestionTargetVo) (market.KCandleFetchWindowVo, error) {
			return ingestionDomain.ScheduledWindow(target.Symbol, target.Market.Value()), nil
		}), nil
}

// RunBackfill closes each watched contract's gap within the lookback; up-to-date contracts are not fetched.
func (u *ContractKCandleIngestionUseCase) RunBackfill(
	ctx context.Context,
) (kcandle.KCandleIngestionReportDto, error) {
	watchedSymbols, ingestionDomain, err := u.prepareRun(
		ctx)
	if err != nil {
		return kcandle.KCandleIngestionReportDto{}, err
	}

	return u.ingestSymbols(ctx, watchedSymbols, ingestionDomain,
		u.backfillWindowOf(ctx, ingestionDomain)), nil
}

// CatchUpSymbol closes one contract's gap on demand; it looks the contract up by name because charts can open unwatched
// contracts.
func (u *ContractKCandleIngestionUseCase) CatchUpSymbol(
	ctx context.Context, symbol string,
) (kcandle.KCandleIngestionReportDto, error) {
	registeredSymbol, ingestionDomain, err := u.
		reachSymbolOnDemand(ctx, symbol)
	if err != nil {
		return kcandle.KCandleIngestionReportDto{}, err
	}

	return u.ingestSymbols(
		ctx,
		[]tradingsymbol.ContractTradingSymbol{registeredSymbol},
		ingestionDomain,
		u.backfillWindowOf(ctx, ingestionDomain),
	), nil
}

// StartSymbolHistorySync validates and records a history sync (candles, then position statistics) and returns the run
// before fetching starts, since years of paced requests cannot hold a connection.
func (u *ContractKCandleIngestionUseCase) StartSymbolHistorySync(
	ctx context.Context, syncDto kcandle.KCandleHistorySyncDto, ceilingDays int,
) (ContractKCandleHistorySyncRunDto, error) {
	lookback, err := kcandle.NewKCandleHistoryLookbackDomain(
		syncDto.LookbackDays, ceilingDays)
	if err != nil {
		return ContractKCandleHistorySyncRunDto{}, err
	}

	registeredSymbol, ingestionDomain, err := u.
		reachSymbolOnDemand(ctx, syncDto.Symbol)
	if err != nil {
		return ContractKCandleHistorySyncRunDto{}, err
	}

	target := kcandle.KCandleIngestionTargetVo{
		Symbol: registeredSymbol.Symbol, Market: u.roundTheClockMarket,
	}
	chunks := ingestionDomain.HistoryChunks(target.Symbol, target.Market.Value(), lookback.Duration())
	// Statistics use the same clock reading and lookback so both histories cover the same stretch.
	positionStatisticHistory := contractmarketdata.NewContractPositionStatisticHistoryDomain(
		ingestionDomain.CurrentTime(), lookback.Duration())

	syncRun, err := u.historySyncs.Start(
		ctx, ContractKCandleHistorySyncRun{
			Symbol:                     target.Symbol,
			LookbackDays:               syncDto.LookbackDays,
			Status:                     string(kcandle.KCandleHistorySyncRunning),
			ReplicaName:                u.replicaName,
			TotalChunks:                len(chunks),
			StartedAt:                  ingestionDomain.CurrentTime(),
			PositionStatisticTotalDays: len(positionStatisticHistory.Days()),
		})
	if err != nil {
		return ContractKCandleHistorySyncRunDto{}, err
	}

	syncRunDomain := NewContractKCandleHistorySyncRunDomain(syncRun)
	go u.historySyncs.Carry(syncRunDomain, func(workContext context.Context) error {
		walkError := u.ingester.WalkHistory(workContext, ingestionDomain, target, chunks,
			func(completedChunks int, symbolReport kcandle.KCandleSymbolIngestionReportDto) {
				syncRunDomain.NoteCandles(completedChunks, symbolReport)
				u.historySyncs.SaveProgress(syncRunDomain)
			})
		if walkError != nil {
			return walkError
		}

		// The candle source refusing does not skip the statistics, which come from a different source.
		return u.positionStatisticUseCase.SyncHistory(
			workContext, target.Symbol, positionStatisticHistory,
			func(progress contractmarketdata.ContractPositionStatisticSyncProgressDto) {
				syncRunDomain.NotePositionStatistics(progress)
				u.historySyncs.SaveProgress(syncRunDomain)
			})
	})

	return syncRun.ToDto(), nil
}

func (u *ContractKCandleIngestionUseCase) GetSymbolHistorySync(
	ctx context.Context, id uint,
) (ContractKCandleHistorySyncRunDto, error) {
	syncRun, err := u.historySyncs.Get(ctx, id)
	if err != nil {
		return ContractKCandleHistorySyncRunDto{}, err
	}

	return syncRun.ToDto(), nil
}

// FailInterruptedWork fails the contract runs cut off by a replica that is gone and returns how many.
func (u *ContractKCandleIngestionUseCase) FailInterruptedWork(
	ctx context.Context, liveReplicaNames []string,
) (int, error) {
	return u.historySyncs.FailInterrupted(ctx, liveReplicaNames)
}

// reachSymbolOnDemand validates the name, settles the rules and finds the registration for the on-demand fetches.
func (u *ContractKCandleIngestionUseCase) reachSymbolOnDemand(
	ctx context.Context, symbol string,
) (tradingsymbol.ContractTradingSymbol, kcandle.KCandleIngestionDomain, error) {
	contractSymbol, err := market.NewTradingSymbolDomain(strings.TrimSpace(symbol))
	if err != nil {
		return tradingsymbol.ContractTradingSymbol{}, kcandle.KCandleIngestionDomain{},
			fmt.Errorf("%w: %w", tradingsymbol.ErrTradingSymbolNamed, err)
	}

	ingestionDomain, err := u.buildIngestionDomain()
	if err != nil {
		return tradingsymbol.ContractTradingSymbol{}, kcandle.KCandleIngestionDomain{}, err
	}

	registeredSymbol, isRegistered, err := u.
		contractTradingSymbolReader.FindBySymbol(ctx, contractSymbol.Value())
	if err != nil {
		return tradingsymbol.ContractTradingSymbol{}, kcandle.KCandleIngestionDomain{}, err
	}

	if !isRegistered {
		return tradingsymbol.ContractTradingSymbol{}, kcandle.KCandleIngestionDomain{},
			fmt.Errorf("%w: %s", tradingsymbol.ErrTradingSymbolNotRegistered, contractSymbol.Value())
	}

	return registeredSymbol, ingestionDomain, nil
}

// prepareRun reads the clock and watchlist once so the whole run shares them.
func (u *ContractKCandleIngestionUseCase) prepareRun(
	ctx context.Context,
) ([]tradingsymbol.ContractTradingSymbol, kcandle.KCandleIngestionDomain, error) {
	ingestionDomain, err := u.buildIngestionDomain()
	if err != nil {
		return nil, kcandle.KCandleIngestionDomain{}, err
	}

	watchedSymbols, err := u.contractTradingSymbolReader.
		ListWatched(ctx)
	if err != nil {
		return nil, kcandle.KCandleIngestionDomain{}, err
	}

	return watchedSymbols, ingestionDomain, nil
}

func (u *ContractKCandleIngestionUseCase) buildIngestionDomain() (
	kcandle.KCandleIngestionDomain, error,
) {
	return kcandle.NewKCandleIngestionDomain(
		u.now(),
		u.roundCandleCount,
		u.backfillLookback,
	)
}

// backfillWindowOf starts where each contract's history left off, capped by the lookback.
func (u *ContractKCandleIngestionUseCase) backfillWindowOf(
	ctx context.Context, ingestionDomain kcandle.KCandleIngestionDomain,
) func(kcandle.KCandleIngestionTargetVo) (market.KCandleFetchWindowVo, error) {
	return func(target kcandle.KCandleIngestionTargetVo) (market.KCandleFetchWindowVo, error) {
		return u.ingester.BackfillWindow(ctx, ingestionDomain, target)
	}
}

// ingestSymbols uses a plain WaitGroup, not errgroup, so one failing contract does not cancel the rest.
func (u *ContractKCandleIngestionUseCase) ingestSymbols(
	ctx context.Context,
	symbols []tradingsymbol.ContractTradingSymbol,
	ingestionDomain kcandle.KCandleIngestionDomain,
	windowOf func(target kcandle.KCandleIngestionTargetVo) (market.KCandleFetchWindowVo, error),
) kcandle.KCandleIngestionReportDto {
	symbolReports := make([]kcandle.KCandleSymbolIngestionReportDto, len(symbols))

	var waitGroup sync.WaitGroup
	for index, symbol := range symbols {
		waitGroup.Go(func() {
			symbolReports[index] = u.ingester.IngestWindow(
				ctx, ingestionDomain, kcandle.KCandleIngestionTargetVo{
					Symbol: symbol.Symbol, Market: u.roundTheClockMarket,
				}, windowOf)
		})
	}
	waitGroup.Wait()

	return kcandle.KCandleIngestionReportDto{SymbolReports: symbolReports}
}
