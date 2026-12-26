package job_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/job"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

var errJob = errors.New("contract market source unreachable")

type contractJobUnderTest struct {
	job             *job.ContractKCandleIngestionJob
	stages          chan string
	backfillSymbols chan string
}

// newContractJobUnderTest records, in order, which half of the job reached the outside world.
func newContractJobUnderTest(t *testing.T, symbols []string) contractJobUnderTest {
	t.Helper()

	return newContractJobUnderTestWith(t, symbols, onDuty(t))
}

func newContractJobUnderTestWith(
	t *testing.T, symbols []string, jobLeadershipApplication *application.JobLeadershipApplication,
) contractJobUnderTest {
	t.Helper()

	mockController := gomock.NewController(t)
	candleRepository := contractkcandle.NewMockKCandleContractRepository(mockController)
	marketDataProxy := contractkcandle.NewMockContractMarketDataProxy(mockController)
	clockProxy := mocks.NewMockIClockProxy(mockController)
	clockProxy.EXPECT().Now().Return(currentTime).AnyTimes()
	clockProxy.EXPECT().Sleep(gomock.Any()).AnyTimes()

	stages := make(chan string, 64)
	backfillSymbols := make(chan string, 64)

	candleRepository.EXPECT().FindLatest(gomock.Any(), gomock.Any(), 1).
		DoAndReturn(func(
			_ context.Context, symbol string, _ int,
		) ([]contractkcandle.KCandleContract, error) {
			stages <- "backfill"
			backfillSymbols <- symbol

			return []contractkcandle.KCandleContract{}, nil
		}).AnyTimes()
	marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, window market.KCandleFetchWindowVo,
		) ([]contractkcandle.ContractMarketKCandleVo, error) {
			if window.StartTime.Equal(scheduledWindowStart) {
				stages <- "scheduled round"
			}

			return []contractkcandle.ContractMarketKCandleVo{}, nil
		}).AnyTimes()

	watchedSymbols := make([]tradingsymbol.ContractTradingSymbol, 0, len(symbols))
	for _, symbol := range symbols {
		watchedSymbols = append(watchedSymbols,
			tradingsymbol.ContractTradingSymbol{Symbol: symbol, IsWatched: true})
	}
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
	symbolRepository.EXPECT().FindWatched(gomock.Any()).Return(watchedSymbols, nil).AnyTimes()

	ingestionJob := job.NewContractKCandleIngestionJob(
		contractkcandle.NewKCandleContractIngestionApplication(
			contractkcandle.NewContractKCandleIngestionService(
				candleRepository,
				contractkcandle.NewMockKCandleContractHistorySyncRunRepository(mockController),
				symbolRepository, marketDataProxy, clockProxy.Now, clockProxy.Sleep,
				market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
				roundCandleCount, lookback, nil, 2, "replica-under-test")),
		jobLeadershipApplication, testInterval)
	t.Cleanup(ingestionJob.Stop)

	return contractJobUnderTest{
		job: ingestionJob, stages: stages, backfillSymbols: backfillSymbols,
	}
}

func TestTheContractJobBackfillsBeforeItStartsKeepingUp(t *testing.T) {
	// A round overlapping the backfill would have both halves writing the same candle.
	underTest := newContractJobUnderTest(t, []string{"BTCUSDT"})

	underTest.job.Start(t.Context())

	assert.Equal(t, "backfill", nextFrom(t, underTest.stages))
	assert.Equal(t, "scheduled round", nextFrom(t, underTest.stages))
}

func TestTheContractJobKeepsRunningRoundsAtItsInterval(t *testing.T) {
	underTest := newContractJobUnderTest(t, []string{"BTCUSDT"})

	underTest.job.Start(t.Context())

	require.Equal(t, "backfill", nextFrom(t, underTest.stages))
	assert.Equal(t, "scheduled round", nextFrom(t, underTest.stages))
	assert.Equal(t, "scheduled round", nextFrom(t, underTest.stages))
}

func TestTheContractJobWorksFromItsOwnCopyOfTheWatchlist(t *testing.T) {
	watchlist := []string{"BTCUSDT"}
	underTest := newContractJobUnderTest(t, watchlist)
	watchlist[0] = "SOLUSDT"

	underTest.job.Start(t.Context())

	assert.Equal(t, "BTCUSDT", nextFrom(t, underTest.backfillSymbols))
}

