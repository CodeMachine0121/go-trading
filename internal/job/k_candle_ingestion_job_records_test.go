package job

import (
	"context"
	"errors"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type recordedLines struct {
	lines chan string
}

func (r recordedLines) Write(line []byte) (int, error) {
	r.lines <- string(line)

	return len(line), nil
}

func captureRecords(t *testing.T) recordedLines {
	t.Helper()

	recorded := recordedLines{lines: make(chan string, 64)}
	previousOutput := log.Writer()
	log.SetOutput(recorded)
	t.Cleanup(func() { log.SetOutput(previousOutput) })

	return recorded
}

func (r recordedLines) waitFor(t *testing.T, wanted string) string {
	t.Helper()

	deadline := time.After(2 * time.Second)
	for {
		select {
		case line := <-r.lines:
			if strings.Contains(line, wanted) {
				return line
			}
		case <-deadline:
			t.Fatalf("nothing was recorded containing %q", wanted)
			return ""
		}
	}
}

func brokenKCandle(openTime time.Time) kcandle.MarketKCandleVo {
	return kcandle.MarketKCandleVo{
		Symbol:              "BTCUSDT",
		OpenTime:            openTime,
		Open:                decimal.RequireFromString("100"),
		High:                decimal.RequireFromString("90"),
		Low:                 decimal.RequireFromString("100"),
		Close:               decimal.RequireFromString("110"),
		Volume:              decimal.RequireFromString("11"),
		QuoteVolume:         decimal.NewNullDecimal(decimal.RequireFromString("1200")),
		TakerBuyBaseVolume:  decimal.NewNullDecimal(decimal.RequireFromString("5")),
		TakerBuyQuoteVolume: decimal.NewNullDecimal(decimal.RequireFromString("600")),
	}
}

// startJobWith uses an interval long enough that only the backfill runs.
func startJobWith(
	t *testing.T,
	roundCandleCount int,
	fetch func(_ context.Context, window market.KCandleFetchWindowVo) ([]kcandle.MarketKCandleVo, error),
) {
	t.Helper()

	startJobEvery(t, time.Hour, roundCandleCount, fetch)
}

func startJobEvery(
	t *testing.T,
	interval time.Duration,
	roundCandleCount int,
	fetch func(_ context.Context, window market.KCandleFetchWindowVo) ([]kcandle.MarketKCandleVo, error),
) {
	t.Helper()

	kCandleRepository := kcandle.NewMockKCandleRepository(t)
	marketDataProxy := kcandle.NewMockMarketDataProxy(t)
	now := func() time.Time { return currentTime }
	sleep := func(time.Duration) { t.Error("a round waited, although no call failed") }
	kCandleRepository.EXPECT().ListLatest(mock.Anything, mock.Anything, 1).
		Return([]kcandle.KCandle{}, nil).Maybe()
	kCandleRepository.EXPECT().Save(mock.Anything, mock.Anything).Return(kcandle.KCandle{}, nil).Maybe()
	marketDataProxy.EXPECT().FetchKCandles(mock.Anything, mock.Anything).RunAndReturn(fetch).Maybe()

	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	tradingSymbolRepository.EXPECT().ListWatched(mock.Anything).Return([]tradingsymbol.TradingSymbol{
		{Symbol: "BTCUSDT", Market: string(market.MarketCrypto), IsWatched: true},
	}, nil).Maybe()

	ingestionJob := NewKCandleIngestionJob(
		kcandle.NewKCandleIngestionUseCase(
			kCandleRepository, kcandle.NewMockKCandleHistorySyncRunRepository(t), tradingSymbolRepository, marketDataProxy, now, sleep,
			market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
			roundCandleCount, lookback, 2, "replica-under-test"),
		onDuty(t), interval)
	t.Cleanup(ingestionJob.Stop)
	ingestionJob.Start(t.Context())
}

func TestKCandleIngestionJob_RecordsWhichSymbolTheSourceWouldNotAnswerFor(t *testing.T) {
	recorded := captureRecords(t)

	startJobWith(t, roundCandleCount,
		func(_ context.Context, window market.KCandleFetchWindowVo) ([]kcandle.MarketKCandleVo, error) {
			return nil, errors.New("market source unreachable")
		})

	line := recorded.waitFor(t, "got no answer")
	assert.Contains(t, line, "BTCUSDT")
	assert.Contains(t, line, "market source unreachable")
}

func TestKCandleIngestionJob_RecordsWhichCandleBrokeWhichRule(t *testing.T) {
	recorded := captureRecords(t)

	startJobWith(t, roundCandleCount,
		func(_ context.Context, window market.KCandleFetchWindowVo) ([]kcandle.MarketKCandleVo, error) {
			return []kcandle.MarketKCandleVo{brokenKCandle(scheduledWindowStart)}, nil
		})

	line := recorded.waitFor(t, "skipped")
	assert.Contains(t, line, "BTCUSDT")
	assert.Contains(t, line, scheduledWindowStart.Format(time.RFC3339))
	assert.Contains(t, line, "最高價不得低於最低價")
}

func TestKCandleIngestionJob_RecordsARunThatCouldNotHappenAtAll(t *testing.T) {
	recorded := captureRecords(t)

	startJobWith(t, 0, func(_ context.Context, window market.KCandleFetchWindowVo) ([]kcandle.MarketKCandleVo, error) {
		return []kcandle.MarketKCandleVo{}, nil
	})

	assert.Contains(t, recorded.waitFor(t, "did not run"), "backfill")
}

func TestKCandleIngestionJob_RoundsKeepComingAfterAWholeRoundFails(t *testing.T) {
	recorded := captureRecords(t)

	startJobEvery(t, 20*time.Millisecond, roundCandleCount,
		func(_ context.Context, window market.KCandleFetchWindowVo) ([]kcandle.MarketKCandleVo, error) {
			return nil, errors.New("market source unreachable")
		})

	// A failed backfill and a failed round must not stop the next round.
	recorded.waitFor(t, "backfill got no answer")
	recorded.waitFor(t, "scheduled round got no answer")
	assert.Contains(t, recorded.waitFor(t, "scheduled round got no answer"), "BTCUSDT")
}

func soundKCandle(openTime time.Time) kcandle.MarketKCandleVo {
	marketKCandle := brokenKCandle(openTime)
	marketKCandle.High = decimal.RequireFromString("120")
	marketKCandle.Low = decimal.RequireFromString("90")

	return marketKCandle
}

func TestKCandleIngestionJob_ARoundWithNothingWrongRecordsNothing(t *testing.T) {
	recorded := captureRecords(t)
	fetched := make(chan struct{}, 64)

	startJobEvery(t, 20*time.Millisecond, roundCandleCount,
		func(_ context.Context, window market.KCandleFetchWindowVo) ([]kcandle.MarketKCandleVo, error) {
			fetched <- struct{}{}
			return []kcandle.MarketKCandleVo{soundKCandle(scheduledWindowStart)}, nil
		})

	waitForFetch(t, fetched)
	waitForFetch(t, fetched)

	assert.Empty(t, recorded.lines)
}

func waitForFetch(t *testing.T, fetched chan struct{}) {
	t.Helper()

	select {
	case <-fetched:
	case <-time.After(2 * time.Second):
		t.Fatal("the job never reached the market source")
	}
}

func TestKCandleIngestionJob_ABackfillThatCouldNotRunIsTriedAgainNextRound(t *testing.T) {
	recorded := captureRecords(t)

	startJobEvery(t, 20*time.Millisecond, 0, func(_ context.Context, window market.KCandleFetchWindowVo) ([]kcandle.MarketKCandleVo, error) {
		return []kcandle.MarketKCandleVo{}, nil
	})

	recorded.waitFor(t, "backfill did not run")
	assert.Contains(t, recorded.waitFor(t, "did not run"), "backfill",
		"the round after a failed backfill backfills again rather than keeping up over the gap")
}
