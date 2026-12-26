package service_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type summarizedSpotSeriesUnderTest struct {
	service              *service.KCandleService
	kCandleRepository    *mocks.MockIKCandleRepository
	summaryDayRepository *mocks.MockIKCandleSummaryDayRepository
}

func newSummarizedSpotSeriesUnderTest(t *testing.T) summarizedSpotSeriesUnderTest {
	t.Helper()

	mockController := gomock.NewController(t)
	kCandleRepository := mocks.NewMockIKCandleRepository(mockController)
	summaryDayRepository := mocks.NewMockIKCandleSummaryDayRepository(mockController)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(mockController)
	tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.TradingSymbol{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)}, true, nil).AnyTimes()
	now := func() time.Time { return summarizedSeriesNow }

	return summarizedSpotSeriesUnderTest{
		service: service.NewKCandleService(kCandleRepository, summaryDayRepository, tradingSymbolRepository, tradingSymbolRepository, now,
			market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}), 1000, nil),
		kCandleRepository:    kCandleRepository,
		summaryDayRepository: summaryDayRepository,
	}
}

func (underTest summarizedSpotSeriesUnderTest) expectSpotProbe(firstMissingDay time.Time, summarizedEnd time.Time, probeError error) *gomock.Call {
	return underTest.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(firstMissingDay, summarizedEnd.Add(-time.Microsecond)), 1).
		Return([]entities.KCandle{{Symbol: "BTCUSDT", OpenTime: firstMissingDay}}, probeError)
}

func TestSpotDailySeriesKeepsFiguresNoMinuteReportedUnreported(t *testing.T) {
	underTest := newSummarizedSpotSeriesUnderTest(t)
	minuteWithoutQuoteVolume := entities.KCandle{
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
		Return([]entities.KCandle{minuteWithoutQuoteVolume}, nil)
	underTest.summaryDayRepository.EXPECT().SaveSummarized(gomock.Any(), gomock.Any()).Return(true, nil)
	underTest.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(12), octoberDay(12)), 1).Return(nil, nil)

	series, seriesError := underTest.service.GetKCandleSeries(t.Context(), dto.KCandleSeriesQueryDto{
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
				Return([]entities.KCandleSummaryDay{{Day: octoberDay(11), Revision: 2, Summarized: true,
					Summaries: []entities.KCandleSummary{{Symbol: "BTCUSDT", Interval: "1d", OpenTime: octoberDay(11)}}}}, nil)
			underTest.kCandleRepository.EXPECT().FindInRange(gomock.Any(), stretchOf(octoberDay(12), octoberDay(12)), 1).
				Return(nil, failure)
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newSummarizedSpotSeriesUnderTest(t)
			testCase.arrange(underTest)

			_, seriesError := underTest.service.GetKCandleSeries(t.Context(), dto.KCandleSeriesQueryDto{
				Symbol: "BTCUSDT", StartTime: octoberDay(11), EndTime: octoberDay(12), Interval: "1d",
			})

			assert.ErrorIs(t, seriesError, failure)
		})
	}
}

