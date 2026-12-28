package job

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/mock"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/replica"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testInterval     = 20 * time.Millisecond
	roundCandleCount = 5
	lookback         = 24 * time.Hour
	currentHour      = 9
	currentMinute    = 7
)

var currentTime = time.Date(2026, 8, 30, currentHour, currentMinute, 0, 0, time.UTC)

// scheduledWindowStart is four candles back from the newest closed one.
var scheduledWindowStart = time.Date(2026, 8, 30, 9, 2, 0, 0, time.UTC)

type jobUnderTest struct {
	job             *KCandleIngestionJob
	stages          chan string
	backfillSymbols chan string
}

// newJobUnderTest records, in order, which half of the job reached the outside world.
func newJobUnderTest(t *testing.T, symbols []string) jobUnderTest {
	t.Helper()

	return newJobUnderTestWith(t, symbols, onDuty(t))
}

func newJobUnderTestWith(
	t *testing.T, symbols []string, jobLeadershipUseCase *replica.JobLeadershipUseCase,
) jobUnderTest {
	t.Helper()

	kCandleRepository := kcandle.NewMockKCandleRepository(t)
	marketDataProxy := kcandle.NewMockMarketDataProxy(t)
	now := func() time.Time { return currentTime }
	sleep := func(time.Duration) { t.Error("a round waited, although no call failed") }

	stages := make(chan string, 64)
	backfillSymbols := make(chan string, 64)

	kCandleRepository.EXPECT().ListLatest(mock.Anything, mock.Anything, 1).
		RunAndReturn(func(_ context.Context, symbol string, limit int) ([]kcandle.KCandle, error) {
			stages <- "backfill"
			backfillSymbols <- symbol
			return []kcandle.KCandle{}, nil
		}).Maybe()
	marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, window market.KCandleFetchWindowVo) ([]kcandle.MarketKCandleVo, error) {
			if window.StartTime.Equal(scheduledWindowStart) {
				stages <- "scheduled round"
			}
			return []kcandle.MarketKCandleVo{}, nil
		}).Maybe()

	watchedSymbols := make([]tradingsymbol.TradingSymbol, 0, len(symbols))
	for _, symbol := range symbols {
		watchedSymbols = append(watchedSymbols, tradingsymbol.TradingSymbol{
			Symbol: symbol, Market: string(market.MarketCrypto), IsWatched: true,
		})
	}
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	tradingSymbolRepository.EXPECT().
		ListWatched(mock.Anything).Return(watchedSymbols, nil).Maybe()

	ingestionJob := NewKCandleIngestionJob(
		kcandle.NewKCandleIngestionUseCase(
			kCandleRepository, kcandle.NewMockKCandleHistorySyncRunRepository(t), tradingSymbolRepository, marketDataProxy, now, sleep,
			market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
			roundCandleCount, lookback, 2, "replica-under-test"),
		jobLeadershipUseCase, testInterval)
	t.Cleanup(ingestionJob.Stop)

	return jobUnderTest{job: ingestionJob, stages: stages, backfillSymbols: backfillSymbols}
}

func nextFrom(t *testing.T, events chan string) string {
	t.Helper()

	select {
	case event := <-events:
		return event
	case <-time.After(2 * time.Second):
		t.Fatal("the job produced nothing in time")
		return ""
	}
}

func TestKCandleIngestionJob_BackfillsBeforeItStartsKeepingUp(t *testing.T) {
	underTest := newJobUnderTest(t, []string{"BTCUSDT"})

	underTest.job.Start(t.Context())

	assert.Equal(t, "backfill", nextFrom(t, underTest.stages))
	assert.Equal(t, "scheduled round", nextFrom(t, underTest.stages))
}

func TestKCandleIngestionJob_KeepsRunningRoundsAtItsInterval(t *testing.T) {
	underTest := newJobUnderTest(t, []string{"BTCUSDT"})

	underTest.job.Start(t.Context())

	require.Equal(t, "backfill", nextFrom(t, underTest.stages))
	assert.Equal(t, "scheduled round", nextFrom(t, underTest.stages))
	assert.Equal(t, "scheduled round", nextFrom(t, underTest.stages))
}

func TestKCandleIngestionJob_WorksFromItsOwnCopyOfTheWatchlist(t *testing.T) {
	watchlist := []string{"BTCUSDT"}
	underTest := newJobUnderTest(t, watchlist)
	watchlist[0] = "SOLUSDT"

	underTest.job.Start(t.Context())

	assert.Equal(t, "BTCUSDT", nextFrom(t, underTest.backfillSymbols))
}

func TestRepeatingRound_AStoppedJobRunsNoFurtherRounds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		underTest := newJobUnderTest(t, []string{"BTCUSDT"})
		underTest.job.Start(t.Context())
		require.Equal(t, "backfill", nextFrom(t, underTest.stages))
		require.Equal(t, "scheduled round", nextFrom(t, underTest.stages))

		underTest.job.Stop()
		time.Sleep(5 * testInterval)
		drain(underTest.stages)
		time.Sleep(5 * testInterval)

		assert.Empty(t, underTest.stages)
	})
}

func drain(events chan string) {
	for {
		select {
		case <-events:
		default:
			return
		}
	}
}

