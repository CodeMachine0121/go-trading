package service_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

func TestSpotSummaryFlightSharesCoalescingAcrossSeriesAndIndicatorCalculation(t *testing.T) {
	mockController := gomock.NewController(t)
	kCandleRepository := mocks.NewMockIKCandleRepository(mockController)
	summaryDayRepository := mocks.NewMockIKCandleSummaryDayRepository(mockController)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(mockController)
	tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
		Return(tradingsymbol.TradingSymbol{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)}, true, nil).AnyTimes()
	scriptProxy := mocks.NewMockIIndicatorScriptProxy(mockController)
	clockProxy := mocks.NewMockIClockProxy(mockController)
	// Fixed at 2026-10-12T00:00:00Z so both a 1d series and a 1-bar 1d indicator calculation target octoberDay(11).
	now := octoberDay(12)
	clockProxy.EXPECT().Now().Return(now).AnyTimes()
	catalog := market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}})

	sharedFlight := service.NewKCandleSummaryFlight[entities.KCandleSummaryDay]()
	kCandleService := service.NewKCandleService(
		kCandleRepository, summaryDayRepository, tradingSymbolRepository, tradingSymbolRepository, clockProxy.Now, catalog, 1000, sharedFlight)
	indicatorService := service.NewIndicatorCalculationService(
		kCandleRepository, summaryDayRepository, tradingSymbolRepository, scriptProxy, clockProxy, catalog, 1000, sharedFlight)

	price := decimal.RequireFromString("105")
	dayMinutes := []entities.KCandle{{
		Symbol: "BTCUSDT", OpenTime: octoberDay(11).Add(time.Hour),
		Open: price, High: price, Low: price, Close: price, Volume: decimal.RequireFromString("1"),
	}}

	summaryDayRepository.EXPECT().
		FindDaysInRange(gomock.Any(), "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(11), octoberDay(12)).
		Return(nil, nil).Times(2)

	probeCount := atomic.Int32{}
	secondProbed := make(chan struct{})
	kCandleRepository.EXPECT().
		FindInRange(gomock.Any(), stretchOf(octoberDay(11), octoberDay(12).Add(-time.Microsecond)), 1).
		DoAndReturn(func(_ context.Context, _ domains.KCandleQueryDomain, _ int) ([]entities.KCandle, error) {
			if probeCount.Add(1) == 2 {
				close(secondProbed)
			}
			return dayMinutes, nil
		}).Times(2)

	inFlightEntered := make(chan struct{})
	releaseFlight := make(chan struct{})
	// Cross-service coalescing: chart series + indicator calculation read and write octoberDay(11) once.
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
		Return(nil, nil).AnyTimes()
	scriptProxy.EXPECT().
		Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(map[string]vo.IndicatorValueVo{"close": {Numbers: []float64{105}}}, nil).Times(1)

	var seriesErr, indicatorErr error
	var waitGroup sync.WaitGroup
	waitGroup.Add(2)

	go func() {
		defer waitGroup.Done()
		_, seriesErr = kCandleService.GetKCandleSeries(t.Context(), dto.KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: octoberDay(11), EndTime: octoberDay(12), Interval: "1d",
		})
	}()

	<-inFlightEntered

	go func() {
		defer waitGroup.Done()
		_, indicatorErr = indicatorService.CalculateIndicator(t.Context(), dto.IndicatorCalculationRequestDto{
			Symbol:              "BTCUSDT",
			AggregationInterval: "1d",
			StartTime:           octoberDay(11),
			EndTime:             octoberDay(12),
			Script:              "script",
		})
	}()

	<-secondProbed
	time.Sleep(30 * time.Millisecond)
	close(releaseFlight)
	waitGroup.Wait()

	require.NoError(t, seriesErr)
	require.NoError(t, indicatorErr)
}
