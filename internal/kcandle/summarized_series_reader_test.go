package kcandle

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type summarizedSpotSeriesUnderTest struct {
	useCase              *KCandleUseCase
	kCandleRepository    *MockKCandleRepository
	summaryDayRepository *MockKCandleSummaryDayRepository
}

func newSummarizedSpotSeriesUnderTest(t *testing.T) summarizedSpotSeriesUnderTest {
	t.Helper()

	mockController := gomock.NewController(t)
	kCandleRepository := NewMockKCandleRepository(mockController)
	summaryDayRepository := NewMockKCandleSummaryDayRepository(mockController)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").
		Return(tradingsymbol.TradingSymbol{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)}, true, nil).Maybe()
	now := func() time.Time { return summarizedSeriesNow }

	return summarizedSpotSeriesUnderTest{
		useCase: NewKCandleUseCase(kCandleRepository, summaryDayRepository, tradingSymbolRepository, tradingSymbolRepository, now,
			market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}), 1000, nil),
		kCandleRepository:    kCandleRepository,
		summaryDayRepository: summaryDayRepository,
	}
}

func (underTest summarizedSpotSeriesUnderTest) expectSpotProbe(firstMissingDay time.Time, summarizedEnd time.Time, probeError error) *gomock.Call {
	return underTest.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(firstMissingDay, summarizedEnd.Add(-time.Microsecond)), 1).
		Return([]KCandle{{Symbol: "BTCUSDT", OpenTime: firstMissingDay}}, probeError)
}

func TestSpotDailySeriesKeepsFiguresNoMinuteReportedUnreported(t *testing.T) {
	underTest := newSummarizedSpotSeriesUnderTest(t)
	minuteWithoutQuoteVolume := KCandle{
		Symbol: "BTCUSDT", OpenTime: octoberDay(11).Add(time.Hour),
		Open: decimal.RequireFromString("100"), High: decimal.RequireFromString("100"),
		Low: decimal.RequireFromString("100"), Close: decimal.RequireFromString("100"),
		Volume: decimal.RequireFromString("1"),
	}
	underTest.summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(11), octoberDay(12)).
		Return(nil, nil)
	underTest.expectSpotProbe(octoberDay(11), octoberDay(12), nil)
	underTest.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(11), octoberDay(11).Add(lastMicrosecondOfADay)), minutesInADay).
		Return([]KCandle{minuteWithoutQuoteVolume}, nil)
	underTest.summaryDayRepository.EXPECT().SaveSummarized(gomock.Any(), gomock.Any()).Return(true, nil)
	underTest.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(12), octoberDay(12)), 1).Return(nil, nil)

	series, seriesError := underTest.useCase.GetKCandleSeries(t.Context(), KCandleSeriesQueryDto{
		Symbol: "BTCUSDT", StartTime: octoberDay(11), EndTime: octoberDay(12), Interval: "1d",
	})
	require.NoError(t, seriesError)

	require.Len(t, series.KCandles, 1)
	assert.False(t, series.KCandles[0].QuoteVolume.Valid)
	assert.True(t, series.KCandles[0].Volume.Equal(decimal.RequireFromString("1")))
}

