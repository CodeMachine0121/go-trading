package livefollow

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// contractFollowTestBed follows a contract watchlist of ETHUSDT and BTCUSDT (DOGEUSDT known but not followed) and has
// no K candle store, since a contract follow cannot store candles.
type contractFollowTestBed struct {
	useCase        *ContractKCandleFollowUseCase
	feedsRequested chan tradingsymbol.LiveFollowChannelVo
}

func newContractFollowTestBed(
	t *testing.T, updateIntervalCeiling time.Duration,
	feedFor func(attempt int) (<-chan LiveKCandleVo, error),
) *contractFollowTestBed {
	t.Helper()

	liveMarketDataProxy := NewMockLiveMarketDataProxy(t)

	var readings atomic.Int64
	now := func() time.Time {
		return followStartedAt.Add(time.Duration(readings.Add(1)) * time.Second)
	}

	contractTradingSymbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(t)
	contractTradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error) {
			switch symbol {
			case "BTCUSDT", "ETHUSDT":
				return tradingsymbol.ContractTradingSymbol{Symbol: symbol, IsWatched: true}, true, nil
			case "DOGEUSDT":
				return tradingsymbol.ContractTradingSymbol{Symbol: symbol}, true, nil
			}

			return tradingsymbol.ContractTradingSymbol{}, false, nil
		}).Maybe()

	testBed := &contractFollowTestBed{feedsRequested: make(chan tradingsymbol.LiveFollowChannelVo, 16)}

	var attempts atomic.Int64
	liveMarketDataProxy.EXPECT().FollowKCandles(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, channel tradingsymbol.LiveFollowChannelVo) (<-chan LiveKCandleVo, error) {
			select {
			case testBed.feedsRequested <- channel:
			default:
			}

			return feedFor(int(attempts.Add(1)))
		}).Maybe()

	testBed.useCase = NewContractKCandleFollowUseCase(
		liveMarketDataProxy, contractTradingSymbolRepository, now,
		updateIntervalCeiling, time.Hour, 10*time.Millisecond)
	t.Cleanup(testBed.useCase.Stop)

	return testBed
}

// oneContractFeed is a test bed whose every attempt is handed the same feed.
func oneContractFeed(t *testing.T) (*contractFollowTestBed, *liveFeed) {
	feed := newLiveFeed()

	return newContractFollowTestBed(t, time.Nanosecond, func(int) (<-chan LiveKCandleVo, error) {
		return feed.kCandles, nil
	}), feed
}

func TestContractKCandleFollowUseCase_AContractIsFollowedOnceHoweverManyWatchIt(t *testing.T) {
	testBed, feed := oneContractFeed(t)

	firstViewer, firstViewerLeaves := context.WithCancel(context.Background())
	defer firstViewerLeaves()
	firstUpdates, firstError := testBed.useCase.WatchContractKCandles(firstViewer, "BTCUSDT")
	require.NoError(t, firstError)
	assert.Equal(t, 1, testBed.useCase.FollowedSymbolCount())

	secondViewer, secondViewerLeaves := context.WithCancel(context.Background())
	defer secondViewerLeaves()
	secondUpdates, secondError := testBed.useCase.WatchContractKCandles(secondViewer, "BTCUSDT")
	require.NoError(t, secondError)
	assert.Equal(t, 1, testBed.useCase.FollowedSymbolCount(), "第二個觀看者不該讓系統跟第二份")

	// One line carrying exactly this contract, and no second line for the second viewer.
	channel := <-testBed.feedsRequested
	assert.Equal(t, []string{"BTCUSDT"}, channel.Symbols)
	assert.Empty(t, testBed.feedsRequested, "第二個觀看者不該讓系統多開一條連線")

	feed.report(liveKCandleAt(followOpenTime, "64000.5", false))

	assert.Equal(t, "64000.5", firstUpdateFrom(t, firstUpdates).KCandle.Close.String())
	assert.Equal(t, "64000.5", firstUpdateFrom(t, secondUpdates).KCandle.Close.String())
}

