package livefollow

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// followSettleTime gives watch and leave, which hand work to goroutines, time to take effect.
const followSettleTime = 200 * time.Millisecond

// liveFeed is a market feed whose reports and ending the test controls.
type liveFeed struct {
	kCandles chan LiveKCandleVo
}

func newLiveFeed() *liveFeed {
	return &liveFeed{kCandles: make(chan LiveKCandleVo, 8)}
}

func (l *liveFeed) report(liveKCandle LiveKCandleVo) {
	l.kCandles <- liveKCandle
}

func (l *liveFeed) end() {
	close(l.kCandles)
}

func liveKCandleAt(openTime time.Time, closePrice string, closed bool) LiveKCandleVo {
	return LiveKCandleVo{
		Symbol:   "BTCUSDT",
		OpenTime: openTime,
		Open:     decimal.RequireFromString("100"),
		High:     decimal.RequireFromString("120"),
		Low:      decimal.RequireFromString("90"),
		Close:    decimal.RequireFromString(closePrice),
		Volume:   decimal.RequireFromString("1"),
		Closed:   closed,
	}
}

// followTestBed wires a follow use case with timings small enough to outrun and a feed the test hands out.
type followTestBed struct {
	useCase                 *KCandleFollowUseCase
	kCandleReposit          *kcandle.MockKCandleRepository
	tradingSymbolRepository *tradingsymbol.MockTradingSymbolRepository
	feedsRequested          chan string
}

// followMarketCatalog holds the viewer-driven round-the-clock market and a closing Taiwan session with a limited number
// of live places.
func followMarketCatalog() market.MarketCatalogDomain {
	return market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
		market.MarketCrypto: {},
		market.MarketTaiwanStock: {
			TradingSession: market.TradingSessionVo{
				Location:   time.FixedZone("Asia/Taipei", 8*60*60),
				DailyStart: 9 * time.Hour,
				DailyEnd:   13*time.Hour + 30*time.Minute,
				Weekdays: []time.Weekday{
					time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday,
				},
			},
			// One channel carrying two symbols: a ceiling of two.
			FollowsFixedRoster:         true,
			SimultaneousChannelCeiling: 1,
			SymbolsPerLiveChannel:      2,
		},
	})
}

func newFollowTestBed(t *testing.T, feedFor func(symbol string) (<-chan LiveKCandleVo, error)) *followTestBed {
	return newFollowTestBedWith(t, time.Nanosecond, time.Hour, feedFor)
}

func newFollowTestBedWithQuietTimeout(
	t *testing.T, quietTimeout time.Duration,
	feedFor func(symbol string) (<-chan LiveKCandleVo, error),
) *followTestBed {
	return newFollowTestBedWith(t, time.Nanosecond, quietTimeout, feedFor)
}

func newFollowTestBedWithCeiling(
	t *testing.T, updateIntervalCeiling time.Duration,
	feedFor func(symbol string) (<-chan LiveKCandleVo, error),
) *followTestBed {
	return newFollowTestBedWith(t, updateIntervalCeiling, time.Hour, feedFor)
}

func newFollowTestBedWith(
	t *testing.T, updateIntervalCeiling time.Duration, quietTimeout time.Duration,
	feedFor func(symbol string) (<-chan LiveKCandleVo, error),
) *followTestBed {
	t.Helper()

	liveMarketDataProxy := NewMockLiveMarketDataProxy(t)
	kCandleRepository := kcandle.NewMockKCandleRepository(t)

	// The clock advances on every read; a frozen one would make the ceiling throttle every forming candle, which is all
	// these tests would then measure.
	var readings atomic.Int64
	now := func() time.Time {
		return followStartedAt.Add(time.Duration(readings.Add(1)) * time.Second)
	}

	// Symbols default to the round-the-clock market unless a test says otherwise.
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error) {
			return tradingsymbol.TradingSymbol{
				Symbol: symbol, Market: string(market.MarketCrypto), IsWatched: true,
			}, true, nil
		}).Maybe()

	testBed := &followTestBed{
		kCandleReposit:          kCandleRepository,
		tradingSymbolRepository: tradingSymbolRepository,
		feedsRequested:          make(chan string, 16),
	}

	liveMarketDataProxy.EXPECT().FollowKCandles(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, channel tradingsymbol.LiveFollowChannelVo) (<-chan LiveKCandleVo, error) {
			// Every symbol on the channel is recorded, since tests check followed symbols rather than lines.
			for _, symbol := range channel.Symbols {
				// Dropped rather than blocked, so a retry loop outrunning the test cannot wedge the follow.
				select {
				case testBed.feedsRequested <- symbol:
				default:
				}
			}

			return feedFor(channel.Symbols[0])
		}).Maybe()

	// A near-zero ceiling avoids throttling in lifecycle tests, and an hour-long quiet threshold means silence is never
	// taken for death except where a test sets its own.
	testBed.useCase = NewKCandleFollowUseCase(
		liveMarketDataProxy, kCandleRepository, tradingSymbolRepository, now,
		followMarketCatalog(), updateIntervalCeiling, quietTimeout, 10*time.Millisecond, allowingSnapshots(t), time.Second,
	)
	t.Cleanup(testBed.useCase.Stop)

	return testBed
}

var followStartedAt = time.Date(2026, 9, 3, 9, 7, 0, 0, time.UTC)

// followOpenTime is the candle still running at 09:07, on a five-minute mark and not in the future.
var followOpenTime = time.Date(2026, 9, 3, 9, 5, 0, 0, time.UTC)

// Ten viewers on one symbol are one follow, because the market has only one answer.
func TestKCandleFollowUseCase_OneFollowPerSymbolNoMatterHowManyAreWatching(t *testing.T) {
	feed := newLiveFeed()
	testBed := newFollowTestBed(t, func(string) (<-chan LiveKCandleVo, error) {
		return feed.kCandles, nil
	})

	firstViewer, cancelFirstViewer := context.WithCancel(context.Background())
	defer cancelFirstViewer()
	_, firstError := testBed.useCase.WatchKCandles(firstViewer, "BTCUSDT")
	require.NoError(t, firstError)
	assert.Equal(t, 1, testBed.useCase.FollowedSymbolCount())

	secondViewer, cancelSecondViewer := context.WithCancel(context.Background())
	defer cancelSecondViewer()
	secondUpdates, secondError := testBed.useCase.WatchKCandles(secondViewer, "BTCUSDT")
	require.NoError(t, secondError)

	assert.Equal(t, 1, testBed.useCase.FollowedSymbolCount(),
		"第二個觀看者不該讓系統跟第二份")

	firstUpdates, _ := testBed.useCase.WatchKCandles(firstViewer, "BTCUSDT")
	feed.report(liveKCandleAt(followOpenTime, "115", false))

	assert.Equal(t, "115", (<-firstUpdates).KCandle.Close.String())
	assert.Equal(t, "115", (<-secondUpdates).KCandle.Close.String(),
		"一份跟盤的答案要送到每一個在看的人手上")
}

// The last viewer leaving ends the follow, since the five-minute round delivers the data anyway.
func TestKCandleFollowUseCase_TheFollowEndsOnlyWhenTheLastViewerLeaves(t *testing.T) {
	feed := newLiveFeed()
	testBed := newFollowTestBed(t, func(string) (<-chan LiveKCandleVo, error) {
		return feed.kCandles, nil
	})

	firstViewer, firstViewerLeaves := context.WithCancel(context.Background())
	secondViewer, secondViewerLeaves := context.WithCancel(context.Background())
	firstUpdates, _ := testBed.useCase.WatchKCandles(firstViewer, "BTCUSDT")
	_, _ = testBed.useCase.WatchKCandles(secondViewer, "BTCUSDT")

	secondViewerLeaves()
	time.Sleep(followSettleTime)

	assert.Equal(t, 1, testBed.useCase.FollowedSymbolCount(), "還有人在看就該繼續跟")
	feed.report(liveKCandleAt(followOpenTime, "115", false))
	assert.Eventually(t, func() bool { return len(firstUpdates) > 0 }, time.Second, 10*time.Millisecond,
		"剩下那位觀看者應照常收到更新")

	firstViewerLeaves()

	assert.Eventually(t, func() bool { return testBed.useCase.FollowedSymbolCount() == 0 },
		time.Second, 10*time.Millisecond, "最後一個觀看者離開後就該停止跟盤")
}

// Following is independent of the watchlist, so an unwatched symbol is still followable.
func TestKCandleFollowUseCase_ASymbolOffTheWatchlistIsStillFollowed(t *testing.T) {
	feed := newLiveFeed()
	testBed := newFollowTestBed(t, func(string) (<-chan LiveKCandleVo, error) {
		return feed.kCandles, nil
	})

	viewer, cancelViewer := context.WithCancel(context.Background())
	defer cancelViewer()
	updates, err := testBed.useCase.WatchKCandles(viewer, "SOLUSDT")
	require.NoError(t, err)

	assert.Equal(t, "SOLUSDT", <-testBed.feedsRequested)
	feed.report(LiveKCandleVo{Symbol: "SOLUSDT", OpenTime: followOpenTime})
	update := <-updates
	assert.Equal(t, "SOLUSDT", update.Symbol)
}