func TestSpotCoarseSeriesReportsWhicheverReadFails(t *testing.T) {
	failure := errors.New("storage unreachable")
	testCases := []struct {
		name    string
		arrange func(underTest summarizedSpotSeriesUnderTest)
	}{
		{"reading the day states", func(underTest summarizedSpotSeriesUnderTest) {
			underTest.summaryDayRepository.EXPECT().FindDaysInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil, failure)
		}},
		{"probing for any stored minute", func(underTest summarizedSpotSeriesUnderTest) {
			underTest.summaryDayRepository.EXPECT().FindDaysInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil, nil)
			underTest.expectSpotProbe(octoberDay(11), octoberDay(12), failure)
		}},
		{"reading a missing day", func(underTest summarizedSpotSeriesUnderTest) {
			underTest.summaryDayRepository.EXPECT().FindDaysInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil, nil)
			underTest.expectSpotProbe(octoberDay(11), octoberDay(12), nil)
			underTest.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), minutesInADay).Return(nil, failure)
		}},
		{"storing a merged day", func(underTest summarizedSpotSeriesUnderTest) {
			underTest.summaryDayRepository.EXPECT().FindDaysInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				Return(nil, nil)
			underTest.expectSpotProbe(octoberDay(11), octoberDay(12), nil)
			underTest.kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), minutesInADay).Return(nil, nil)
			underTest.summaryDayRepository.EXPECT().SaveSummarized(gomock.Any(), gomock.Any()).Return(false, failure)
		}},
		{"reading the partial end", func(underTest summarizedSpotSeriesUnderTest) {
			underTest.summaryDayRepository.EXPECT().FindDaysInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				Return([]KCandleSummaryDay{{Day: octoberDay(11), Revision: 2, Summarized: true,
					Summaries: []KCandleSummary{{Symbol: "BTCUSDT", Interval: "1d", OpenTime: octoberDay(11)}}}}, nil)
			underTest.kCandleRepository.EXPECT().FindInRange(gomock.Any(), stretchOf(octoberDay(12), octoberDay(12)), 1).
				Return(nil, failure)
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newSummarizedSpotSeriesUnderTest(t)
			testCase.arrange(underTest)

			_, seriesError := underTest.useCase.GetKCandleSeries(t.Context(), KCandleSeriesQueryDto{
				Symbol: "BTCUSDT", StartTime: octoberDay(11), EndTime: octoberDay(12), Interval: "1d",
			})

			assert.ErrorIs(t, seriesError, failure)
		})
	}
}

func spotMinuteAt(openTime time.Time, closePrice string) KCandle {
	price := decimal.RequireFromString(closePrice)
	return KCandle{
		Symbol:   "BTCUSDT",
		OpenTime: openTime,
		Open:     price,
		High:     price,
		Low:      price,
		Close:    price,
		Volume:   decimal.RequireFromString("1"),
	}
}

func TestSpotSummaryFlightCoalescesConcurrentDifferentIntervals(t *testing.T) {
	mockController := gomock.NewController(t)
	kCandleRepository := NewMockKCandleRepository(mockController)
	summaryDayRepository := NewMockKCandleSummaryDayRepository(mockController)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").
		Return(tradingsymbol.TradingSymbol{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)}, true, nil).Maybe()
	now := func() time.Time { return summarizedSeriesNow }

	spotFlight := NewKCandleSummaryFlight[KCandleSummaryDay]()
	kCandleUseCase := NewKCandleUseCase(
		kCandleRepository, summaryDayRepository, tradingSymbolRepository, tradingSymbolRepository, now,
		market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}), 1000, spotFlight)

	dayMinutes := []KCandle{
		spotMinuteAt(octoberDay(11).Add(time.Hour), "100"),
		spotMinuteAt(octoberDay(11).Add(5*time.Hour), "110"),
	}

	summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", gomock.Any(), octoberDay(11), octoberDay(12)).
		Return(nil, nil).Times(2)

	probeCount := atomic.Int32{}
	secondProbed := make(chan struct{})
	kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(11), octoberDay(12).Add(-time.Microsecond)), 1).
		DoAndReturn(func(_ context.Context, _ KCandleQueryDomain, _ int) ([]KCandle, error) {
			if probeCount.Add(1) == 2 {
				close(secondProbed)
			}
			return []KCandle{dayMinutes[0]}, nil
		}).Times(2)

	inFlightEntered := make(chan struct{})
	releaseFlight := make(chan struct{})
	// Both 1d and 4h readers must coalesce onto a single day-minute read and summary save.
	kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(11), octoberDay(11).Add(lastMicrosecondOfADay)), minutesInADay).
		DoAndReturn(func(_ context.Context, _ KCandleQueryDomain, _ int) ([]KCandle, error) {
			close(inFlightEntered)
			<-releaseFlight
			return dayMinutes, nil
		}).Times(1)
	summaryDayRepository.EXPECT().
		SaveSummarized(gomock.Any(), gomock.Any()).Return(true, nil).Times(1)
	kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(12), octoberDay(12)), 1).
		Return(nil, nil).Times(2)

	var dailySeries, fourHourSeries KCandleSeriesDto
	var dailyErr, fourHourErr error
	var waitGroup sync.WaitGroup
	waitGroup.Add(2)

	go func() {
		defer waitGroup.Done()
		dailySeries, dailyErr = kCandleUseCase.GetKCandleSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: octoberDay(11), EndTime: octoberDay(12), Interval: "1d",
		})
	}()

	<-inFlightEntered

	go func() {
		defer waitGroup.Done()
		fourHourSeries, fourHourErr = kCandleUseCase.GetKCandleSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: octoberDay(11), EndTime: octoberDay(12), Interval: "4h",
		})
	}()

	<-secondProbed
	// Give the second caller a moment to attach to the in-flight key before releasing.
	time.Sleep(30 * time.Millisecond)
	close(releaseFlight)
	waitGroup.Wait()

	require.NoError(t, dailyErr)
	require.NoError(t, fourHourErr)
	require.Len(t, dailySeries.KCandles, 1)
	require.Len(t, fourHourSeries.KCandles, 2)
}