func TestContractKCandleFollowUseCase_AContractFollowEndsOnlyWithItsLastViewer(t *testing.T) {
	testBed, feed := oneContractFeed(t)

	firstViewer, firstViewerLeaves := context.WithCancel(context.Background())
	secondViewer, secondViewerLeaves := context.WithCancel(context.Background())
	firstUpdates, _ := testBed.useCase.WatchContractKCandles(firstViewer, "BTCUSDT")
	_, _ = testBed.useCase.WatchContractKCandles(secondViewer, "BTCUSDT")

	secondViewerLeaves()
	time.Sleep(followSettleTime)
	assert.Equal(t, 1, testBed.useCase.FollowedSymbolCount(), "還有人在看就該繼續跟")

	feed.report(liveKCandleAt(followOpenTime, "64000.5", false))
	assert.Equal(t, KCandleFollowStatusForming, firstUpdateFrom(t, firstUpdates).Status,
		"剩下那位觀看者應照常收到更新")

	firstViewerLeaves()
	assert.Eventually(t, func() bool { return testBed.useCase.FollowedSymbolCount() == 0 },
		time.Second, 10*time.Millisecond, "最後一個觀看者離開後就該停止跟盤")
}

// A viewer arriving mid-candle is handed the shape so far rather than an empty chart.
func TestContractKCandleFollowUseCase_AContractViewerArrivingMidCandleIsGivenTheShapeSoFar(t *testing.T) {
	testBed, feed := oneContractFeed(t)

	firstViewer, firstViewerLeaves := context.WithCancel(context.Background())
	defer firstViewerLeaves()
	firstUpdates, _ := testBed.useCase.WatchContractKCandles(firstViewer, "BTCUSDT")
	feed.report(liveKCandleAt(followOpenTime, "64000.5", false))
	require.Equal(t, "64000.5", firstUpdateFrom(t, firstUpdates).KCandle.Close.String())

	lateViewer, lateViewerLeaves := context.WithCancel(context.Background())
	defer lateViewerLeaves()
	lateUpdates, _ := testBed.useCase.WatchContractKCandles(lateViewer, "BTCUSDT")

	update := firstUpdateFrom(t, lateUpdates)
	assert.Equal(t, KCandleFollowStatusForming, update.Status)
	assert.Equal(t, "64000.5", update.KCandle.Close.String())
}

// Watching a contract never touches the spot follow of the same code, and the reverse.
func TestContractKCandleFollowUseCase_AContractAndTheSpotMarketOfTheSameCodeAreFollowedApart(t *testing.T) {
	spotFeed := newLiveFeed()
	spotBed := newFollowTestBed(t, func(string) (<-chan LiveKCandleVo, error) {
		return spotFeed.kCandles, nil
	})
	contractBed, contractFeed := oneContractFeed(t)

	spotViewer, spotViewerLeaves := context.WithCancel(context.Background())
	defer spotViewerLeaves()
	spotUpdates, _ := spotBed.useCase.WatchKCandles(spotViewer, "BTCUSDT")

	contractViewer, contractViewerLeaves := context.WithCancel(context.Background())
	defer contractViewerLeaves()
	contractUpdates, err := contractBed.useCase.WatchContractKCandles(contractViewer, "BTCUSDT")
	require.NoError(t, err)

	assert.Equal(t, 1, spotBed.useCase.FollowedSymbolCount(), "現貨那一份不因合約有人在看而多或少")
	assert.Equal(t, 1, contractBed.useCase.FollowedSymbolCount())

	spotFeed.report(liveKCandleAt(followOpenTime, "64100", false))
	contractFeed.report(liveKCandleAt(followOpenTime, "64000.5", false))

	assert.Equal(t, "64100", firstUpdateFrom(t, spotUpdates).KCandle.Close.String())
	assert.Equal(t, "64000.5", firstUpdateFrom(t, contractUpdates).KCandle.Close.String(),
		"合約觀看者收到的是合約的價格")
}

func TestContractKCandleFollowUseCase_OnlyAContractOnTheContractWatchlistIsFollowed(t *testing.T) {
	testCases := []struct {
		name            string
		symbol          string
		expectedError   error
		expectedWording string
	}{
		{name: "a followed contract", symbol: "ETHUSDT"},
		{name: "a contract the system has never heard of", symbol: "NOPEUSDT",
			expectedError: tradingsymbol.ErrTradingSymbolNotRegistered, expectedWording: "找不到這個合約標的 NOPEUSDT"},
		{name: "a known contract that is not followed", symbol: "DOGEUSDT",
			expectedError:   ErrContractTradingSymbolNotWatched,
			expectedWording: "DOGEUSDT 不在合約追蹤名單上——請先把它加進合約追蹤名單"},
		{name: "no contract named at all", symbol: "  ",
			expectedError: contractkcandle.ErrContractKCandleValidation},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			testBed, _ := oneContractFeed(t)
			viewer, viewerLeaves := context.WithCancel(context.Background())
			defer viewerLeaves()

			_, err := testBed.useCase.WatchContractKCandles(viewer, testCase.symbol)

			if testCase.expectedError == nil {
				require.NoError(t, err)
				assert.Equal(t, 1, testBed.useCase.FollowedSymbolCount())

				return
			}

			require.ErrorIs(t, err, testCase.expectedError)
			assert.ErrorContains(t, err, testCase.expectedWording)
			assert.Equal(t, 0, testBed.useCase.FollowedSymbolCount(), "被拒絕的不該開始跟")
		})
	}
}