// Changing symbol leaves the old market, whose updates must stop.
func TestKCandleFollowUseCase_ChangingSymbolLeavesTheOldMarketBehind(t *testing.T) {
	feeds := map[string]*liveFeed{"BTCUSDT": newLiveFeed(), "ETHUSDT": newLiveFeed()}
	testBed := newFollowTestBed(t, func(symbol string) (<-chan LiveKCandleVo, error) {
		return feeds[symbol].kCandles, nil
	})

	firstViewing, stopViewingBitcoin := context.WithCancel(context.Background())
	_, _ = testBed.useCase.WatchKCandles(firstViewing, "BTCUSDT")

	stopViewingBitcoin()
	secondViewing, cancelSecondViewing := context.WithCancel(context.Background())
	defer cancelSecondViewing()
	etherUpdates, _ := testBed.useCase.WatchKCandles(secondViewing, "ETHUSDT")

	assert.Eventually(t, func() bool { return testBed.useCase.FollowedSymbolCount() == 1 },
		time.Second, 10*time.Millisecond, "只該剩下 ETHUSDT 一份跟盤")

	feeds["ETHUSDT"].report(LiveKCandleVo{Symbol: "ETHUSDT", OpenTime: followOpenTime})
	update := <-etherUpdates
	assert.Equal(t, "ETHUSDT", update.Symbol, "他不該再收到 BTCUSDT 的更新")
}

// Arriving mid-candle must not mean an empty chart until the market next moves.
func TestKCandleFollowUseCase_AViewerArrivingMidCandleIsGivenTheShapeSoFar(t *testing.T) {
	feed := newLiveFeed()
	testBed := newFollowTestBed(t, func(string) (<-chan LiveKCandleVo, error) {
		return feed.kCandles, nil
	})

	firstViewer, cancelFirstViewer := context.WithCancel(context.Background())
	defer cancelFirstViewer()
	firstUpdates, _ := testBed.useCase.WatchKCandles(firstViewer, "BTCUSDT")
	feed.report(liveKCandleAt(followOpenTime, "115", false))
	require.Equal(t, "115", (<-firstUpdates).KCandle.Close.String())

	lateViewer, cancelLateViewer := context.WithCancel(context.Background())
	defer cancelLateViewer()
	lateUpdates, _ := testBed.useCase.WatchKCandles(lateViewer, "BTCUSDT")

	select {
	case update := <-lateUpdates:
		assert.Equal(t, KCandleFollowStatusForming, update.Status)
		assert.Equal(t, "115", update.KCandle.Close.String())
	case <-time.After(time.Second):
		t.Fatal("後來加入的觀看者沒有立刻收到目前進行中的那一根")
	}
}

// Joining before anything was reported hands over nothing and still succeeds.
func TestKCandleFollowUseCase_JoiningBeforeTheMarketHasTradedHandsOverNothingAndStillSucceeds(t *testing.T) {
	feed := newLiveFeed()
	testBed := newFollowTestBed(t, func(string) (<-chan LiveKCandleVo, error) {
		return feed.kCandles, nil
	})

	viewer, cancelViewer := context.WithCancel(context.Background())
	defer cancelViewer()
	updates, err := testBed.useCase.WatchKCandles(viewer, "BTCUSDT")

	require.NoError(t, err)
	assert.Empty(t, updates, "這五分鐘還沒有成交，就不該有任何一根被送出")
}

// Only a closed candle is stored; a forming one is shown but never stored.
func TestKCandleFollowUseCase_OnlyAClosedCandleIsStored(t *testing.T) {
	feed := newLiveFeed()
	testBed := newFollowTestBed(t, func(string) (<-chan LiveKCandleVo, error) {
		return feed.kCandles, nil
	})

	stored := make(chan kcandle.KCandle, 4)
	testBed.kCandleReposit.EXPECT().Save(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, kCandle kcandle.KCandle) (kcandle.KCandle, error) {
			stored <- kCandle

			return kCandle, nil
		}).Maybe()

	viewer, cancelViewer := context.WithCancel(context.Background())
	defer cancelViewer()
	updates, _ := testBed.useCase.WatchKCandles(viewer, "BTCUSDT")

	feed.report(liveKCandleAt(followOpenTime, "115", false))
	assert.Equal(t, KCandleFollowStatusForming, (<-updates).Status)

	feed.report(liveKCandleAt(followOpenTime, "118", true))
	assert.Equal(t, KCandleFollowStatusClosed, (<-updates).Status)

	select {
	case kCandle := <-stored:
		assert.Equal(t, "118", kCandle.Close.String(), "存下來的該是走完那一刻的最終數字")
	case <-time.After(time.Second):
		t.Fatal("走完的那一根沒有被存入")
	}
	assert.Empty(t, stored, "進行中的那一根不該被存入")
}

// Live candles follow the ordinary K candle rules, and a rule-breaking one ends only itself.
func TestKCandleFollowUseCase_ACandleBreakingARuleIsSkippedAndTheFollowCarriesOn(t *testing.T) {
	feed := newLiveFeed()
	testBed := newFollowTestBed(t, func(string) (<-chan LiveKCandleVo, error) {
		return feed.kCandles, nil
	})

	stored := make(chan kcandle.KCandle, 4)
	testBed.kCandleReposit.EXPECT().Save(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, kCandle kcandle.KCandle) (kcandle.KCandle, error) {
			stored <- kCandle

			return kCandle, nil
		}).Maybe()

	viewer, cancelViewer := context.WithCancel(context.Background())
	defer cancelViewer()
	updates, _ := testBed.useCase.WatchKCandles(viewer, "BTCUSDT")

	brokenKCandle := liveKCandleAt(followOpenTime.Add(-10*time.Minute), "118", true)
	brokenKCandle.High = decimal.RequireFromString("80")
	brokenKCandle.Low = decimal.RequireFromString("90")
	feed.report(brokenKCandle)
	<-updates

	assert.Empty(t, stored, "最高價低於最低價的那一根不該被存入")

	goodKCandle := liveKCandleAt(followOpenTime.Add(-5*time.Minute), "118", true)
	feed.report(goodKCandle)
	<-updates

	select {
	case kCandle := <-stored:
		assert.Equal(t, goodKCandle.OpenTime, kCandle.OpenTime.UTC(),
			"違規的那一根之後，跟盤仍應照常存入下一根")
	case <-time.After(time.Second):
		t.Fatal("違規的那一根把整份跟盤帶垮了")
	}
}

// A picture that silently stopped updating is more dangerous than one that says so.
func TestKCandleFollowUseCase_TheViewerIsToldWhenTheFeedStops(t *testing.T) {
	feed := newLiveFeed()
	testBed := newFollowTestBed(t, func(string) (<-chan LiveKCandleVo, error) {
		return feed.kCandles, nil
	})

	viewer, cancelViewer := context.WithCancel(context.Background())
	defer cancelViewer()
	updates, _ := testBed.useCase.WatchKCandles(viewer, "BTCUSDT")

	feed.end()

	select {
	case update := <-updates:
		assert.Equal(t, KCandleFollowStatusStalled, update.Status)
	case <-time.After(time.Second):
		t.Fatal("跟盤停了卻沒有告訴觀看者")
	}
}

// Arriving during an outage hands over the last candle plus the stalled status, so it does not look live.
func TestKCandleFollowUseCase_AViewerArrivingWhileStalledIsHandedTheLastCandleAndTheBadNews(t *testing.T) {
	feed := newLiveFeed()
	feedsHandedOut := 0
	testBed := newFollowTestBed(t, func(string) (<-chan LiveKCandleVo, error) {
		feedsHandedOut++
		if feedsHandedOut > 1 {
			// Never answers again, so the follow stays stalled for the rest of the test.
			return make(chan LiveKCandleVo), nil
		}

		return feed.kCandles, nil
	})

	firstViewer, cancelFirstViewer := context.WithCancel(context.Background())
	defer cancelFirstViewer()
	firstUpdates, _ := testBed.useCase.WatchKCandles(firstViewer, "BTCUSDT")
	feed.report(liveKCandleAt(followOpenTime, "115", false))
	require.Equal(t, "115", (<-firstUpdates).KCandle.Close.String())

	feed.end()
	require.Equal(t, KCandleFollowStatusStalled, (<-firstUpdates).Status)

	lateViewer, cancelLateViewer := context.WithCancel(context.Background())
	defer cancelLateViewer()
	lateUpdates, _ := testBed.useCase.WatchKCandles(lateViewer, "BTCUSDT")

	firstSeen := <-lateUpdates
	assert.Equal(t, KCandleFollowStatusForming, firstSeen.Status,
		"交給新來的人的該是最後那一根真的 K 線，不是一根全是零的")
	assert.Equal(t, "115", firstSeen.KCandle.Close.String())

	select {
	case update := <-lateUpdates:
		assert.Equal(t, KCandleFollowStatusStalled, update.Status,
			"跟不動期間才加入的人必須知道畫面不是活的")
	case <-time.After(time.Second):
		t.Fatal("跟不動期間加入的觀看者沒有被告知即時更新已停止")
	}
}