func TestSummaryFlightCancelingOneWaiterDoesNotCancelSibling(t *testing.T) {
	underTest := newSummarizedSpotSeriesUnderTest(t)
	dayMinutes := []KCandle{spotMinuteAt(octoberDay(11).Add(time.Hour), "100")}

	underTest.summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(11), octoberDay(12)).
		Return(nil, nil).Times(2)

	probeCount := atomic.Int32{}
	secondProbed := make(chan struct{})
	underTest.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(11), octoberDay(12).Add(-time.Microsecond)), 1).
		DoAndReturn(func(_ context.Context, _ KCandleQueryDomain, _ int) ([]KCandle, error) {
			if probeCount.Add(1) == 2 {
				close(secondProbed)
			}
			return dayMinutes, nil
		}).Times(2)

	inFlightEntered := make(chan struct{})
	releaseFlight := make(chan struct{})
	underTest.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(11), octoberDay(11).Add(lastMicrosecondOfADay)), minutesInADay).
		DoAndReturn(func(workContext context.Context, _ KCandleQueryDomain, _ int) ([]KCandle, error) {
			close(inFlightEntered)
			<-releaseFlight
			if workContext.Err() != nil {
				return nil, workContext.Err()
			}
			return dayMinutes, nil
		}).Times(1)
	underTest.summaryDayRepository.EXPECT().
		SaveSummarized(gomock.Any(), gomock.Any()).Return(true, nil).Times(1)
	underTest.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(12), octoberDay(12)), 1).
		Return(nil, nil).Times(1)

	leaderContext, cancelLeader := context.WithCancel(t.Context())
	defer cancelLeader()
	leaderErrCh := make(chan error, 1)
	go func() {
		_, err := underTest.useCase.GetKCandleSeries(leaderContext, KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: octoberDay(11), EndTime: octoberDay(12), Interval: "1d",
		})
		leaderErrCh <- err
	}()

	<-inFlightEntered

	siblingSeriesCh := make(chan KCandleSeriesDto, 1)
	siblingErrCh := make(chan error, 1)
	go func() {
		series, err := underTest.useCase.GetKCandleSeries(t.Context(), KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: octoberDay(11), EndTime: octoberDay(12), Interval: "1d",
		})
		siblingSeriesCh <- series
		siblingErrCh <- err
	}()

	<-secondProbed
	time.Sleep(30 * time.Millisecond)

	// Canceling the leader must unblock the leader immediately without aborting the shared work for the sibling.
	cancelLeader()
	require.ErrorIs(t, <-leaderErrCh, context.Canceled)

	close(releaseFlight)
	require.NoError(t, <-siblingErrCh)
	assert.Len(t, (<-siblingSeriesCh).KCandles, 1)
}