func TestContractKCandleFollowUseCase_WatchingAContractFailsWhenItsEntryCannotBeRead(t *testing.T) {
	contractTradingSymbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(t)
	contractTradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").
		Return(tradingsymbol.ContractTradingSymbol{}, false, errors.New("the database went away")).Once()
	followUseCase := NewContractKCandleFollowUseCase(
		NewMockLiveMarketDataProxy(t), contractTradingSymbolRepository,
		testsupport.NeverReadsTime(t), time.Nanosecond, time.Hour, time.Millisecond)

	_, err := followUseCase.WatchContractKCandles(context.Background(), "BTCUSDT")

	assert.EqualError(t, err, "the database went away")
}

// What arrives is the last-price candle and nothing else.
func TestContractKCandleFollowUseCase_AContractUpdateCarriesTheLastPriceCandle(t *testing.T) {
	testBed, feed := oneContractFeed(t)
	viewer, viewerLeaves := context.WithCancel(context.Background())
	defer viewerLeaves()
	updates, _ := testBed.useCase.WatchContractKCandles(viewer, "BTCUSDT")

	reported := liveKCandleAt(followOpenTime, "64000.5", false)
	reported.QuoteVolume = decimal.NewNullDecimal(decimal.RequireFromString("64000.5"))
	reported.TakerBuyBaseVolume = decimal.NewNullDecimal(decimal.RequireFromString("0.4"))
	reported.TakerBuyQuoteVolume = decimal.NewNullDecimal(decimal.RequireFromString("25600.2"))
	feed.report(reported)

	update := firstUpdateFrom(t, updates)
	assert.Equal(t, "BTCUSDT", update.Symbol)
	assert.Equal(t, followOpenTime, update.KCandle.OpenTime)
	assert.Equal(t, "100", update.KCandle.Open.String())
	assert.Equal(t, "120", update.KCandle.High.String())
	assert.Equal(t, "90", update.KCandle.Low.String())
	assert.Equal(t, "64000.5", update.KCandle.Close.String())
	assert.Equal(t, "1", update.KCandle.Volume.String())
	assert.Equal(t, "64000.5", update.KCandle.QuoteVolume.Decimal.String())
	assert.Equal(t, "0.4", update.KCandle.TakerBuyBaseVolume.Decimal.String())
	assert.Equal(t, "25600.2", update.KCandle.TakerBuyQuoteVolume.Decimal.String())
}

// The line going down is said; coming back gives the shape now and replays nothing.
func TestContractKCandleFollowUseCase_AContractViewerIsToldOfAnOutageAndGivenTheShapeNowWhenItEnds(t *testing.T) {
	firstFeed, secondFeed := newLiveFeed(), newLiveFeed()
	testBed := newContractFollowTestBed(t, time.Nanosecond, func(attempt int) (<-chan LiveKCandleVo, error) {
		if attempt == 1 {
			return firstFeed.kCandles, nil
		}

		return secondFeed.kCandles, nil
	})
	viewer, viewerLeaves := context.WithCancel(context.Background())
	defer viewerLeaves()
	updates, _ := testBed.useCase.WatchContractKCandles(viewer, "BTCUSDT")

	firstFeed.end()
	assert.Equal(t, KCandleFollowStatusStalled, firstUpdateFrom(t, updates).Status,
		"跟盤停了要告訴觀看者")

	secondFeed.report(liveKCandleAt(followOpenTime.Add(2*time.Minute), "64100", false))
	update := firstUpdateFrom(t, updates)
	assert.Equal(t, KCandleFollowStatusForming, update.Status)
	assert.Equal(t, "64100", update.KCandle.Close.String(), "重新跟上給的是現在的樣子")
}