func spotMinuteAt(openTime time.Time, closePrice string) entities.KCandle {
	price := decimal.RequireFromString(closePrice)
	return entities.KCandle{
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
	kCandleRepository := mocks.NewMockIKCandleRepository(mockController)
	summaryDayRepository := mocks.NewMockIKCandleSummaryDayRepository(mockController)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(mockController)
	tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.TradingSymbol{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)}, true, nil).AnyTimes()
	now := func() time.Time { return summarizedSeriesNow }

	spotFlight := service.NewKCandleSummaryFlight[entities.KCandleSummaryDay]()
	kCandleService := service.NewKCandleService(
		kCandleRepository, summaryDayRepository, tradingSymbolRepository, tradingSymbolRepository, now,
		market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}), 1000, spotFlight)

	dayMinutes := []entities.KCandle{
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
		DoAndReturn(func(_ context.Context, _ domains.KCandleQueryDomain, _ int) ([]entities.KCandle, error) {
			if probeCount.Add(1) == 2 {
				close(secondProbed)
			}
			return []entities.KCandle{dayMinutes[0]}, nil
		}).Times(2)

	inFlightEntered := make(chan struct{})
	releaseFlight := make(chan struct{})
	// Both 1d and 4h readers must coalesce onto a single day-minute read and summary save.
	kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(11), octoberDay(11).Add(lastMicrosecondOfADay)), minutesInADay).
		DoAndReturn(func(_ context.Context, _ domains.KCandleQueryDomain, _ int) ([]entities.KCandle, error) {
			close(inFlightEntered)
			<-releaseFlight
			return dayMinutes, nil
		}).Times(1)
	summaryDayRepository.EXPECT().
		SaveSummarized(gomock.Any(), gomock.Any()).Return(true, nil).Times(1)
	kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(12), octoberDay(12)), 1).
		Return(nil, nil).Times(2)

	var dailySeries, fourHourSeries dto.KCandleSeriesDto
	var dailyErr, fourHourErr error
	var waitGroup sync.WaitGroup
	waitGroup.Add(2)

	go func() {
		defer waitGroup.Done()
		dailySeries, dailyErr = kCandleService.GetKCandleSeries(t.Context(), dto.KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: octoberDay(11), EndTime: octoberDay(12), Interval: "1d",
		})
	}()

	<-inFlightEntered

	go func() {
		defer waitGroup.Done()
		fourHourSeries, fourHourErr = kCandleService.GetKCandleSeries(t.Context(), dto.KCandleSeriesQueryDto{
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
	dayMinutes := []entities.KCandle{spotMinuteAt(octoberDay(11).Add(time.Hour), "100")}

	underTest.summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(11), octoberDay(12)).
		Return(nil, nil).Times(2)

	probeCount := atomic.Int32{}
	secondProbed := make(chan struct{})
	underTest.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(11), octoberDay(12).Add(-time.Microsecond)), 1).
		DoAndReturn(func(_ context.Context, _ domains.KCandleQueryDomain, _ int) ([]entities.KCandle, error) {
			if probeCount.Add(1) == 2 {
				close(secondProbed)
			}
			return dayMinutes, nil
		}).Times(2)

	inFlightEntered := make(chan struct{})
	releaseFlight := make(chan struct{})
	underTest.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(11), octoberDay(11).Add(lastMicrosecondOfADay)), minutesInADay).
		DoAndReturn(func(workContext context.Context, _ domains.KCandleQueryDomain, _ int) ([]entities.KCandle, error) {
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
		_, err := underTest.service.GetKCandleSeries(leaderContext, dto.KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: octoberDay(11), EndTime: octoberDay(12), Interval: "1d",
		})
		leaderErrCh <- err
	}()

	<-inFlightEntered

	siblingSeriesCh := make(chan dto.KCandleSeriesDto, 1)
	siblingErrCh := make(chan error, 1)
	go func() {
		series, err := underTest.service.GetKCandleSeries(t.Context(), dto.KCandleSeriesQueryDto{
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
	dayMinutes := []entities.KCandle{spotMinuteAt(octoberDay(11).Add(time.Hour), "100")}

	underTest.summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(11), octoberDay(12)).
		Return(nil, nil).Times(3)

	probeCount := atomic.Int32{}
	secondProbed := make(chan struct{})
	underTest.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(11), octoberDay(12).Add(-time.Microsecond)), 1).
		DoAndReturn(func(_ context.Context, _ domains.KCandleQueryDomain, _ int) ([]entities.KCandle, error) {
			if probeCount.Add(1) == 2 {
				close(secondProbed)
			}
			return dayMinutes, nil
		}).Times(3)

	inFlightEntered := make(chan struct{})
	workCanceled := make(chan struct{})
	firstCall := underTest.kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(11), octoberDay(11).Add(lastMicrosecondOfADay)), minutesInADay).
		DoAndReturn(func(workContext context.Context, _ domains.KCandleQueryDomain, _ int) ([]entities.KCandle, error) {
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
		_, err := underTest.service.GetKCandleSeries(ctx1, dto.KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: octoberDay(11), EndTime: octoberDay(12), Interval: "1d",
		})
		err1Ch <- err
	}()
	<-inFlightEntered

	go func() {
		_, err := underTest.service.GetKCandleSeries(ctx2, dto.KCandleSeriesQueryDto{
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

	recoveredSeries, recoveredErr := underTest.service.GetKCandleSeries(t.Context(), dto.KCandleSeriesQueryDto{
		Symbol: "BTCUSDT", StartTime: octoberDay(11), EndTime: octoberDay(12), Interval: "1d",
	})
	require.NoError(t, recoveredErr)
	require.Len(t, recoveredSeries.KCandles, 1)
}