func TestSummaryFlightCancelingAllWaitersAbortsUnderlyingWorkAndEvictsKey(t *testing.T) {
	underTest := newSummarizedSpotSeriesUnderTest(t)
	dayMinutes := []KCandle{spotMinuteAt(octoberDay(11).Add(time.Hour), "100")}

	underTest.summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(11), octoberDay(12)).
		Return(nil, nil).Times(3)

	probeCount := atomic.Int32{}
	secondProbed := make(chan struct{})
	underTest.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(11), octoberDay(12).Add(-time.Microsecond)), 1).
		DoAndReturn(func(_ context.Context, _ KCandleQueryDomain, _ int) ([]KCandle, error) {
			if probeCount.Add(1) == 2 {
				close(secondProbed)
			}
			return dayMinutes, nil
		}).Times(3)

	inFlightEntered := make(chan struct{})
	workCanceled := make(chan struct{})
	firstCall := underTest.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(11), octoberDay(11).Add(lastMicrosecondOfADay)), minutesInADay).
		DoAndReturn(func(workContext context.Context, _ KCandleQueryDomain, _ int) ([]KCandle, error) {
			close(inFlightEntered)
			<-workContext.Done()
			close(workCanceled)
			return nil, workContext.Err()
		}).Times(1)

	// A third caller arriving after all waiters canceled starts a fresh flight and succeeds.
	underTest.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(11), octoberDay(11).Add(lastMicrosecondOfADay)), minutesInADay).
		After(firstCall).
		Return(dayMinutes, nil).Times(1)
	underTest.summaryDayRepository.EXPECT().
		SaveSummarized(gomock.Any(), gomock.Any()).Return(true, nil).Times(1)
	underTest.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(12), octoberDay(12)), 1).
		Return(nil, nil).Times(1)

	ctx1, cancel1 := context.WithCancel(t.Context())
	ctx2, cancel2 := context.WithCancel(t.Context())
	err1Ch := make(chan error, 1)
	err2Ch := make(chan error, 1)

	go func() {
		_, err := underTest.useCase.GetKCandleSeries(ctx1, KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: octoberDay(11), EndTime: octoberDay(12), Interval: "1d",
		})
		err1Ch <- err
	}()
	<-inFlightEntered

	go func() {
		_, err := underTest.useCase.GetKCandleSeries(ctx2, KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: octoberDay(11), EndTime: octoberDay(12), Interval: "1d",
		})
		err2Ch <- err
	}()
	<-secondProbed
	time.Sleep(30 * time.Millisecond)

	cancel1()
	require.ErrorIs(t, <-err1Ch, context.Canceled)
	select {
	case <-workCanceled:
		t.Fatal("underlying work was canceled while a second waiter was still active")
	default:
	}

	cancel2()
	require.ErrorIs(t, <-err2Ch, context.Canceled)
	select {
	case <-workCanceled:
	case <-time.After(time.Second):
		t.Fatal("underlying work was not canceled after the last waiter left")
	}

	recoveredSeries, recoveredErr := underTest.useCase.GetKCandleSeries(t.Context(), KCandleSeriesQueryDto{
		Symbol: "BTCUSDT", StartTime: octoberDay(11), EndTime: octoberDay(12), Interval: "1d",
	})
	require.NoError(t, recoveredErr)
	require.Len(t, recoveredSeries.KCandles, 1)
}

// latestBuckets reaches for the last two finished buckets before the running one, 2026-10-18.
func latestBuckets(t *testing.T, interval string) IndicatorSourceReachDomain {
	t.Helper()

	intervalDomain, intervalError := market.NewAggregationIntervalDomain(interval)
	require.NoError(t, intervalError)

	return NewIndicatorSourceReachDomain("BTCUSDT", intervalDomain, 2, octoberDay(18))
}

func bucketOpenTimes(candles []KCandle) []time.Time {
	openTimes := make([]time.Time, 0, len(candles))
	for _, candle := range candles {
		openTimes = append(openTimes, candle.OpenTime)
	}

	return openTimes
}