// A source that refuses outright is retried rather than given up on.
func TestContractKCandleFollowUseCase_AContractSourceThatRefusesIsRetried(t *testing.T) {
	feed := newLiveFeed()
	testBed := newContractFollowTestBed(t, time.Nanosecond, func(attempt int) (<-chan LiveKCandleVo, error) {
		if attempt == 1 {
			return nil, errors.New("the venue said no")
		}

		return feed.kCandles, nil
	})
	viewer, viewerLeaves := context.WithCancel(context.Background())
	defer viewerLeaves()
	updates, _ := testBed.useCase.WatchContractKCandles(viewer, "BTCUSDT")

	assert.Equal(t, KCandleFollowStatusStalled, firstUpdateFrom(t, updates).Status)
	feed.report(liveKCandleAt(followOpenTime, "64000.5", false))
	assert.Equal(t, KCandleFollowStatusForming, firstUpdateFrom(t, updates).Status)
}

// Contracts never close and have no place ceiling, so a viewer is never told the market is shut or full.
func TestContractKCandleFollowUseCase_AContractViewerIsNeverToldTheMarketIsShutOrFull(t *testing.T) {
	testBed, feed := oneContractFeed(t)
	viewer, viewerLeaves := context.WithCancel(context.Background())
	defer viewerLeaves()
	updates, _ := testBed.useCase.WatchContractKCandles(viewer, "BTCUSDT")

	feed.report(liveKCandleAt(followOpenTime, "64000.5", true))

	status := firstUpdateFrom(t, updates).Status
	assert.NotEqual(t, KCandleFollowStatusMarketClosed, status)
	assert.NotEqual(t, KCandleFollowStatusUnavailable, status)
	assert.Equal(t, KCandleFollowStatusClosed, status)
}

func TestContractKCandleFollowUseCase_StoppingEndsEveryContractFollowAndTurnsLateViewersAway(t *testing.T) {
	testBed, _ := oneContractFeed(t)
	viewer, viewerLeaves := context.WithCancel(context.Background())
	updates, _ := testBed.useCase.WatchContractKCandles(viewer, "BTCUSDT")

	testBed.useCase.Stop()
	testBed.useCase.Stop()

	_, stillOpen := <-updates
	assert.False(t, stillOpen, "關機時每一位觀看者的更新都要關上")
	assert.Equal(t, 0, testBed.useCase.FollowedSymbolCount())

	_, err := testBed.useCase.WatchContractKCandles(context.Background(), "BTCUSDT")
	assert.ErrorIs(t, err, ErrKCandleFollowStopped)

	// Leaving after the shutdown changes nothing and does not panic.
	viewerLeaves()
	time.Sleep(followSettleTime)
	assert.Equal(t, 0, testBed.useCase.FollowedSymbolCount())
}

// A late leaver of an earlier follow must never close a later follow's viewer holding the same id.
func TestContractKCandleFollowUseCase_ALateLeaverNeverClosesALaterContractFollowsViewer(t *testing.T) {
	testBed, _ := oneContractFeed(t)

	firstViewer, firstViewerLeaves := context.WithCancel(context.Background())
	_, _ = testBed.useCase.WatchContractKCandles(firstViewer, "BTCUSDT")
	firstViewerLeaves()
	assert.Eventually(t, func() bool { return testBed.useCase.FollowedSymbolCount() == 0 },
		time.Second, 10*time.Millisecond)

	secondViewer, secondViewerLeaves := context.WithCancel(context.Background())
	defer secondViewerLeaves()
	_, _ = testBed.useCase.WatchContractKCandles(secondViewer, "BTCUSDT")
	time.Sleep(followSettleTime)

	assert.Equal(t, 1, testBed.useCase.FollowedSymbolCount(), "後來那一份跟盤不該被先前的離開收掉")
}

// A candle naming a contract this line does not carry is dropped rather than drawn on another chart.
func TestContractKCandleFollowUseCase_ACandleNamingAnotherContractIsDropped(t *testing.T) {
	testBed, feed := oneContractFeed(t)
	viewer, viewerLeaves := context.WithCancel(context.Background())
	defer viewerLeaves()
	updates, _ := testBed.useCase.WatchContractKCandles(viewer, "BTCUSDT")

	stranger := liveKCandleAt(followOpenTime, "3000", false)
	stranger.Symbol = "ETHUSDT"
	feed.report(stranger)
	feed.report(liveKCandleAt(followOpenTime, "64000.5", false))

	update := firstUpdateFrom(t, updates)
	assert.Equal(t, "BTCUSDT", update.Symbol)
	assert.Equal(t, "64000.5", update.KCandle.Close.String(), "別的合約的那一根不該畫到這張圖上")
}

