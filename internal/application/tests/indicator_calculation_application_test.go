package application_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// indicatorNow sits on a five-minute edge, so the 09:10 candle belongs to a finished bucket.
var indicatorNow = at(9, 15)

// indicatorCutoff is where a read stops at five-minute coarseness: the start of the
// five minutes still running.
var indicatorCutoff = indicatorNow

type indicatorUnderTest struct {
	indicatorCalculationApplication *application.IndicatorCalculationApplication
	kCandleRepository               *kcandle.MockKCandleRepository
	kCandleSummaryDayRepository     *kcandle.MockKCandleSummaryDayRepository
	indicatorScriptProxy            *mocks.MockIIndicatorScriptProxy
}

const (
	indicatorViewerID         = uint(1)
	indicatorStrategyScriptID = uint(9)
)

// newIndicatorUnderTest wires the real domain service and models, mocking only storage and script
// execution.
func newIndicatorUnderTest(t *testing.T) indicatorUnderTest {
	controller := gomock.NewController(t)
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	kCandleSummaryDayRepository := kcandle.NewMockKCandleSummaryDayRepository(controller)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(controller)
	tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).AnyTimes()
	indicatorScriptProxy := mocks.NewMockIIndicatorScriptProxy(controller)
	clockProxy := mocks.NewMockIClockProxy(controller)
	clockProxy.EXPECT().Now().Return(indicatorNow).AnyTimes()

	// The identifier resolves to the caller's own script; resolution rules are covered in their own
	// tests.
	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(controller)
	strategyScriptRepository.EXPECT().FindOne(gomock.Any(), indicatorStrategyScriptID).
		Return(strategyscript.StrategyScript{
			ID: indicatorStrategyScriptID, OwnerID: indicatorViewerID, Script: "the script",
		}, nil).AnyTimes()
	strategyScriptRepository.EXPECT().FindOne(gomock.Any(), indicatorChartScriptID).
		Return(strategyscript.StrategyScript{
			ID: indicatorChartScriptID, OwnerID: indicatorViewerID, Script: "the script", Usage: "chart",
		}, nil).AnyTimes()
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(controller)
	publishedStrategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).AnyTimes()

	return indicatorUnderTest{
		indicatorCalculationApplication: application.NewIndicatorCalculationApplication(
			strategyscript.NewStrategyScriptService(strategyScriptRepository, publishedStrategyScriptRepository),
			service.NewIndicatorCalculationService(
				kCandleRepository, kCandleSummaryDayRepository, tradingSymbolRepository, indicatorScriptProxy, clockProxy,
				market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
				queryMaxResults, nil),
			// Nothing here calculates over contract bars; that use case has its own tests.
			nil),
		kCandleRepository:           kCandleRepository,
		kCandleSummaryDayRepository: kCandleSummaryDayRepository,
		indicatorScriptProxy:        indicatorScriptProxy,
	}
}

// indicatorRequest asks about a stretch of that many one-minute slots; BTCUSDT trades round the
// clock, so every minute is market.
func indicatorRequest(candleCount int) dto.IndicatorCalculationRequestDto {
	return dto.IndicatorCalculationRequestDto{
		Symbol:    "BTCUSDT",
		StartTime: indicatorNow.Add(-time.Duration(candleCount) * time.Minute),
	}
}