func TestAStoppedContractJobRunsNoFurtherRounds(t *testing.T) {
	underTest := newContractJobUnderTest(t, []string{"BTCUSDT"})
	underTest.job.Start(t.Context())
	require.Equal(t, "backfill", nextFrom(t, underTest.stages))
	require.Equal(t, "scheduled round", nextFrom(t, underTest.stages))

	underTest.job.Stop()
	time.Sleep(5 * testInterval)
	drainedRounds := len(underTest.stages)
	time.Sleep(5 * testInterval)

	assert.Equal(t, drainedRounds, len(underTest.stages), "停下來之後不該再多跑任何一輪")
}

func TestAContractJobWhoseContextIsDoneRunsNoFurtherRounds(t *testing.T) {
	underTest := newContractJobUnderTest(t, []string{"BTCUSDT"})
	abandonedContext, abandon := context.WithCancel(t.Context())

	underTest.job.Start(abandonedContext)
	require.Equal(t, "backfill", nextFrom(t, underTest.stages))
	abandon()
	time.Sleep(5 * testInterval)
	drainedRounds := len(underTest.stages)
	time.Sleep(5 * testInterval)

	assert.Equal(t, drainedRounds, len(underTest.stages))
}

func TestTheContractJobWritesDownWhatWentWrongWithoutStopping(t *testing.T) {
	// One contract failing must not take the round down.
	mockController := gomock.NewController(t)
	candleRepository := contractkcandle.NewMockKCandleContractRepository(mockController)
	marketDataProxy := contractkcandle.NewMockContractMarketDataProxy(mockController)
	clockProxy := mocks.NewMockIClockProxy(mockController)
	clockProxy.EXPECT().Now().Return(currentTime).AnyTimes()
	clockProxy.EXPECT().Sleep(gomock.Any()).AnyTimes()
	candleRepository.EXPECT().FindLatest(gomock.Any(), gomock.Any(), 1).
		Return([]contractkcandle.KCandleContract{}, nil).AnyTimes()
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
	symbolRepository.EXPECT().FindWatched(gomock.Any()).Return(
		[]tradingsymbol.ContractTradingSymbol{{Symbol: "BTCUSDT", IsWatched: true}}, nil).AnyTimes()

	rounds := make(chan struct{}, 64)
	marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, _ market.KCandleFetchWindowVo,
		) ([]contractkcandle.ContractMarketKCandleVo, error) {
			rounds <- struct{}{}

			return nil, errJob
		}).AnyTimes()

	ingestionJob := job.NewContractKCandleIngestionJob(
		contractkcandle.NewKCandleContractIngestionApplication(
			contractkcandle.NewContractKCandleIngestionService(
				candleRepository,
				contractkcandle.NewMockKCandleContractHistorySyncRunRepository(mockController),
				symbolRepository, marketDataProxy, clockProxy.Now, clockProxy.Sleep,
				market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
				roundCandleCount, lookback, nil, 2, "replica-under-test")),
		onDuty(t), testInterval)
	t.Cleanup(ingestionJob.Stop)

	ingestionJob.Start(t.Context())

	// A second round proves the first failure did not end the job.
	for range 2 {
		select {
		case <-rounds:
		case <-time.After(2 * time.Second):
			t.Fatal("來源一直拒絕時，job 應該照樣繼續跑下一輪")
		}
	}
}

func contractJobReaching(
	t *testing.T,
	watchedSymbols func() ([]tradingsymbol.ContractTradingSymbol, error),
	venueAnswer func() ([]contractkcandle.ContractMarketKCandleVo, error),
) *job.ContractKCandleIngestionJob {
	t.Helper()

	mockController := gomock.NewController(t)
	candleRepository := contractkcandle.NewMockKCandleContractRepository(mockController)
	marketDataProxy := contractkcandle.NewMockContractMarketDataProxy(mockController)
	clockProxy := mocks.NewMockIClockProxy(mockController)
	clockProxy.EXPECT().Now().Return(currentTime).AnyTimes()
	clockProxy.EXPECT().Sleep(gomock.Any()).AnyTimes()
	candleRepository.EXPECT().FindLatest(gomock.Any(), gomock.Any(), 1).
		Return([]contractkcandle.KCandleContract{}, nil).AnyTimes()
	candleRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		Return(contractkcandle.KCandleContract{}, nil).AnyTimes()
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
	symbolRepository.EXPECT().FindWatched(gomock.Any()).
		DoAndReturn(func(_ context.Context) ([]tradingsymbol.ContractTradingSymbol, error) {
			return watchedSymbols()
		}).AnyTimes()
	marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, _ market.KCandleFetchWindowVo,
		) ([]contractkcandle.ContractMarketKCandleVo, error) {
			return venueAnswer()
		}).AnyTimes()

	ingestionJob := job.NewContractKCandleIngestionJob(
		contractkcandle.NewKCandleContractIngestionApplication(
			contractkcandle.NewContractKCandleIngestionService(
				candleRepository,
				contractkcandle.NewMockKCandleContractHistorySyncRunRepository(mockController),
				symbolRepository, marketDataProxy, clockProxy.Now, clockProxy.Sleep,
				market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
				roundCandleCount, lookback, nil, 2, "replica-under-test")),
		onDuty(t), testInterval)
	t.Cleanup(ingestionJob.Stop)

	return ingestionJob
}