// A refusing source is reported like a dropped feed and retried.
func TestKCandleFollowUseCase_ASourceThatRefusesIsReportedAndRetried(t *testing.T) {
	var attempts atomic.Int32
	testBed := newFollowTestBed(t, func(string) (<-chan LiveKCandleVo, error) {
		attempts.Add(1)

		return nil, errors.New("行情來源拒絕連線")
	})

	viewer, cancelViewer := context.WithCancel(context.Background())
	defer cancelViewer()
	updates, err := testBed.useCase.WatchKCandles(viewer, "BTCUSDT")

	require.NoError(t, err, "來源連不上不該讓觀看者連跟都跟不上")
	assert.Equal(t, KCandleFollowStatusStalled, (<-updates).Status)
	assert.Eventually(t, func() bool { return attempts.Load() >= 2 }, time.Second, 10*time.Millisecond,
		"連不上時應該自己重試，不需要人介入")
}

// An open but silent connection is this feed's usual failure mode, and the viewer must be told.
func TestKCandleFollowUseCase_AFeedThatGoesSilentIsTreatedAsStopped(t *testing.T) {
	silentFeed := make(chan LiveKCandleVo)
	testBed := newFollowTestBedWithQuietTimeout(t, 20*time.Millisecond,
		func(string) (<-chan LiveKCandleVo, error) { return silentFeed, nil })

	viewer, cancelViewer := context.WithCancel(context.Background())
	defer cancelViewer()
	updates, _ := testBed.useCase.WatchKCandles(viewer, "BTCUSDT")

	select {
	case update := <-updates:
		assert.Equal(t, KCandleFollowStatusStalled, update.Status,
			"通道還連著卻不再送資料，觀看者仍必須知道畫面不是活的")
	case <-time.After(2 * time.Second):
		t.Fatal("安靜的通道沒有被當成跟不動")
	}
}

// A candle storage refuses does not end the follow, since the round will store it.
func TestKCandleFollowUseCase_ACandleThatCannotBeStoredDoesNotEndTheFollow(t *testing.T) {
	feed := newLiveFeed()
	testBed := newFollowTestBed(t, func(string) (<-chan LiveKCandleVo, error) {
		return feed.kCandles, nil
	})
	testBed.kCandleReposit.EXPECT().Save(mock.Anything, mock.Anything).
		Return(kcandle.KCandle{}, errors.New("資料庫寫不進去")).Maybe()

	viewer, cancelViewer := context.WithCancel(context.Background())
	defer cancelViewer()
	updates, _ := testBed.useCase.WatchKCandles(viewer, "BTCUSDT")

	feed.report(liveKCandleAt(followOpenTime, "118", true))
	require.Equal(t, KCandleFollowStatusClosed, (<-updates).Status)

	feed.report(liveKCandleAt(followOpenTime.Add(5*time.Minute), "121", false))
	select {
	case update := <-updates:
		assert.Equal(t, KCandleFollowStatusForming, update.Status,
			"存不進去之後，跟盤仍應照常把行情送給觀看者")
	case <-time.After(time.Second):
		t.Fatal("一次存入失敗把整份跟盤帶垮了")
	}
}

// Storage is the database's pace, never the viewer's: a stuck write must not delay the next update.
func TestKCandleFollowUseCase_AViewerIsNotHeldUpByASlowDatabase(t *testing.T) {
	feed := newLiveFeed()
	testBed := newFollowTestBed(t, func(string) (<-chan LiveKCandleVo, error) {
		return feed.kCandles, nil
	})
	release := make(chan struct{})
	storing := make(chan struct{}, 4)
	testBed.kCandleReposit.EXPECT().Save(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, kCandle kcandle.KCandle) (kcandle.KCandle, error) {
			storing <- struct{}{}
			<-release

			return kCandle, nil
		}).Maybe()
	// Registered after the bed, so the write is released before the bed stops the use case.
	t.Cleanup(func() { close(release) })

	viewer, cancelViewer := context.WithCancel(context.Background())
	defer cancelViewer()
	updates, _ := testBed.useCase.WatchKCandles(viewer, "BTCUSDT")

	feed.report(liveKCandleAt(followOpenTime, "118", true))
	require.Equal(t, KCandleFollowStatusClosed, firstUpdateFrom(t, updates).Status)
	select {
	case <-storing:
	case <-time.After(time.Second):
		t.Fatal("the closed candle was never handed to the database")
	}

	feed.report(liveKCandleAt(followOpenTime.Add(5*time.Minute), "121", false))
	select {
	case update := <-updates:
		assert.Equal(t, KCandleFollowStatusForming, update.Status)
	case <-time.After(time.Second):
		t.Fatal("寫入卡住時，觀看者也跟著收不到行情")
	}
}

// Closed candles reported before shutdown are still stored, in the order they were reported.
func TestKCandleFollowUseCase_StoppingStoresClosedCandlesStillQueued(t *testing.T) {
	feed := newLiveFeed()
	testBed := newFollowTestBed(t, func(string) (<-chan LiveKCandleVo, error) {
		return feed.kCandles, nil
	})
	stored := make(chan time.Time, 4)
	testBed.kCandleReposit.EXPECT().Save(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, kCandle kcandle.KCandle) (kcandle.KCandle, error) {
			time.Sleep(30 * time.Millisecond)
			stored <- kCandle.OpenTime.UTC()

			return kCandle, nil
		}).Maybe()

	viewer, cancelViewer := context.WithCancel(context.Background())
	defer cancelViewer()
	updates, _ := testBed.useCase.WatchKCandles(viewer, "BTCUSDT")

	openTimes := []time.Time{
		followOpenTime.Add(-10 * time.Minute), followOpenTime.Add(-5 * time.Minute), followOpenTime,
	}
	for _, openTime := range openTimes {
		feed.report(liveKCandleAt(openTime, "118", true))
		require.Equal(t, KCandleFollowStatusClosed, firstUpdateFrom(t, updates).Status)
	}

	testBed.useCase.Stop()

	require.Len(t, stored, len(openTimes), "收盤前已回報的 K 棒在停止時沒有全部存入")
	for _, openTime := range openTimes {
		assert.Equal(t, openTime, <-stored)
	}
}

// Shutdown and a viewer leaving can race, and neither may be left holding a follow the other ended.
func TestKCandleFollowUseCase_AViewerLeavingAfterShutdownChangesNothing(t *testing.T) {
	feed := newLiveFeed()
	testBed := newFollowTestBed(t, func(string) (<-chan LiveKCandleVo, error) {
		return feed.kCandles, nil
	})

	viewer, viewerLeaves := context.WithCancel(context.Background())
	_, _ = testBed.useCase.WatchKCandles(viewer, "BTCUSDT")
	testBed.useCase.Stop()

	viewerLeaves()
	time.Sleep(followSettleTime)

	assert.Equal(t, 0, testBed.useCase.FollowedSymbolCount())
}

// An unset quiet threshold must not mean a zero, constantly-firing check interval.
func TestKCandleFollowUseCase_AnUnsetQuietThresholdStillFollows(t *testing.T) {
	feed := newLiveFeed()
	testBed := newFollowTestBedWithQuietTimeout(t, 0, func(string) (<-chan LiveKCandleVo, error) {
		return feed.kCandles, nil
	})

	viewer, cancelViewer := context.WithCancel(context.Background())
	defer cancelViewer()
	updates, err := testBed.useCase.WatchKCandles(viewer, "BTCUSDT")
	require.NoError(t, err)

	feed.report(liveKCandleAt(followOpenTime, "115", false))
	select {
	case update := <-updates:
		assert.Equal(t, KCandleFollowStatusForming, update.Status)
	case <-time.After(time.Second):
		t.Fatal("門檻沒設定就跟不動了")
	}
}

// The follow must actually consult the throttle rather than forward everything.
func TestKCandleFollowUseCase_TheFollowHoldsBackWhatTheThrottleRefuses(t *testing.T) {
	feed := newLiveFeed()
	testBed := newFollowTestBedWithCeiling(t, time.Hour, func(string) (<-chan LiveKCandleVo, error) {
		return feed.kCandles, nil
	})

	viewer, cancelViewer := context.WithCancel(context.Background())
	defer cancelViewer()
	updates, _ := testBed.useCase.WatchKCandles(viewer, "BTCUSDT")

	feed.report(liveKCandleAt(followOpenTime, "115", false))
	feed.report(liveKCandleAt(followOpenTime, "116", false))
	time.Sleep(followSettleTime)

	assert.Empty(t, updates,
		"上限是一小時，這兩根進行中的都還不該被送出")
}