func TestIndicatorCalculationApplication(t *testing.T) {
	t.Run("hands back the indicator values and the candles used", func(t *testing.T) {
		fixture := newIndicatorUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindLatestBefore(gomock.Any(), "BTCUSDT", indicatorCutoff, 3).
			Return([]kcandle.KCandle{kCandleAt(at(9, 10), "100"), kCandleAt(at(9, 5), "100"), kCandleAt(at(9, 0), "100")}, nil)
		fixture.indicatorScriptProxy.EXPECT().
			Execute(gomock.Any(), "the script", gomock.Any(), gomock.Any(), gomock.Any()).
			Return(map[string]vo.IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil)

		resultDto, err := fixture.indicatorCalculationApplication.CalculateIndicator(t.Context(), indicatorViewerID, namingStrategyScript(t, indicatorStrategyScriptID), indicatorRequest(2))

		assert.NoError(t, err)
		assert.Equal(t, "BTCUSDT", resultDto.Symbol)
		assert.Equal(t, 2, resultDto.UsedCandleCount)
		assert.Equal(t, []float64{110}, resultDto.Values["ma"].Numbers)
		assert.Equal(t, "1m", resultDto.Interval)
		assert.Equal(t, []time.Time{at(9, 5), at(9, 10)}, resultDto.OpenTimes)
	})

	t.Run("reads at the coarseness asked for, up to the stretch that has finished", func(t *testing.T) {
		// Two hourly buckets, stopping at 09:00 because that hour has not finished at 09:15.
		fixture := newIndicatorUnderTest(t)
		holdingKCandles(fixture.kCandleRepository, fixture.kCandleSummaryDayRepository, "BTCUSDT", []kcandle.KCandle{
			kCandleAt(at(9, 10), "100"), kCandleAt(at(8, 5), "100"), kCandleAt(at(8, 0), "100"),
			kCandleAt(at(7, 0), "100"), kCandleAt(at(6, 0), "100"),
		})
		fixture.indicatorScriptProxy.EXPECT().
			Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(map[string]vo.IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil)

		requestDto := indicatorRequest(2)
		requestDto.AggregationInterval = "1h"
		// Two hours of market is two hourly slots.
		requestDto.StartTime = indicatorNow.Add(-2 * time.Hour)

		resultDto, err := fixture.indicatorCalculationApplication.CalculateIndicator(t.Context(), indicatorViewerID, namingStrategyScript(t, indicatorStrategyScriptID), requestDto)

		assert.NoError(t, err)
		assert.Equal(t, "1h", resultDto.Interval)
		assert.Equal(t, 2, resultDto.UsedCandleCount)
		assert.Equal(t, []time.Time{at(7, 0), at(8, 0)}, resultDto.OpenTimes,
			"兩根一小時的彙總 K 線，起始時間是那兩格的起點")
	})

	t.Run("refuses a request whose stretch of market has no length", func(t *testing.T) {
		fixture := newIndicatorUnderTest(t)

		_, err := fixture.indicatorCalculationApplication.CalculateIndicator(t.Context(), indicatorViewerID, namingStrategyScript(t, indicatorStrategyScriptID), indicatorRequest(0))

		assert.ErrorIs(t, err, domains.ErrIndicatorCalculationValidation)
		assert.Contains(t, err.Error(), "起點必須早於終點")
	})

	t.Run("answers over a short stretch instead of refusing it", func(t *testing.T) {
		// Three buckets asked, one stored: the line comes back shorter and the pair of counts says
		// so.
		fixture := newIndicatorUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindLatestBefore(gomock.Any(), "BTCUSDT", indicatorCutoff, 4).
			Return([]kcandle.KCandle{kCandleAt(at(9, 0), "100")}, nil)
		fixture.indicatorScriptProxy.EXPECT().
			Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(map[string]vo.IndicatorValueVo{}, nil)

		resultDto, err := fixture.indicatorCalculationApplication.CalculateIndicator(
			t.Context(), indicatorViewerID, namingStrategyScript(t, indicatorStrategyScriptID), indicatorRequest(3))

		require.NoError(t, err)
		assert.Equal(t, 3, resultDto.RequiredCandleCount)
		assert.Equal(t, 1, resultDto.UsedCandleCount)
	})

	t.Run("refuses a stretch too thin to yield one value", func(t *testing.T) {
		fixture := newIndicatorUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindLatestBefore(gomock.Any(), "BTCUSDT", indicatorCutoff, 4).
			Return(nil, nil)

		_, err := fixture.indicatorCalculationApplication.CalculateIndicator(
			t.Context(), indicatorViewerID, namingStrategyScript(t, indicatorStrategyScriptID), indicatorRequest(3))

		assert.ErrorIs(t, err, domains.ErrIndicatorCalculationCandleCoverageTooThin)
		availableCandleCount, minimumCandleCount, isTooThin :=
			domains.CandleCoverageShortfall(err)
		require.True(t, isTooThin)
		assert.Equal(t, 0, availableCandleCount)
		assert.Equal(t, 1, minimumCandleCount)
	})

	t.Run("passes a script failure through untouched", func(t *testing.T) {
		fixture := newIndicatorUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindLatestBefore(gomock.Any(), "BTCUSDT", indicatorCutoff, 2).
			Return([]kcandle.KCandle{kCandleAt(at(9, 5), "100"), kCandleAt(at(9, 0), "100")}, nil)
		fixture.indicatorScriptProxy.EXPECT().
			Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(nil, fmt.Errorf("%w: 算式無法解讀", strategyscript.ErrIndicatorScriptFailed))

		resultDto, err := fixture.indicatorCalculationApplication.CalculateIndicator(t.Context(), indicatorViewerID, namingStrategyScript(t, indicatorStrategyScriptID), indicatorRequest(1))

		assert.ErrorIs(t, err, strategyscript.ErrIndicatorScriptFailed)
		assert.Contains(t, err.Error(), "算式無法解讀")
		assert.Empty(t, resultDto.Values)
	})
}