func TestSpotLatestBucketsAreReadStretchByStretch(t *testing.T) {
	failure := errors.New("storage unreachable")
	dailySummaryOf := func(day int) KCandleSummaryDay {
		return KCandleSummaryDay{Symbol: "BTCUSDT", Day: octoberDay(day), Revision: 1, Summarized: true,
			Summaries: []KCandleSummary{{Symbol: "BTCUSDT", Interval: "1d", OpenTime: octoberDay(day)}}}
	}
	emptyDay := func(day int) KCandleSummaryDay {
		return KCandleSummaryDay{Symbol: "BTCUSDT", Day: octoberDay(day), Revision: 1, Summarized: true}
	}
	daysBetween := func(days *MockKCandleSummaryDayRepository, firstDay int, endDay int) *gomock.Call {
		return days.EXPECT().FindDaysInRange(
			gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(firstDay), octoberDay(endDay))
	}
	testCases := []struct {
		name     string
		interval string
		arrange  func(candles *MockKCandleRepository, days *MockKCandleSummaryDayRepository)
		expected []time.Time
		failure  error
	}{
		{"an interval without summaries counts back over the stored minutes", "15m",
			func(candles *MockKCandleRepository, _ *MockKCandleSummaryDayRepository) {
				candles.EXPECT().FindLatestBefore(gomock.Any(), "BTCUSDT", octoberDay(18), 45).
					Return([]KCandle{{OpenTime: octoberDay(17)}}, nil)
			}, []time.Time{octoberDay(17)}, nil},
		{"one stretch is enough when every bucket holds candles", "1d",
			func(_ *MockKCandleRepository, days *MockKCandleSummaryDayRepository) {
				daysBetween(days, 16, 18).Return([]KCandleSummaryDay{dailySummaryOf(16), dailySummaryOf(17)}, nil)
			}, []time.Time{octoberDay(16), octoberDay(17)}, nil},
		{"an empty stretch is jumped over to the candle before it", "1d",
			func(candles *MockKCandleRepository, days *MockKCandleSummaryDayRepository) {
				gomock.InOrder(
					daysBetween(days, 16, 18).Return([]KCandleSummaryDay{emptyDay(16), dailySummaryOf(17)}, nil),
					candles.EXPECT().FindLatestBefore(gomock.Any(), "BTCUSDT", octoberDay(16), 1).
						Return([]KCandle{{OpenTime: octoberDay(12).Add(5 * time.Hour)}}, nil),
					daysBetween(days, 11, 13).Return([]KCandleSummaryDay{emptyDay(11), dailySummaryOf(12)}, nil),
				)
			}, []time.Time{octoberDay(17), octoberDay(12)}, nil},
		{"history running out ends it with what was found", "1d",
			func(candles *MockKCandleRepository, days *MockKCandleSummaryDayRepository) {
				gomock.InOrder(
					daysBetween(days, 16, 18).Return([]KCandleSummaryDay{emptyDay(16), dailySummaryOf(17)}, nil),
					candles.EXPECT().FindLatestBefore(gomock.Any(), "BTCUSDT", octoberDay(16), 1).Return(nil, nil),
				)
			}, []time.Time{octoberDay(17)}, nil},
		{"a stretch that cannot be read is reported", "1d",
			func(_ *MockKCandleRepository, days *MockKCandleSummaryDayRepository) {
				daysBetween(days, 16, 18).Return(nil, failure)
			}, []time.Time{}, failure},
		{"an earlier candle that cannot be looked for is reported", "1d",
			func(candles *MockKCandleRepository, days *MockKCandleSummaryDayRepository) {
				daysBetween(days, 16, 18).Return([]KCandleSummaryDay{emptyDay(16), dailySummaryOf(17)}, nil)
				candles.EXPECT().FindLatestBefore(gomock.Any(), "BTCUSDT", octoberDay(16), 1).Return(nil, failure)
			}, []time.Time{}, failure},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			mockController := gomock.NewController(t)
			candles := NewMockKCandleRepository(mockController)
			days := NewMockKCandleSummaryDayRepository(mockController)
			testCase.arrange(candles, days)

			found, readError := NewKCandleSummarizedSeriesReader(candles, days, nil).
				ReadLatestBuckets(t.Context(), latestBuckets(t, testCase.interval), summarizedSeriesNow)

			assert.ErrorIs(t, readError, testCase.failure)
			assert.Equal(t, testCase.expected, bucketOpenTimes(found))
		})
	}
}