// A slow viewer must not stall the others; the update it misses is superseded anyway.
func TestKCandleFollowUseCase_AViewerWhoCannotKeepUpDoesNotStallTheOthers(t *testing.T) {
	feed := newLiveFeed()
	testBed := newFollowTestBed(t, func(string) (<-chan LiveKCandleVo, error) {
		return feed.kCandles, nil
	})

	slowViewer, cancelSlowViewer := context.WithCancel(context.Background())
	defer cancelSlowViewer()
	// Never read from, so its buffer fills and stays full.
	_, _ = testBed.useCase.WatchKCandles(slowViewer, "BTCUSDT")

	keepingUpViewer, cancelKeepingUpViewer := context.WithCancel(context.Background())
	defer cancelKeepingUpViewer()
	keepingUpUpdates, _ := testBed.useCase.WatchKCandles(keepingUpViewer, "BTCUSDT")

	for closePrice := range 40 {
		feed.report(liveKCandleAt(followOpenTime, decimalString(100+closePrice), false))
		select {
		case <-keepingUpUpdates:
		case <-time.After(time.Second):
			t.Fatalf("跟得上的那位在第 %d 筆之後就收不到了——慢的那位把大家卡住了", closePrice+1)
		}
	}
}

func decimalString(value int) string {
	return strconv.Itoa(value)
}

// Reconnecting shows the market as it is now and replays nothing missed.
func TestKCandleFollowUseCase_ComingBackGivesTheShapeNowAndReplaysNothing(t *testing.T) {
	firstFeed := newLiveFeed()
	secondFeed := newLiveFeed()
	feedsHandedOut := 0
	testBed := newFollowTestBed(t, func(string) (<-chan LiveKCandleVo, error) {
		feedsHandedOut++
		if feedsHandedOut == 1 {
			return firstFeed.kCandles, nil
		}

		return secondFeed.kCandles, nil
	})

	viewer, cancelViewer := context.WithCancel(context.Background())
	defer cancelViewer()
	updates, _ := testBed.useCase.WatchKCandles(viewer, "BTCUSDT")

	firstFeed.report(liveKCandleAt(followOpenTime, "115", false))
	require.Equal(t, "115", (<-updates).KCandle.Close.String())
	firstFeed.end()
	require.Equal(t, KCandleFollowStatusStalled, (<-updates).Status)

	// While it was down the market moved on; only where it stands now is sent.
	secondFeed.report(liveKCandleAt(followOpenTime, "131", false))

	update := <-updates
	assert.Equal(t, KCandleFollowStatusForming, update.Status)
	assert.Equal(t, "131", update.KCandle.Close.String(),
		"重新跟上之後收到的該是現在的樣子")
	assert.Empty(t, updates, "中斷期間錯過的變動不該被補播")
}

// Shutdown must close every viewer's channel rather than leave it unfed.
func TestKCandleFollowUseCase_StoppingEndsEveryFollowAndEveryViewer(t *testing.T) {
	feed := newLiveFeed()
	testBed := newFollowTestBed(t, func(string) (<-chan LiveKCandleVo, error) {
		return feed.kCandles, nil
	})

	viewer, cancelViewer := context.WithCancel(context.Background())
	defer cancelViewer()
	updates, _ := testBed.useCase.WatchKCandles(viewer, "BTCUSDT")

	testBed.useCase.Stop()

	assert.Equal(t, 0, testBed.useCase.FollowedSymbolCount())
	assert.Eventually(t, func() bool {
		for range updates {
			continue
		}

		return true
	}, time.Second, 10*time.Millisecond, "觀看者的更新沒有被收掉")

	_, err := testBed.useCase.WatchKCandles(viewer, "BTCUSDT")
	assert.ErrorIs(t, err, ErrKCandleFollowStopped,
		"已經停止之後再來的觀看者應該被明白回絕，而不是掛在一個沒有人餵的通道上")
}

// taiwanFollowTestBed is shaped like the round-the-clock one, but for a closing market with two live places.
type taiwanFollowTestBed struct {
	useCase                 *KCandleFollowUseCase
	tradingSymbolRepository *tradingsymbol.MockTradingSymbolRepository
	clock                   *testsupport.MovingClock
	feedsRequested          chan string
}

func newTaiwanFollowTestBed(t *testing.T, currentTime time.Time) *taiwanFollowTestBed {
	t.Helper()

	return newTaiwanFollowTestBedWithCatalog(t, currentTime, followMarketCatalog())
}

// uncappedFollowMarketCatalog is the Taiwan session followed from a roster without a cap, the only catalogue where
// "rostered" and "capped" differ, so a follow asking the wrong question fails.
func uncappedFollowMarketCatalog() market.MarketCatalogDomain {
	return market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
		market.MarketCrypto: {},
		market.MarketTaiwanStock: {
			TradingSession: market.TradingSessionVo{
				Location:   time.FixedZone("Asia/Taipei", 8*60*60),
				DailyStart: 9 * time.Hour,
				DailyEnd:   13*time.Hour + 30*time.Minute,
				Weekdays: []time.Weekday{
					time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday,
				},
			},
			FollowsFixedRoster:    true,
			SymbolsPerLiveChannel: 25,
		},
	})
}

func newUncappedTaiwanFollowTestBed(
	t *testing.T, currentTime time.Time,
) *taiwanFollowTestBed {
	t.Helper()

	return newTaiwanFollowTestBedWithCatalog(t, currentTime, uncappedFollowMarketCatalog())
}

func newTaiwanFollowTestBedWithCatalog(
	t *testing.T, currentTime time.Time, marketCatalogDomain market.MarketCatalogDomain,
) *taiwanFollowTestBed {
	t.Helper()

	liveMarketDataProxy := NewMockLiveMarketDataProxy(t)
	kCandleRepository := kcandle.NewMockKCandleRepository(t)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	movingClock := testsupport.NewMovingClock(currentTime)

	testBed := &taiwanFollowTestBed{
		tradingSymbolRepository: tradingSymbolRepository,
		clock:                   movingClock,
		feedsRequested:          make(chan string, 16),
	}

	liveMarketDataProxy.EXPECT().FollowKCandles(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, channel tradingsymbol.LiveFollowChannelVo) (<-chan LiveKCandleVo, error) {
			for _, symbol := range channel.Symbols {
				select {
				case testBed.feedsRequested <- symbol:
				default:
				}
			}

			// Never delivers or ends, so a started follow stays countable.
			return make(chan LiveKCandleVo), nil
		}).Maybe()

	testBed.useCase = NewKCandleFollowUseCase(
		liveMarketDataProxy, kCandleRepository, tradingSymbolRepository, movingClock.Now,
		marketCatalogDomain, time.Nanosecond, time.Hour, time.Hour, allowingSnapshots(t), time.Second,
	)
	t.Cleanup(testBed.useCase.Stop)

	return testBed
}

func (t *taiwanFollowTestBed) watching(symbols ...string) {
	watchedSymbols := make([]tradingsymbol.TradingSymbol, 0, len(symbols))
	for _, symbol := range symbols {
		watchedSymbols = append(watchedSymbols, tradingsymbol.TradingSymbol{
			Symbol: symbol, Market: string(market.MarketTaiwanStock), IsWatched: true,
		})
	}

	t.tradingSymbolRepository.EXPECT().
		ListWatched(mock.Anything).Return(watchedSymbols, nil).Maybe()
	t.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error) {
			return tradingsymbol.TradingSymbol{
				Symbol: symbol, Market: string(market.MarketTaiwanStock), IsWatched: true,
			}, true, nil
		}).Maybe()
}

// taipeiFollowAt parses a moment in the Taiwan session's timezone.
func taipeiFollowAt(t *testing.T, moment string) time.Time {
	t.Helper()

	parsedTime, err := time.Parse(time.RFC3339, moment)
	require.NoError(t, err)

	return parsedTime
}

func TestKCandleFollowUseCase_ALimitedMarketFollowsItsEarliestRegisteredSymbolsAndNoMore(t *testing.T) {
	// Two places, three watched symbols: the two registered first are live, deterministically.
	testBed := newTaiwanFollowTestBed(t, taipeiFollowAt(t, "2026-09-08T10:00:00+08:00"))
	testBed.watching("2330", "2454", "2603")

	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	assert.Equal(t, 2, testBed.useCase.FollowedSymbolCount())
	assert.ElementsMatch(t, []string{"2330", "2454"}, drainFeeds(testBed.feedsRequested, 2))
}

func TestKCandleFollowUseCase_ALimitedMarketFollowsFewerThanItsPlacesWhenThatIsAllThereIs(t *testing.T) {
	testBed := newTaiwanFollowTestBed(t, taipeiFollowAt(t, "2026-09-08T10:00:00+08:00"))
	testBed.watching("2330")

	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	assert.Equal(t, 1, testBed.useCase.FollowedSymbolCount())
}

func TestKCandleFollowUseCase_ALimitedMarketIsFollowedWithNobodyWatching(t *testing.T) {
	// Places come from the watchlist, so the follow runs with no viewers.
	testBed := newTaiwanFollowTestBed(t, taipeiFollowAt(t, "2026-09-08T10:00:00+08:00"))
	testBed.watching("2330")

	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	assert.Equal(t, 1, testBed.useCase.FollowedSymbolCount())
}