func TestTheContractJobSurvivesARoundItCouldNotEvenStart(t *testing.T) {
	// An unreadable watchlist ends the round early; the job logs it and carries on.
	readAttempts := make(chan struct{}, 64)
	ingestionJob := contractJobReaching(t,
		func() ([]tradingsymbol.ContractTradingSymbol, error) {
			readAttempts <- struct{}{}

			return nil, errJob
		},
		func() ([]contractkcandle.ContractMarketKCandleVo, error) {
			return []contractkcandle.ContractMarketKCandleVo{}, nil
		})

	ingestionJob.Start(t.Context())

	for range 2 {
		select {
		case <-readAttempts:
		case <-time.After(2 * time.Second):
			t.Fatal("讀不到追蹤名單時，job 應該照樣繼續跑下一輪")
		}
	}
}

func TestTheContractJobWritesDownEveryCandleItHadToSkip(t *testing.T) {
	// A minute missing its mark price is skipped and named individually in the log.
	rounds := make(chan struct{}, 64)
	withoutMarkPrice := contractkcandle.ContractMarketKCandleVo{
		Symbol:              "BTCUSDT",
		OpenTime:            time.Date(2026, 8, 30, 9, 5, 0, 0, time.UTC),
		Open:                decimal.RequireFromString("100"),
		High:                decimal.RequireFromString("120"),
		Low:                 decimal.RequireFromString("90"),
		Close:               decimal.RequireFromString("110"),
		Volume:              decimal.RequireFromString("11"),
		QuoteVolume:         decimal.RequireFromString("1200"),
		TakerBuyBaseVolume:  decimal.RequireFromString("5"),
		TakerBuyQuoteVolume: decimal.RequireFromString("600"),
		TradeCount:          7,
	}
	ingestionJob := contractJobReaching(t,
		func() ([]tradingsymbol.ContractTradingSymbol, error) {
			return []tradingsymbol.ContractTradingSymbol{{Symbol: "BTCUSDT", IsWatched: true}}, nil
		},
		func() ([]contractkcandle.ContractMarketKCandleVo, error) {
			rounds <- struct{}{}

			return []contractkcandle.ContractMarketKCandleVo{withoutMarkPrice}, nil
		})

	ingestionJob.Start(t.Context())

	for range 2 {
		select {
		case <-rounds:
		case <-time.After(2 * time.Second):
			t.Fatal("跳過整批 K 線時，job 應該照樣繼續跑下一輪")
		}
	}
}

func TestTheContractJobFetchesNothingWhileThisReplicaIsOffDuty(t *testing.T) {
	duty := newDuty(t, false)
	underTest := newContractJobUnderTestWith(t, []string{"BTCUSDT"}, duty.application)

	underTest.job.Start(t.Context())
	duty.waitForChecks(t, 3)

	assert.Empty(t, underTest.stages)
}

func TestTheContractJobBackfillsAgainOnEveryReturnToDuty(t *testing.T) {
	duty := newDuty(t, true)
	underTest := newContractJobUnderTestWith(t, []string{"BTCUSDT"}, duty.application)
	underTest.job.Start(t.Context())
	require.Equal(t, "backfill", nextFrom(t, underTest.stages))
	require.Equal(t, "scheduled round", nextFrom(t, underTest.stages))

	duty.set(t, false)
	duty.waitForChecks(t, 2)
	drain(underTest.stages)
	duty.set(t, true)

	assert.Equal(t, "backfill", nextFrom(t, underTest.stages))
	assert.Equal(t, "scheduled round", nextFrom(t, underTest.stages))
}

func TestTheContractJobTriesABackfillThatCouldNotRunAgainNextRound(t *testing.T) {
	recorded := captureRecords(t)
	ingestionJob := contractJobReaching(t,
		func() ([]tradingsymbol.ContractTradingSymbol, error) { return nil, errJob },
		func() ([]contractkcandle.ContractMarketKCandleVo, error) { return nil, nil })

	ingestionJob.Start(t.Context())

	recorded.waitFor(t, "contract k candle backfill did not run")
	assert.Contains(t, recorded.waitFor(t, "did not run"), "backfill",
		"the round after a failed backfill backfills again rather than keeping up over the gap")
}