// Watch status is checked only on arrival: a contract removed mid-watch keeps its viewer while newcomers are refused.
func TestContractKCandleFollowUseCase_AContractTakenOffTheWatchlistMidWatchKeepsItsViewer(t *testing.T) {
	var readings atomic.Int64
	now := func() time.Time {
		return followStartedAt.Add(time.Duration(readings.Add(1)) * time.Second)
	}

	feed := newLiveFeed()
	liveMarketDataProxy := NewMockLiveMarketDataProxy(t)
	liveMarketDataProxy.EXPECT().FollowKCandles(mock.Anything, mock.Anything).
		Return(feed.kCandles, nil).Maybe()

	var isWatched atomic.Bool
	isWatched.Store(true)
	contractTradingSymbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(t)
	contractTradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").RunAndReturn(
		func(context.Context, string) (tradingsymbol.ContractTradingSymbol, bool, error) {
			return tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: isWatched.Load()}, true, nil
		}).Maybe()

	followUseCase := NewContractKCandleFollowUseCase(
		liveMarketDataProxy, contractTradingSymbolRepository, now,
		time.Nanosecond, time.Hour, 10*time.Millisecond)
	t.Cleanup(followUseCase.Stop)

	viewer, viewerLeaves := context.WithCancel(context.Background())
	defer viewerLeaves()
	updates, err := followUseCase.WatchContractKCandles(viewer, "BTCUSDT")
	require.NoError(t, err)

	isWatched.Store(false)

	_, err = followUseCase.WatchContractKCandles(context.Background(), "BTCUSDT")
	assert.ErrorIs(t, err, ErrContractTradingSymbolNotWatched, "新來的觀看者照規則被拒絕")

	feed.report(liveKCandleAt(followOpenTime, "64000.5", false))
	assert.Equal(t, "64000.5", firstUpdateFrom(t, updates).KCandle.Close.String(),
		"已經在看的人照常收到，直到他離開")
}

// With a real ceiling, a new follow's first forming candle arrives at once and the next inside the ceiling is held
// back.
func TestContractKCandleFollowUseCase_TheFirstFormingContractCandleArrivesAtOnceAndTheNextIsThrottled(t *testing.T) {
	feed := newLiveFeed()
	testBed := newContractFollowTestBed(t, 10*time.Second, func(int) (<-chan LiveKCandleVo, error) {
		return feed.kCandles, nil
	})
	viewer, viewerLeaves := context.WithCancel(context.Background())
	defer viewerLeaves()
	updates, _ := testBed.useCase.WatchContractKCandles(viewer, "BTCUSDT")

	feed.report(liveKCandleAt(followOpenTime, "64000", false))
	first := firstUpdateFrom(t, updates)
	assert.Equal(t, KCandleFollowStatusForming, first.Status)
	assert.Equal(t, "64000", first.KCandle.Close.String(), "第一個觀看者要立刻收到進行中的那一根")

	feed.report(liveKCandleAt(followOpenTime, "64001", false))
	feed.report(liveKCandleAt(followOpenTime, "64002", true))
	closed := firstUpdateFrom(t, updates)
	assert.Equal(t, KCandleFollowStatusClosed, closed.Status, "上限內的下一根進行中被擋下，走完的照送")
	assert.Equal(t, "64002", closed.KCandle.Close.String())
	assert.Empty(t, updates)
}

// Shutting down closes every contract viewer's updates and turns later ones away.
func TestContractKCandleFollowUseCase_StoppingTheContractLiveFollowEndsEveryViewer(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 9, 24, 9, 0, 0, 0, time.UTC) }
	liveMarketDataProxy := NewMockLiveMarketDataProxy(t)
	liveMarketDataProxy.EXPECT().FollowKCandles(mock.Anything, mock.Anything).
		Return(make(chan LiveKCandleVo), nil).Maybe()
	contractTradingSymbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(t)
	contractTradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").
		Return(tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil).Maybe()

	followUseCase := NewContractKCandleFollowUseCase(
		liveMarketDataProxy, contractTradingSymbolRepository, now,
		time.Nanosecond, time.Hour, time.Millisecond)

	viewer, viewerLeaves := context.WithCancel(context.Background())
	defer viewerLeaves()
	updates, err := followUseCase.WatchContractKCandles(viewer, "BTCUSDT")
	require.NoError(t, err)

	followUseCase.Stop()

	_, stillOpen := <-updates
	assert.False(t, stillOpen)
	_, err = followUseCase.WatchContractKCandles(context.Background(), "BTCUSDT")
	assert.ErrorIs(t, err, ErrKCandleFollowStopped)
}