func TestKCandleFollowUseCase_AClosedLimitedMarketHoldsNoPlaces(t *testing.T) {
	testBed := newTaiwanFollowTestBed(t, taipeiFollowAt(t, "2026-09-08T21:00:00+08:00"))
	testBed.watching("2330", "2454")

	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	assert.Equal(t, 0, testBed.useCase.FollowedSymbolCount())
}

func TestKCandleFollowUseCase_AViewerOfASymbolWithNoPlaceIsToldSoRatherThanShownAFrozenPicture(t *testing.T) {
	// With both places taken, a third symbol must be told it has no place, not shown a frozen chart or told "stalled".
	testBed := newTaiwanFollowTestBed(t, taipeiFollowAt(t, "2026-09-08T10:00:00+08:00"))
	testBed.watching("2330", "2454", "2603")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	updates, err := testBed.useCase.WatchKCandles(t.Context(), "2603")

	require.NoError(t, err)
	update := firstUpdateFrom(t, updates)
	assert.Equal(t, KCandleFollowStatusUnavailable, update.Status)
	assert.Equal(t, "2603", update.Symbol)
	// Still two: watching a symbol with no place must not take one.
	assert.Equal(t, 2, testBed.useCase.FollowedSymbolCount())
}

func TestKCandleFollowUseCase_AViewerOfASymbolWithAPlaceJoinsTheFollowAlreadyRunning(t *testing.T) {
	testBed := newTaiwanFollowTestBed(t, taipeiFollowAt(t, "2026-09-08T10:00:00+08:00"))
	testBed.watching("2330", "2454")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	_, err := testBed.useCase.WatchKCandles(t.Context(), "2330")

	require.NoError(t, err)
	assert.Equal(t, 2, testBed.useCase.FollowedSymbolCount())
}

func TestKCandleFollowUseCase_ASymbolPushedOutOfItsPlaceIsToldItsUpdatesAreGone(t *testing.T) {
	testBed := newTaiwanFollowTestBed(t, taipeiFollowAt(t, "2026-09-08T10:00:00+08:00"))
	testBed.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error) {
			return tradingsymbol.TradingSymbol{
				Symbol: symbol, Market: string(market.MarketTaiwanStock), IsWatched: true,
			}, true, nil
		}).Maybe()
	mock.InOrder(
		testBed.tradingSymbolRepository.EXPECT().ListWatched(mock.Anything).Return(
			[]tradingsymbol.TradingSymbol{
				{Symbol: "2330", Market: string(market.MarketTaiwanStock), IsWatched: true},
			}, nil).Once(),
		testBed.tradingSymbolRepository.EXPECT().ListWatched(mock.Anything).Return(
			[]tradingsymbol.TradingSymbol{}, nil).Once(),
	)
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))
	updates, err := testBed.useCase.WatchKCandles(t.Context(), "2330")
	require.NoError(t, err)

	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	assert.Equal(t, KCandleFollowStatusUnavailable, lastStatusOf(t, updates))
	assert.Equal(t, 0, testBed.useCase.FollowedSymbolCount())
}

func TestKCandleFollowUseCase_AViewerArrivingOutOfHoursIsToldTheMarketIsShutRatherThanThatThereIsNoPlace(t *testing.T) {
	// Out of hours both cases look identical here, but "shut" tells the viewer tomorrow will fix it while "no place"
	// suggests a fault.
	testBed := newTaiwanFollowTestBed(t, taipeiFollowAt(t, "2026-09-08T21:00:00+08:00"))
	testBed.watching("2330")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	updates, err := testBed.useCase.WatchKCandles(t.Context(), "2330")

	require.NoError(t, err)
	update := firstUpdateFrom(t, updates)
	assert.Equal(t, KCandleFollowStatusMarketClosed, update.Status)
	assert.Equal(t, "2330", update.Symbol)
}

func TestKCandleFollowUseCase_AFollowEndedByTheCloseSaysTheMarketShutRatherThanThatItsPlaceIsGone(t *testing.T) {
	// The last word before the picture stops must be the real reason: market shut, not place gone.
	testBed := newTaiwanFollowTestBed(t, taipeiFollowAt(t, "2026-09-08T13:00:00+08:00"))
	testBed.watching("2330")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))
	updates, err := testBed.useCase.WatchKCandles(t.Context(), "2330")
	require.NoError(t, err)

	testBed.clock.MoveTo(taipeiFollowAt(t, "2026-09-08T14:00:00+08:00"))
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	assert.Equal(t, KCandleFollowStatusMarketClosed, lastStatusOf(t, updates))
	assert.Equal(t, 0, testBed.useCase.FollowedSymbolCount())
}

func TestKCandleFollowUseCase_ALeavingViewerNeverClosesAReplacementFollowsStream(t *testing.T) {
	// Viewer ids restart at zero per follow and a rostered follow can be replaced mid-watch, so leaving by symbol alone
	// would close the new id-zero viewer.
	testBed := newTaiwanFollowTestBed(t, taipeiFollowAt(t, "2026-09-08T10:00:00+08:00"))
	testBed.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error) {
			return tradingsymbol.TradingSymbol{
				Symbol: symbol, Market: string(market.MarketTaiwanStock), IsWatched: true,
			}, true, nil
		}).Maybe()
	watched := []tradingsymbol.TradingSymbol{
		{Symbol: "2330", Market: string(market.MarketTaiwanStock), IsWatched: true},
	}
	mock.InOrder(
		testBed.tradingSymbolRepository.EXPECT().ListWatched(mock.Anything).Return(watched, nil).Once(),
		testBed.tradingSymbolRepository.EXPECT().ListWatched(mock.Anything).
			Return([]tradingsymbol.TradingSymbol{}, nil).Once(),
		testBed.tradingSymbolRepository.EXPECT().ListWatched(mock.Anything).Return(watched, nil).Once(),
	)

	// The first follow is retired by a roster refresh without the viewer's context ending.
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))
	departingViewer, cancelDepartingViewer := context.WithCancel(context.Background())
	_, err := testBed.useCase.WatchKCandles(departingViewer, "2330")
	require.NoError(t, err)
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	// A replacement follow, and a second viewer who is handed the same id.
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))
	stayingViewer, cancelStayingViewer := context.WithCancel(context.Background())
	defer cancelStayingViewer()
	updates, err := testBed.useCase.WatchKCandles(stayingViewer, "2330")
	require.NoError(t, err)

	cancelDepartingViewer()

	assert.Never(t, func() bool {
		select {
		case _, isDelivering := <-updates:
			return !isDelivering
		default:
			return false
		}
	}, 200*time.Millisecond, 10*time.Millisecond,
		"還在看的那個人的通道被上一個人的離開收掉了")
	assert.Equal(t, 1, testBed.useCase.FollowedSymbolCount())
}

func TestKCandleFollowUseCase_ARoundTheClockMarketIsStillOnlyFollowedWhileSomebodyWatches(t *testing.T) {
	// A market with no ceiling hands out no places, so nothing follows it until a viewer asks.
	testBed := newTaiwanFollowTestBed(t, taipeiFollowAt(t, "2026-09-08T10:00:00+08:00"))
	testBed.tradingSymbolRepository.EXPECT().ListWatched(mock.Anything).Return(
		[]tradingsymbol.TradingSymbol{
			{Symbol: "BTCUSDT", Market: string(market.MarketCrypto), IsWatched: true},
		}, nil).Maybe()

	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	assert.Equal(t, 0, testBed.useCase.FollowedSymbolCount())
}

func TestKCandleFollowUseCase_WatchingASymbolNobodyRegisteredIsRefused(t *testing.T) {
	// The market comes only from registration; it is deliberately never guessed from the name.
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "2454").
		Return(tradingsymbol.TradingSymbol{}, false, nil).Once()
	now := func() time.Time { return followStartedAt }
	followUseCase := NewKCandleFollowUseCase(
		NewMockLiveMarketDataProxy(t),
		kcandle.NewMockKCandleRepository(t),
		tradingSymbolRepository, now, followMarketCatalog(),
		time.Nanosecond, time.Hour, time.Hour, allowingSnapshots(t), time.Second,
	)
	t.Cleanup(followUseCase.Stop)

	_, err := followUseCase.WatchKCandles(t.Context(), "2454")

	assert.ErrorIs(t, err, tradingsymbol.ErrTradingSymbolNotRegistered)
}

// firstUpdateFrom reads one update, failing rather than hanging when none arrives.
func firstUpdateFrom(
	t *testing.T, updates <-chan KCandleFollowUpdateDto,
) KCandleFollowUpdateDto {
	t.Helper()

	select {
	case update := <-updates:
		return update
	case <-time.After(2 * time.Second):
		t.Fatal("the viewer was told nothing in time")

		return KCandleFollowUpdateDto{}
	}
}

func drainFeeds(feedsRequested chan string, count int) []string {
	symbols := make([]string, 0, count)
	for range count {
		select {
		case symbol := <-feedsRequested:
			symbols = append(symbols, symbol)
		case <-time.After(2 * time.Second):
			return symbols
		}
	}

	return symbols
}