func TestKCandleIngestionJob_TheIntervalBetweenRoundsIsTheLengthOneKCandleCovers(t *testing.T) {
	assert.Equal(t, time.Minute, KCandleIngestionInterval)
}

// A done context must stop the job on its own, for shutdowns that never call Stop.
func TestKCandleIngestionJob_AJobWhoseContextIsDoneRunsNoFurtherRounds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		underTest := newJobUnderTest(t, []string{"BTCUSDT"})
		backgroundJobWork, giveUpOnBackgroundJobWork := context.WithCancel(t.Context())

		underTest.job.Start(backgroundJobWork)
		require.Equal(t, "backfill", nextFrom(t, underTest.stages))
		require.Equal(t, "scheduled round", nextFrom(t, underTest.stages))

		giveUpOnBackgroundJobWork()
		time.Sleep(5 * testInterval)
		drain(underTest.stages)
		time.Sleep(5 * testInterval)

		assert.Empty(t, underTest.stages)
	})
}

// slowJobUnderTest holds a scheduled round open so the interval ticks past it.
type slowJobUnderTest struct {
	job             *KCandleIngestionJob
	stages          chan string
	releaseTheRound func()
}

func newSlowJobUnderTest(t *testing.T) slowJobUnderTest {
	t.Helper()

	kCandleRepository := kcandle.NewMockKCandleRepository(t)
	marketDataProxy := kcandle.NewMockMarketDataProxy(t)
	now := func() time.Time { return currentTime }
	sleep := func(time.Duration) { t.Error("a round waited, although no call failed") }

	stages := make(chan string, 64)
	heldRound := make(chan struct{})
	releaseTheRound := sync.OnceFunc(func() { close(heldRound) })

	kCandleRepository.EXPECT().ListLatest(mock.Anything, mock.Anything, 1).
		RunAndReturn(func(_ context.Context, _ string, _ int) ([]kcandle.KCandle, error) {
			stages <- "backfill"
			return []kcandle.KCandle{}, nil
		}).Maybe()
	marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, window market.KCandleFetchWindowVo) ([]kcandle.MarketKCandleVo, error) {
			if !window.StartTime.Equal(scheduledWindowStart) {
				return []kcandle.MarketKCandleVo{}, nil
			}

			stages <- "scheduled round"
			<-heldRound

			return []kcandle.MarketKCandleVo{}, nil
		}).Maybe()

	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	tradingSymbolRepository.EXPECT().ListWatched(mock.Anything).Return([]tradingsymbol.TradingSymbol{
		{Symbol: "BTCUSDT", Market: string(market.MarketCrypto), IsWatched: true},
	}, nil).Maybe()

	ingestionJob := NewKCandleIngestionJob(
		kcandle.NewKCandleIngestionUseCase(
			kCandleRepository, kcandle.NewMockKCandleHistorySyncRunRepository(t), tradingSymbolRepository, marketDataProxy, now, sleep,
			market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
			roundCandleCount, lookback, 2, "replica-under-test"),
		onDuty(t), testInterval)
	// Released first so a failing test cannot leave the round blocked.
	t.Cleanup(releaseTheRound)
	t.Cleanup(ingestionJob.Stop)

	return slowJobUnderTest{job: ingestionJob, stages: stages, releaseTheRound: releaseTheRound}
}

// A round outrunning the interval leaves a tick waiting, so a stop races it in select; the job must still start no
// further round.
func TestRepeatingRound_AJobToldToStopStartsNoRoundFromATickThatWasAlreadyWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		underTest := newSlowJobUnderTest(t)

		underTest.job.Start(t.Context())
		require.Equal(t, "backfill", nextFrom(t, underTest.stages))
		require.Equal(t, "scheduled round", nextFrom(t, underTest.stages))

		// Held well past the interval so a tick is certainly waiting; nothing is drained so a wrongly started round
		// remains visible.
		time.Sleep(10 * testInterval)
		underTest.job.Stop()
		underTest.releaseTheRound()
		time.Sleep(10 * testInterval)

		assert.Empty(t, underTest.stages, "a job told to stop began another round")
	})
}

func TestKCandleIngestionJob_FetchesNothingWhileThisReplicaIsOffDuty(t *testing.T) {
	duty := newDuty(t, false)
	underTest := newJobUnderTestWith(t, []string{"BTCUSDT"}, duty.application)

	underTest.job.Start(t.Context())
	duty.waitForChecks(t, 3)

	assert.Empty(t, underTest.stages)
}

func TestKCandleIngestionJob_BackfillsFirstWhenItComesOnDuty(t *testing.T) {
	duty := newDuty(t, false)
	underTest := newJobUnderTestWith(t, []string{"BTCUSDT"}, duty.application)
	underTest.job.Start(t.Context())
	duty.waitForChecks(t, 2)

	duty.set(t, true)

	assert.Equal(t, "backfill", nextFrom(t, underTest.stages))
	assert.Equal(t, "scheduled round", nextFrom(t, underTest.stages))
}

func TestKCandleIngestionJob_BackfillsAgainOnEveryReturnToDuty(t *testing.T) {
	duty := newDuty(t, true)
	underTest := newJobUnderTestWith(t, []string{"BTCUSDT"}, duty.application)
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
