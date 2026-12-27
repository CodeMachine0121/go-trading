package livefollow

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// A database that hangs costs only what no longer fits in the queue, and every one dropped is named.
func TestClosedCandlesBeyondTheQueueAreDroppedAndNamed(t *testing.T) {
	logged := recordLog(t)
	feed := newLiveFeed()
	testBed := newFollowTestBed(t, func(string) (<-chan LiveKCandleVo, error) { return feed.kCandles, nil })
	writing, letWritesThrough := make(chan struct{}, 1), make(chan struct{})
	testBed.kCandleReposit.EXPECT().Save(mock.Anything, mock.Anything).RunAndReturn(
		func(context.Context, kcandle.KCandle) (kcandle.KCandle, error) {
			select {
			case writing <- struct{}{}:
			default:
			}
			<-letWritesThrough

			return kcandle.KCandle{}, nil
		}).Times(1 + closedKCandleQueueSize)
	_, watchError := testBed.useCase.WatchKCandles(t.Context(), "BTCUSDT")
	require.NoError(t, watchError)
	reportClosedMinute := func(minutesBack int) {
		feed.report(liveKCandleAt(followOpenTime.Add(-time.Duration(minutesBack)*time.Minute), "118", true))
	}

	reportClosedMinute(0)
	<-writing
	for minutesBack := 1; minutesBack <= closedKCandleQueueSize+2; minutesBack++ {
		reportClosedMinute(minutesBack)
	}

	const dropped = "not stored live, the queue is full; the scheduled round will store it"
	require.Eventually(t, func() bool { return strings.Count(logged.text(), dropped) == 2 },
		2*time.Second, 5*time.Millisecond)
	close(letWritesThrough)
	testBed.useCase.Stop()

	assert.Contains(t, logged.text(), "live k candle follow: BTCUSDT at 2026-09-03 04:48:00 +0000 UTC "+dropped)
	assert.Contains(t, logged.text(), "live k candle follow: BTCUSDT at 2026-09-03 04:47:00 +0000 UTC "+dropped)
}

// newSnapshotFollowUnderTest follows one rostered Taiwan symbol from the source, over the snapshot store the test gives.
func newSnapshotFollowUnderTest(
	t *testing.T, snapshots ILiveKCandleSnapshotRepository, sourceFeed <-chan LiveKCandleVo,
) *KCandleFollowUseCase {
	t.Helper()

	mockController := gomock.NewController(t)
	liveMarketDataProxy := NewMockLiveMarketDataProxy(mockController)
	liveMarketDataProxy.EXPECT().FollowKCandles(gomock.Any(), gomock.Any()).Return(sourceFeed, nil).AnyTimes()
	kCandles := NewMockKCandleSaver(mockController)
	kCandles.EXPECT().Save(gomock.Any(), gomock.Any()).Return(kcandle.KCandle{}, nil).AnyTimes()
	tradingSymbols := NewMockTradingSymbolReader(mockController)
	tradingSymbols.EXPECT().FindWatched(gomock.Any()).Return(taiwanWatchlist("2330"), nil).AnyTimes()
	tradingSymbols.EXPECT().FindBySymbol(gomock.Any(), "2330").DoAndReturn(
		func(context.Context, string) (tradingsymbol.TradingSymbol, bool, error) {
			return taiwanWatchlist("2330")[0], true, nil
		}).AnyTimes()
	useCase := NewKCandleFollowUseCase(liveMarketDataProxy, kCandles, tradingSymbols,
		func() time.Time { return taipeiFollowAt(t, "2026-09-08T10:00:00+08:00") },
		followMarketCatalog(), time.Nanosecond, time.Hour, 10*time.Millisecond, snapshots, 5*time.Millisecond)
	t.Cleanup(useCase.Stop)

	return useCase
}

func TestASnapshotStoreThatFailsIsLoggedAndTheNextSightingStillWritten(t *testing.T) {
	logged := recordLog(t)
	snapshots := NewMockLiveKCandleSnapshotRepository(gomock.NewController(t))
	observedAt := taipeiFollowAt(t, "2026-09-08T10:00:00+08:00").UTC()
	trimmed, written := make(chan struct{}), make(chan struct{})
	gomock.InOrder(
		snapshots.EXPECT().Save(gomock.Any(), gomock.Any()).Return(errors.New("snapshots unreachable")),
		snapshots.EXPECT().DeleteObservedBefore(gomock.Any(), observedAt.Add(-liveKCandleSnapshotRetention)).DoAndReturn(
			func(context.Context, time.Time) error {
				close(trimmed)

				return errors.New("trim refused")
			}),
		snapshots.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(func(context.Context, LiveKCandleSnapshot) error {
			close(written)

			return nil
		}),
	)
	sourceFeed := make(chan LiveKCandleVo)
	useCase := newSnapshotFollowUnderTest(t, snapshots, sourceFeed)
	require.NoError(t, useCase.RefreshFixedFollows(t.Context()))

	minute := observedAt.Add(-2 * time.Minute)
	sourceFeed <- taiwanLiveKCandleOf(minute, "1005", true)
	<-trimmed
	sourceFeed <- taiwanLiveKCandleOf(minute.Add(time.Minute), "1006", true)
	<-written
	useCase.Stop()

	assert.Contains(t, logged.text(),
		"live k candle follow: 2330 could not be passed on to the other replicas: snapshots unreachable\n")
	assert.Contains(t, logged.text(), "live k candle follow: old snapshots could not be dropped: trim refused\n")
}

func TestARelayThatCannotReadIsToldAsStalledAndTriesAgainFromTheSamePlace(t *testing.T) {
	snapshots := NewMockLiveKCandleSnapshotRepository(gomock.NewController(t))
	freshSince := taipeiFollowAt(t, "2026-09-08T09:00:00+08:00")
	observedAt := taipeiFollowAt(t, "2026-09-08T09:59:59+08:00").UTC()
	since := func(moment time.Time) gomock.Matcher {
		return gomock.Cond(func(asked time.Time) bool { return asked.Equal(moment) })
	}
	letTheFirstReadFail := make(chan struct{})
	gomock.InOrder(
		snapshots.EXPECT().FindObservedAfter(gomock.Any(), []string{"2330"}, since(freshSince)).DoAndReturn(
			func(context.Context, []string, time.Time) ([]LiveKCandleSnapshot, error) {
				<-letTheFirstReadFail

				return nil, errors.New("snapshots unreachable")
			}),
		snapshots.EXPECT().FindObservedAfter(gomock.Any(), []string{"2330"}, since(freshSince)).Return(
			[]LiveKCandleSnapshot{NewLiveKCandleSnapshotDomain(
				taiwanLiveKCandleOf(observedAt.Truncate(time.Minute), "1005", true), observedAt).ToEntity()}, nil),
		snapshots.EXPECT().FindObservedAfter(gomock.Any(), []string{"2330"}, since(observedAt)).Return(nil, nil).AnyTimes(),
	)
	useCase := newSnapshotFollowUnderTest(t, snapshots, nil)
	require.NoError(t, useCase.RefreshRelayedFollows(t.Context()))
	updates, watchError := useCase.WatchKCandles(t.Context(), "2330")
	require.NoError(t, watchError)
	close(letTheFirstReadFail)

	stalled, candle := firstUpdateFrom(t, updates), firstUpdateFrom(t, updates)

	assert.Equal(t, KCandleFollowStatusStalled, stalled.Status)
	assert.Equal(t, KCandleFollowStatusClosed, candle.Status)
	assert.Equal(t, "1005", candle.KCandle.Close.String())
}