// lastStatusOf reads until updates stop and returns the final status, what the viewer is left seeing.
func lastStatusOf(t *testing.T, updates <-chan KCandleFollowUpdateDto) string {
	t.Helper()

	lastStatus := ""
	for {
		select {
		case update, isDelivering := <-updates:
			if !isDelivering {
				return lastStatus
			}
			lastStatus = update.Status
		case <-time.After(2 * time.Second):
			t.Fatal("the viewer was told nothing in time")

			return lastStatus
		}
	}
}

func TestKCandleFollowUseCase_AFollowHeldUpByARosterOutlivesItsLastViewer(t *testing.T) {
	// A roster place is not the viewer's, so their leaving must not give it back.
	testBed := newTaiwanFollowTestBed(t, taipeiFollowAt(t, "2026-09-08T10:00:00+08:00"))
	testBed.watching("2330")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	viewerLeft, viewerLeaves := context.WithCancel(t.Context())
	_, err := testBed.useCase.WatchKCandles(viewerLeft, "2330")
	require.NoError(t, err)

	viewerLeaves()

	// Never, not Eventually: the count already starts at one, so what must hold is that it never drops.
	assert.Never(t, func() bool {
		return testBed.useCase.FollowedSymbolCount() != 1
	}, 500*time.Millisecond, 10*time.Millisecond)
}

func TestKCandleFollowUseCase_ChannelsAreGivenUpBeforeNewOnesAreTaken(t *testing.T) {
	// Exceeding the source's line limit even briefly costs every place, so during a wholesale swap the one-line plan
	// must never see two open lines.
	now := func() time.Time { return taipeiFollowAt(t, "2026-09-08T10:00:00+08:00") }
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	mock.InOrder(
		tradingSymbolRepository.EXPECT().ListWatched(mock.Anything).Return(
			taiwanWatchlist("2330", "2454"), nil).Once(),
		tradingSymbolRepository.EXPECT().ListWatched(mock.Anything).Return(
			taiwanWatchlist("2603", "2609"), nil).Once(),
	)

	concurrentFeeds := &feedCounter{}
	liveMarketDataProxy := NewMockLiveMarketDataProxy(t)
	liveMarketDataProxy.EXPECT().FollowKCandles(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, _ tradingsymbol.LiveFollowChannelVo) (<-chan LiveKCandleVo, error) {
			concurrentFeeds.opened(ctx)

			return make(chan LiveKCandleVo), nil
		}).Maybe()

	followUseCase := NewKCandleFollowUseCase(
		liveMarketDataProxy, kcandle.NewMockKCandleRepository(t),
		tradingSymbolRepository, now, followMarketCatalog(),
		time.Nanosecond, time.Hour, time.Hour, allowingSnapshots(t), time.Second,
	)
	t.Cleanup(followUseCase.Stop)

	require.NoError(t, followUseCase.RefreshFixedFollows(t.Context()))
	// The line must really be open before the swap, or a high-water mark of one proves nothing.
	require.Eventually(t, func() bool { return concurrentFeeds.totalOpened() == 1 },
		2*time.Second, 10*time.Millisecond)

	require.NoError(t, followUseCase.RefreshFixedFollows(t.Context()))

	require.Eventually(t, func() bool { return concurrentFeeds.totalOpened() == 2 },
		2*time.Second, 10*time.Millisecond)
	assert.Equal(t, 1, concurrentFeeds.highWaterMark(),
		"方案只准一條，換名單的那一瞬間也不能有第二條")
	assert.Equal(t, 2, followUseCase.FollowedSymbolCount())
}

func taiwanWatchlist(symbols ...string) []tradingsymbol.TradingSymbol {
	watchedSymbols := make([]tradingsymbol.TradingSymbol, 0, len(symbols))
	for _, symbol := range symbols {
		watchedSymbols = append(watchedSymbols, tradingsymbol.TradingSymbol{
			Symbol: symbol, Market: string(market.MarketTaiwanStock), IsWatched: true,
		})
	}

	return watchedSymbols
}

// feedCounter records the peak number of simultaneously open feeds, the only trace an ordering bug leaves.
// A feed is open until its context ends; reading the context itself, rather than a goroutine that waits on it, keeps a
// released feed from being counted while that goroutine is yet to run.
type feedCounter struct {
	mutex        sync.Mutex
	feedContexts []context.Context
	highest      int
}

func (f *feedCounter) opened(ctx context.Context) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	f.feedContexts = append(f.feedContexts, ctx)

	open := 0
	for _, openedContext := range f.feedContexts {
		if openedContext.Err() == nil {
			open++
		}
	}
	f.highest = max(f.highest, open)
}

// totalOpened tells a high-water mark of one apart from nothing having been opened again.
func (f *feedCounter) totalOpened() int {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	return len(f.feedContexts)
}

func (f *feedCounter) highWaterMark() int {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	return f.highest
}

func TestKCandleFollowUseCase_WatchingFailsWhenTheRegistrationCannotBeRead(t *testing.T) {
	// The registration decides where the feed comes from, so a failed read cannot be carried past.
	storageFailure := errors.New("storage unreachable")
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "2330").
		Return(tradingsymbol.TradingSymbol{}, false, storageFailure).Once()
	now := func() time.Time { return followStartedAt }
	followUseCase := NewKCandleFollowUseCase(
		NewMockLiveMarketDataProxy(t),
		kcandle.NewMockKCandleRepository(t),
		tradingSymbolRepository, now, followMarketCatalog(),
		time.Nanosecond, time.Hour, time.Hour, allowingSnapshots(t), time.Second,
	)
	t.Cleanup(followUseCase.Stop)

	_, err := followUseCase.WatchKCandles(t.Context(), "2330")

	assert.ErrorIs(t, err, storageFailure)
}

func TestKCandleFollowUseCase_HandingOutPlacesFailsWhenTheWatchlistCannotBeRead(t *testing.T) {
	storageFailure := errors.New("storage unreachable")
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	tradingSymbolRepository.EXPECT().ListWatched(mock.Anything).Return(nil, storageFailure).Once()
	now := func() time.Time { return followStartedAt }
	followUseCase := NewKCandleFollowUseCase(
		NewMockLiveMarketDataProxy(t),
		kcandle.NewMockKCandleRepository(t),
		tradingSymbolRepository, now, followMarketCatalog(),
		time.Nanosecond, time.Hour, time.Hour, allowingSnapshots(t), time.Second,
	)
	t.Cleanup(followUseCase.Stop)

	err := followUseCase.RefreshFixedFollows(t.Context())

	assert.ErrorIs(t, err, storageFailure)
}

func TestKCandleFollowUseCase_HandingOutPlacesAfterShutdownStartsNothing(t *testing.T) {
	// A roster pass racing shutdown must not start feeds nothing will close.
	testBed := newTaiwanFollowTestBed(t, taipeiFollowAt(t, "2026-09-08T10:00:00+08:00"))
	testBed.watching("2330", "2454")
	testBed.useCase.Stop()

	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	assert.Equal(t, 0, testBed.useCase.FollowedSymbolCount())
}

func TestKCandleFollowUseCase_HandingOutPlacesLeavesAViewerDrivenFollowAlone(t *testing.T) {
	// A roster pass must not touch viewer-driven follows, or every crypto chart would go dark each round.
	now := func() time.Time { return taipeiFollowAt(t, "2026-09-08T10:00:00+08:00") }
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").Return(
		tradingsymbol.TradingSymbol{
			Symbol: "BTCUSDT", Market: string(market.MarketCrypto), IsWatched: true,
		}, true, nil).Maybe()
	tradingSymbolRepository.EXPECT().ListWatched(mock.Anything).Return(
		taiwanWatchlist("2330"), nil).Maybe()
	liveMarketDataProxy := NewMockLiveMarketDataProxy(t)
	liveMarketDataProxy.EXPECT().FollowKCandles(mock.Anything, mock.Anything).
		Return(make(chan LiveKCandleVo), nil).Maybe()
	followUseCase := NewKCandleFollowUseCase(
		liveMarketDataProxy, kcandle.NewMockKCandleRepository(t),
		tradingSymbolRepository, now, followMarketCatalog(),
		time.Nanosecond, time.Hour, time.Hour, allowingSnapshots(t), time.Second,
	)
	t.Cleanup(followUseCase.Stop)
	_, err := followUseCase.WatchKCandles(t.Context(), "BTCUSDT")
	require.NoError(t, err)

	require.NoError(t, followUseCase.RefreshFixedFollows(t.Context()))

	// The watched one, plus the one holding a Taiwan place.
	assert.Equal(t, 2, followUseCase.FollowedSymbolCount())
}