// holdingKCandles answers every read of the symbol's spot candles, by count or by range, from these stored minutes, with no day summarized yet.
func holdingKCandles(
	kCandleRepository *kcandle.MockKCandleRepository,
	summaryDayRepository *kcandle.MockKCandleSummaryDayRepository,
	symbol string,
	kCandles []kcandle.KCandle,
) {
	kCandleRepository.EXPECT().FindLatestBefore(gomock.Any(), symbol, gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ string, cutoffTime time.Time, limit int) ([]kcandle.KCandle, error) {
			newestFirst := []kcandle.KCandle{}
			for _, kCandle := range kCandles {
				if kCandle.OpenTime.Before(cutoffTime) {
					newestFirst = append(newestFirst, kCandle)
				}
			}
			slices.SortFunc(newestFirst, func(former, latter kcandle.KCandle) int {
				return latter.OpenTime.Compare(former.OpenTime)
			})
			return newestFirst[:min(limit, len(newestFirst))], nil
		}).AnyTimes()
	kCandleRepository.EXPECT().FindInRange(gomock.Any(), querying(symbol), gomock.Any()).
		DoAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, limit int) ([]kcandle.KCandle, error) {
			earliestFirst := []kcandle.KCandle{}
			for _, kCandle := range kCandles {
				if !kCandle.OpenTime.Before(query.StartTime()) && !kCandle.OpenTime.After(query.EndTime()) {
					earliestFirst = append(earliestFirst, kCandle)
				}
			}
			slices.SortFunc(earliestFirst, func(former, latter kcandle.KCandle) int {
				return former.OpenTime.Compare(latter.OpenTime)
			})
			return earliestFirst[:min(limit, len(earliestFirst))], nil
		}).AnyTimes()
	summaryDayRepository.EXPECT().FindDaysInRange(gomock.Any(), symbol, gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, nil).AnyTimes()
	summaryDayRepository.EXPECT().SaveSummarized(gomock.Any(), gomock.Any()).Return(true, nil).AnyTimes()
}

// indicatorChartScriptID names the viewer's script used for the chart.
const indicatorChartScriptID = uint(78)

// A one-off calculation is how an author tries a script, so it never asks what the script is used for.
func TestIndicatorCalculationApplicationComputesEitherUsage(t *testing.T) {
	for _, strategyScriptID := range []uint{indicatorStrategyScriptID, indicatorChartScriptID} {
		fixture := newIndicatorUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			FindLatestBefore(gomock.Any(), "BTCUSDT", indicatorCutoff, 3).
			Return([]kcandle.KCandle{kCandleAt(at(9, 10), "100"), kCandleAt(at(9, 5), "100"), kCandleAt(at(9, 0), "100")}, nil)
		fixture.indicatorScriptProxy.EXPECT().
			Execute(gomock.Any(), "the script", gomock.Any(), gomock.Any(), gomock.Any()).
			Return(map[string]vo.IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil)

		resultDto, err := fixture.indicatorCalculationApplication.CalculateIndicator(
			t.Context(), indicatorViewerID, namingStrategyScript(t, strategyScriptID), indicatorRequest(2))

		require.NoError(t, err, strategyScriptID)
		assert.Equal(t, []float64{110}, resultDto.Values["ma"].Numbers)
	}
}

func TestRunningAnAlgorithmNobodySavedNeverTouchesTheStrategyScriptStore(t *testing.T) {
	// An unsaved algorithm goes through no gate; nothing is stubbed on either store to prove it.
	fixture := newIndicatorUnderTest(t)
	fixture.kCandleRepository.EXPECT().
		FindLatestBefore(gomock.Any(), "BTCUSDT", gomock.Any(), gomock.Any()).
		Return([]kcandle.KCandle{kCandleAt(at(9, 10), "100"), kCandleAt(at(9, 5), "100")}, nil)
	fixture.indicatorScriptProxy.EXPECT().
		Execute(gomock.Any(), "剛剛寫的那一段", gomock.Any(), gomock.Any(), gomock.Any()).
		Return(map[string]vo.IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil)

	_, err := fixture.indicatorCalculationApplication.CalculateIndicator(
		t.Context(), indicatorViewerID, carrying(t, "剛剛寫的那一段"), indicatorRequest(1))

	require.NoError(t, err)
}