func TestKCandleFollowUseCase_ASecondPassWithTheSamePlacesChangesNothing(t *testing.T) {
	// The pass runs every five minutes; reissuing places each time would break charts on every pass.
	testBed := newTaiwanFollowTestBed(t, taipeiFollowAt(t, "2026-09-08T10:00:00+08:00"))
	testBed.watching("2330", "2454")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	assert.Equal(t, 2, testBed.useCase.FollowedSymbolCount())
	// Two feeds in total, not four: running follows were left alone.
	assert.Len(t, drainFeeds(testBed.feedsRequested, 3), 2)
}

func TestKCandleFollowUseCase_ALimitedMarketIsFollowedAgainOnceItOpens(t *testing.T) {
	// Closing returns every place, so opening must take them again or the market stays unfollowed all day.
	testBed := newTaiwanFollowTestBed(t, taipeiFollowAt(t, "2026-09-08T21:00:00+08:00"))
	testBed.watching("2330")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))
	require.Equal(t, 0, testBed.useCase.FollowedSymbolCount())

	testBed.clock.MoveTo(taipeiFollowAt(t, "2026-09-09T09:00:00+08:00"))
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	assert.Equal(t, 1, testBed.useCase.FollowedSymbolCount())
}

// sharedChannelTestBed follows a limited market with two symbols on one line and hands the test that channel's feed.
type sharedChannelTestBed struct {
	useCase                 *KCandleFollowUseCase
	tradingSymbolRepository *tradingsymbol.MockTradingSymbolRepository
	// One queue so the opened channel and its feed cannot drift out of step.
	channelsOpened chan openedChannel
	// saved records, in order, the symbol of every candle stored.
	saved chan string
}

type openedChannel struct {
	channel tradingsymbol.LiveFollowChannelVo
	feed    chan LiveKCandleVo
}

func newSharedChannelTestBed(t *testing.T) *sharedChannelTestBed {
	t.Helper()

	liveMarketDataProxy := NewMockLiveMarketDataProxy(t)
	kCandleRepository := kcandle.NewMockKCandleRepository(t)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	// The clock advances on every read; a frozen one would make the ceiling throttle every forming candle.
	var readings atomic.Int64
	now := func() time.Time {
		return taipeiFollowAt(t, "2026-09-08T10:00:00+08:00").
			Add(time.Duration(readings.Add(1)) * time.Second)
	}

	testBed := &sharedChannelTestBed{
		tradingSymbolRepository: tradingSymbolRepository,
		channelsOpened:          make(chan openedChannel, 16),
		saved:                   make(chan string, 16),
	}

	// Recording the stored symbol is the only outside view that a shared-line candle was filed under its own symbol.
	kCandleRepository.EXPECT().Save(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, kCandle kcandle.KCandle) (kcandle.KCandle, error) {
			select {
			case testBed.saved <- kCandle.Symbol:
			default:
			}

			return kCandle, nil
		}).Maybe()

	liveMarketDataProxy.EXPECT().FollowKCandles(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, channel tradingsymbol.LiveFollowChannelVo) (<-chan LiveKCandleVo, error) {
			feed := make(chan LiveKCandleVo, 8)
			// Dropped rather than blocked, so a retry loop cannot wedge the goroutine the test waits to shut down.
			select {
			case testBed.channelsOpened <- openedChannel{channel: channel, feed: feed}:
			default:
			}

			return feed, nil
		}).Maybe()

	// A minimal update ceiling avoids throttling, and a small retry ceiling lets reopens happen within the test.
	testBed.useCase = NewKCandleFollowUseCase(
		liveMarketDataProxy, kCandleRepository, tradingSymbolRepository, now,
		followMarketCatalog(), time.Nanosecond, time.Hour, 10*time.Millisecond, allowingSnapshots(t), time.Second,
	)
	t.Cleanup(testBed.useCase.Stop)

	return testBed
}

// watching sets the watchlist the next refresh reads, replacing the previous answer.
func (s *sharedChannelTestBed) watching(symbols ...string) {
	watchedSymbols := make([]tradingsymbol.TradingSymbol, 0, len(symbols))
	for _, symbol := range symbols {
		watchedSymbols = append(watchedSymbols, tradingsymbol.TradingSymbol{
			Symbol: symbol, Market: string(market.MarketTaiwanStock), IsWatched: true,
		})
	}

	s.tradingSymbolRepository.EXPECT().
		ListWatched(mock.Anything).Return(watchedSymbols, nil).Once()
	s.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error) {
			return tradingsymbol.TradingSymbol{
				Symbol: symbol, Market: string(market.MarketTaiwanStock), IsWatched: true,
			}, true, nil
		}).Maybe()
}

func (s *sharedChannelTestBed) nextChannel(t *testing.T) (tradingsymbol.LiveFollowChannelVo, chan LiveKCandleVo) {
	t.Helper()

	select {
	case opened := <-s.channelsOpened:
		return opened.channel, opened.feed
	case <-time.After(2 * time.Second):
		t.Fatal("沒有任何通道被開起來")

		return tradingsymbol.LiveFollowChannelVo{}, nil
	}
}

func sharedChannelKCandle(t *testing.T, symbol string, closed bool) LiveKCandleVo {
	t.Helper()

	return LiveKCandleVo{
		Symbol:   symbol,
		OpenTime: taipeiFollowAt(t, "2026-09-08T09:59:00+08:00").UTC(),
		Open:     decimal.RequireFromString("100"),
		High:     decimal.RequireFromString("120"),
		Low:      decimal.RequireFromString("90"),
		Close:    decimal.RequireFromString("110"),
		Volume:   decimal.RequireFromString("11"),
		Closed:   closed,
	}
}

// A limited market's whole roster travels on one line, as its plan allows.
func TestKCandleFollowUseCase_ALimitedMarketsRosterTravelsDownOneChannel(t *testing.T) {
	testBed := newSharedChannelTestBed(t)
	testBed.watching("2330", "2454")

	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	channel, _ := testBed.nextChannel(t)
	assert.Equal(t, []string{"2330", "2454"}, channel.Symbols)
	assert.Empty(t, testBed.channelsOpened, "整份名單只該開一條線")
}

// Sharing a line must not mean sharing a picture.
func TestKCandleFollowUseCase_ACandleReachesOnlyTheViewersOfItsOwnSymbol(t *testing.T) {
	testBed := newSharedChannelTestBed(t)
	testBed.watching("2330", "2454")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))
	_, feed := testBed.nextChannel(t)

	viewer, cancelViewer := context.WithCancel(context.Background())
	defer cancelViewer()
	updates, err := testBed.useCase.WatchKCandles(viewer, "2330")
	require.NoError(t, err)

	feed <- sharedChannelKCandle(t, "2454", false)
	feed <- sharedChannelKCandle(t, "2330", false)

	update := <-updates
	assert.Equal(t, "2330", update.Symbol,
		"看 2330 的人不該收到 2454 的那一根——同一條線不等於同一份行情")
	assert.Equal(t, KCandleFollowStatusForming, update.Status)
}

// Only the symbol a closed candle names is stored, or the wrong market would be written undetectably.
func TestKCandleFollowUseCase_OnlyTheSymbolACandleNamesIsStored(t *testing.T) {
	testBed := newSharedChannelTestBed(t)
	testBed.watching("2330", "2454")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))
	_, feed := testBed.nextChannel(t)

	// Deliberately the later symbol, so filing under the line's first symbol would fail.
	feed <- sharedChannelKCandle(t, "2454", true)

	select {
	case saved := <-testBed.saved:
		assert.Equal(t, "2454", saved)
	case <-time.After(2 * time.Second):
		t.Fatal("走完的那一根沒有被存起來")
	}
	assert.Empty(t, testBed.saved, "同一條線上的另一檔不該有任何東西被存入")
}

// One line going down is news for every symbol on it.
func TestKCandleFollowUseCase_AChannelEndingTellsEverySymbolOnIt(t *testing.T) {
	testBed := newSharedChannelTestBed(t)
	testBed.watching("2330", "2454")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))
	_, feed := testBed.nextChannel(t)

	viewer, cancelViewer := context.WithCancel(context.Background())
	defer cancelViewer()
	firstUpdates, firstError := testBed.useCase.WatchKCandles(viewer, "2330")
	require.NoError(t, firstError)
	secondUpdates, secondError := testBed.useCase.WatchKCandles(viewer, "2454")
	require.NoError(t, secondError)

	close(feed)

	assert.Equal(t, KCandleFollowStatusStalled, (<-firstUpdates).Status)
	assert.Equal(t, KCandleFollowStatusStalled, (<-secondUpdates).Status)
}

// Reopening brings the whole roster back, not whichever symbol happened to be first.
func TestKCandleFollowUseCase_AChannelThatComesBackCarriesTheWholeRosterAgain(t *testing.T) {
	testBed := newSharedChannelTestBed(t)
	testBed.watching("2330", "2454")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))
	_, feed := testBed.nextChannel(t)

	close(feed)

	reopened, _ := testBed.nextChannel(t)
	assert.Equal(t, []string{"2330", "2454"}, reopened.Symbols)
}

// A changed roster is a new channel, and the old line ends first because the plan limits concurrent lines.
func TestKCandleFollowUseCase_ARosterThatGainsASymbolRebuildsTheChannel(t *testing.T) {
	testBed := newSharedChannelTestBed(t)
	testBed.watching("2330")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))
	require.NotNil(t, mustChannelSymbols(t, testBed, []string{"2330"}))

	testBed.watching("2330", "2454")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	rebuilt, _ := testBed.nextChannel(t)
	assert.Equal(t, []string{"2330", "2454"}, rebuilt.Symbols)
}

// A symbol winning no place leaves the line's set, and so the line, untouched.
func TestKCandleFollowUseCase_ASymbolThatWinsNoPlaceLeavesTheChannelAlone(t *testing.T) {
	testBed := newSharedChannelTestBed(t)
	testBed.watching("2330", "2454")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))
	require.NotNil(t, mustChannelSymbols(t, testBed, []string{"2330", "2454"}))

	testBed.watching("2330", "2454", "2603")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	assert.Empty(t, testBed.channelsOpened,
		"名額已滿，第三檔進不來，線上的名單沒變就不該重建")
}

func TestKCandleFollowUseCase_ARosterThatLosesASymbolRebuildsTheChannel(t *testing.T) {
	testBed := newSharedChannelTestBed(t)
	testBed.watching("2330", "2454")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))
	require.NotNil(t, mustChannelSymbols(t, testBed, []string{"2330", "2454"}))

	testBed.watching("2330")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	rebuilt, _ := testBed.nextChannel(t)
	assert.Equal(t, []string{"2330"}, rebuilt.Symbols)
}

// An unchanged roster interrupts nobody.
func TestKCandleFollowUseCase_ARosterThatDidNotChangeLeavesTheChannelAlone(t *testing.T) {
	testBed := newSharedChannelTestBed(t)
	testBed.watching("2330", "2454")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))
	require.NotNil(t, mustChannelSymbols(t, testBed, []string{"2330", "2454"}))

	testBed.watching("2330", "2454")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	assert.Empty(t, testBed.channelsOpened, "名單沒變就不該有第二條線被開起來")
}

// A silent line is still open, so it must be released before the next dial or two lines would exceed the plan.
func TestKCandleFollowUseCase_AChannelThatFellSilentIsLetGoOfBeforeTheNextAttempt(t *testing.T) {
	// The clock advances on every read, so the line is found silent as soon as it is checked.
	var readings atomic.Int64
	now := func() time.Time {
		return taipeiFollowAt(t, "2026-09-08T10:00:00+08:00").
			Add(time.Duration(readings.Add(1)) * time.Second)
	}
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	tradingSymbolRepository.EXPECT().ListWatched(mock.Anything).
		Return(taiwanWatchlist("2330"), nil).Maybe()

	concurrentFeeds := &feedCounter{}
	liveMarketDataProxy := NewMockLiveMarketDataProxy(t)
	liveMarketDataProxy.EXPECT().FollowKCandles(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, _ tradingsymbol.LiveFollowChannelVo) (<-chan LiveKCandleVo, error) {
			// Never delivers or ends on its own, like a silent line; it closes only when released.
			concurrentFeeds.opened(ctx)

			return make(chan LiveKCandleVo), nil
		}).Maybe()

	// A zero silence threshold makes every check find the line quiet, forcing repeated retries.
	followUseCase := NewKCandleFollowUseCase(
		liveMarketDataProxy, kcandle.NewMockKCandleRepository(t),
		tradingSymbolRepository, now, followMarketCatalog(),
		time.Nanosecond, 2*time.Millisecond, time.Millisecond, allowingSnapshots(t), time.Second,
	)
	t.Cleanup(followUseCase.Stop)

	require.NoError(t, followUseCase.RefreshFixedFollows(t.Context()))

	// Several attempts are needed, or a high-water mark of one only means nothing was retried.
	require.Eventually(t, func() bool { return concurrentFeeds.totalOpened() >= 3 },
		2*time.Second, 10*time.Millisecond)
	assert.Equal(t, 1, concurrentFeeds.highWaterMark(),
		"安靜的那條線必須先放掉，才能撥下一條——方案只准一條")
}

// A symbol surviving a line rebuild keeps its viewers and must not be told its place is gone.
func TestKCandleFollowUseCase_ASymbolThatSurvivesARebuildKeepsItsViewers(t *testing.T) {
	testBed := newSharedChannelTestBed(t)
	testBed.watching("2330", "2454")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))
	require.NotNil(t, mustChannelSymbols(t, testBed, []string{"2330", "2454"}))

	viewer, cancelViewer := context.WithCancel(context.Background())
	defer cancelViewer()
	updates, err := testBed.useCase.WatchKCandles(viewer, "2330")
	require.NoError(t, err)

	testBed.watching("2330")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	// Stalled, not unavailable: the line is replaced, not the symbol.
	assert.Equal(t, KCandleFollowStatusStalled, (<-updates).Status)

	// The candle on the new line reaches the existing viewer without reconnecting.
	_, rebuiltFeed := testBed.nextChannel(t)
	rebuiltFeed <- sharedChannelKCandle(t, "2330", false)

	select {
	case update := <-updates:
		assert.Equal(t, "2330", update.Symbol)
		assert.Equal(t, KCandleFollowStatusForming, update.Status)
	case <-time.After(2 * time.Second):
		t.Fatal("換線之後，原本的觀看者沒有再收到任何更新")
	}
}

// A symbol that really lost its place hears that, not the promise it will be back.
func TestKCandleFollowUseCase_ASymbolDroppedFromARebuildIsToldItsPlaceIsGone(t *testing.T) {
	testBed := newSharedChannelTestBed(t)
	testBed.watching("2330", "2454")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))
	require.NotNil(t, mustChannelSymbols(t, testBed, []string{"2330", "2454"}))

	viewer, cancelViewer := context.WithCancel(context.Background())
	defer cancelViewer()
	updates, err := testBed.useCase.WatchKCandles(viewer, "2454")
	require.NoError(t, err)

	testBed.watching("2330")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	assert.Equal(t, KCandleFollowStatusUnavailable, (<-updates).Status,
		"被擠掉的那一檔不該先聽到「等一下就回來」")
}

// An emptied roster must actually stop the open line, or the plan is spent on nothing.
func TestKCandleFollowUseCase_ARosterThatEmptiesEndsTheOpenChannel(t *testing.T) {
	testBed := newSharedChannelTestBed(t)
	testBed.watching("2330")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))
	require.NotNil(t, mustChannelSymbols(t, testBed, []string{"2330"}))

	viewer, cancelViewer := context.WithCancel(context.Background())
	defer cancelViewer()
	updates, err := testBed.useCase.WatchKCandles(viewer, "2330")
	require.NoError(t, err)

	testBed.watching()
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	// Being told and then closed distinguishes a real end from a quiet line.
	assert.Equal(t, KCandleFollowStatusUnavailable, (<-updates).Status)
	// Polled without blocking, so a line that never closes fails rather than hangs.
	assert.Eventually(t, func() bool {
		select {
		case _, isDelivering := <-updates:
			return !isDelivering
		default:
			return false
		}
	}, 2*time.Second, 10*time.Millisecond, "名單空了，開著的那條線必須真的收掉")
	assert.Empty(t, testBed.channelsOpened, "收掉之後不該再開新的")
}

// mustChannelSymbols waits for the next channel and asserts its symbols.
func mustChannelSymbols(
	t *testing.T, testBed *sharedChannelTestBed, expectedSymbols []string,
) chan LiveKCandleVo {
	t.Helper()

	channel, feed := testBed.nextChannel(t)
	require.Equal(t, expectedSymbols, channel.Symbols)

	return feed
}

// With no cap, every watched stock is followed.
func TestKCandleFollowUseCase_AnUncappedRosteredMarketFollowsEveryWatchedSymbol(t *testing.T) {
	testBed := newUncappedTaiwanFollowTestBed(t, taipeiFollowAt(t, "2026-09-08T10:00:00+08:00"))
	testBed.watching("1101", "1301", "2317", "2330", "2454", "2603", "2609", "2881")

	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	assert.Equal(t, 8, testBed.useCase.FollowedSymbolCount())
}

// An unwatched stock gets no live updates even with no cap, a case the capped bed cannot distinguish from a cap check.
func TestKCandleFollowUseCase_AViewerOfAnUnwatchedSymbolIsToldSoEvenWhenNothingCapsTheMarket(t *testing.T) {
	testBed := newUncappedTaiwanFollowTestBed(t, taipeiFollowAt(t, "2026-09-08T10:00:00+08:00"))
	testBed.watching("2330", "2454")
	require.NoError(t, testBed.useCase.RefreshFixedFollows(t.Context()))

	updates, err := testBed.useCase.WatchKCandles(t.Context(), "2603")

	require.NoError(t, err)
	update := firstUpdateFrom(t, updates)
	assert.Equal(t, KCandleFollowStatusUnavailable, update.Status)
	assert.Equal(t, "2603", update.Symbol)
	// Still two: watching an unwatched symbol must not start following it.
	assert.Equal(t, 2, testBed.useCase.FollowedSymbolCount())
}
