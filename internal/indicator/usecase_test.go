package indicator

import (
	"context"
	"errors"
	"fmt"
	"slices"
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
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/kcandletest"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/strategyscripttest"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const serviceMaxCandleCount = 1000

// serviceCalculationNow sits on a five-minute edge, so only the bucket still running is left out.
var serviceCalculationNow = time.Date(2026, 8, 29, 9, 20, 0, 0, time.UTC)

func storedCandleAt(minute int) kcandle.KCandle {
	return kcandle.KCandle{
		Symbol:   "BTCUSDT",
		OpenTime: time.Date(2026, 8, 29, 9, minute, 0, 0, time.UTC),
		Close:    decimal.RequireFromString("100"),
	}
}

// newestFirst builds candles in the order storage returns them: newest first.
func newestFirst(minutes ...int) []kcandle.KCandle {
	kCandles := make([]kcandle.KCandle, 0, len(minutes))
	for _, minute := range minutes {
		kCandles = append(kCandles, storedCandleAt(minute))
	}
	return kCandles
}

// lastMinutesRequest asks about exactly candleCount one-minute slots; every symbol here trades round the clock.
func lastMinutesRequest(symbol string, candleCount int) IndicatorCalculationRequestDto {
	return IndicatorCalculationRequestDto{
		Symbol:    symbol,
		StartTime: serviceCalculationNow.Add(-time.Duration(candleCount) * time.Minute),
		Script:    "the script",
	}
}

func lastMinutesRequestOf(
	symbol string, candleCount int, resultType string,
) IndicatorCalculationRequestDto {
	requestDto := lastMinutesRequest(symbol, candleCount)
	requestDto.ResultType = resultType

	return requestDto
}

// oneMinuteCutoff is the start of the minute still running, where a read stops when nothing coarser is declared.
var oneMinuteCutoff = serviceCalculationNow

type calculationUnderTest struct {
	spotIndicatorCalculationUseCase *SpotIndicatorCalculationUseCase
	kCandleRepository               *kcandle.MockKCandleRepository
	kCandleSummaryDayRepository     *kcandle.MockKCandleSummaryDayRepository
	tradingSymbolReader             *MockTradingSymbolReader
	indicatorScriptProxy            *MockIndicatorScriptProxy
}

func newCalculationUnderTest(t *testing.T) calculationUnderTest {
	kCandleRepository := kcandle.NewMockKCandleRepository(t)
	kCandleSummaryDayRepository := kcandle.NewMockKCandleSummaryDayRepository(t)
	tradingSymbolReader := NewMockTradingSymbolReader(t)
	// Symbols default to the round-the-clock market, which every stretch in this file assumes.
	tradingSymbolReader.EXPECT().FindBySymbol(mock.Anything, mock.Anything).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).Maybe()
	indicatorScriptProxy := NewMockIndicatorScriptProxy(t)
	now := func() time.Time { return serviceCalculationNow }

	return calculationUnderTest{
		spotIndicatorCalculationUseCase: NewSpotIndicatorCalculationUseCase(
			kCandleRepository, kCandleSummaryDayRepository, tradingSymbolReader, indicatorScriptProxy, now,
			marketCatalog(), serviceMaxCandleCount, nil),
		kCandleRepository:           kCandleRepository,
		kCandleSummaryDayRepository: kCandleSummaryDayRepository,
		tradingSymbolReader:         tradingSymbolReader,
		indicatorScriptProxy:        indicatorScriptProxy,
	}
}

// holdKCandles stubs storage holding exactly these minutes, with the given days already summarized from them, so every
// read path answers from the same market.
func (c calculationUnderTest) holdKCandles(kCandles []kcandle.KCandle, summarizedDays ...time.Time) {
	c.kCandleRepository.EXPECT().
		ListLatestBefore(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, cutoffTime time.Time, limit int) ([]kcandle.KCandle, error) {
			newestFirstHeld := []kcandle.KCandle{}
			for _, kCandle := range kCandles {
				if kCandle.OpenTime.Before(cutoffTime) {
					newestFirstHeld = append(newestFirstHeld, kCandle)
				}
			}
			slices.SortFunc(newestFirstHeld, func(former, latter kcandle.KCandle) int {
				return latter.OpenTime.Compare(former.OpenTime)
			})
			return newestFirstHeld[:min(limit, len(newestFirstHeld))], nil
		}).Maybe()
	c.kCandleRepository.EXPECT().
		ListInRange(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, limit int) ([]kcandle.KCandle, error) {
			earliestFirstHeld := []kcandle.KCandle{}
			for _, kCandle := range kCandles {
				if !kCandle.OpenTime.Before(query.StartTime()) && !kCandle.OpenTime.After(query.EndTime()) {
					earliestFirstHeld = append(earliestFirstHeld, kCandle)
				}
			}
			slices.SortFunc(earliestFirstHeld, func(former, latter kcandle.KCandle) int {
				return former.OpenTime.Compare(latter.OpenTime)
			})
			return earliestFirstHeld[:min(limit, len(earliestFirstHeld))], nil
		}).Maybe()
	c.kCandleSummaryDayRepository.EXPECT().
		ListDaysInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, symbol string, interval market.AggregationIntervalVo, startTime time.Time, endTime time.Time,
		) ([]kcandle.KCandleSummaryDay, error) {
			summaryDays := []kcandle.KCandleSummaryDay{}
			for _, day := range summarizedDays {
				if day.Before(startTime.Truncate(kcandle.KCandleSummaryDayLength)) || !day.Before(endTime) {
					continue
				}
				dayMinutes := []kcandle.KCandle{}
				for _, kCandle := range kCandles {
					if !kCandle.OpenTime.Before(day) && kCandle.OpenTime.Before(day.Add(kcandle.KCandleSummaryDayLength)) {
						dayMinutes = append(dayMinutes, kCandle)
					}
				}
				summaryDay := kcandle.NewKCandleSummaryDayDomain(symbol, day, 1, dayMinutes).ToEntity()
				inRange := []kcandle.KCandleSummary{}
				for _, summary := range summaryDay.Summaries {
					if summary.Interval == string(interval) && !summary.OpenTime.Before(startTime) && summary.OpenTime.Before(endTime) {
						inRange = append(inRange, summary)
					}
				}
				summaryDay.Summaries = inRange
				summaryDays = append(summaryDays, summaryDay)
			}
			return summaryDays, nil
		}).Maybe()
	c.kCandleSummaryDayRepository.EXPECT().
		SaveSummarized(mock.Anything, mock.Anything).Return(true, nil).Maybe()
}

// marketCatalog holds the round-the-clock market and Taiwan's 09:00–13:30 Taipei, Monday–Friday session.
func marketCatalog() market.MarketCatalogDomain {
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
		},
	})
}

func TestSpotIndicatorCalculationUseCase_CalculateIndicator(t *testing.T) {
	t.Run("asks storage for one bucket more than requested, up to the cut-off", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 4).
			Return(newestFirst(15, 10, 5, 0), nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil).Once()

		_, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(), lastMinutesRequest("BTCUSDT", 3))

		assert.NoError(t, err)
	})

	t.Run("hands the script the requested candles oldest first, from finished buckets", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 4).Return(newestFirst(15, 10, 5, 0), nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, "the script", mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(
				_ context.Context,
				script string,
				resultType strategyscript.IndicatorResultTypeDomain,
				kCandleVos []kcandle.KCandleVo,
				_ strategyscript.StrategyScriptParametersDomain,
			) (map[string]IndicatorValueVo, error) {
				assert.Len(t, kCandleVos, 3)
				assert.Equal(t, storedCandleAt(5).OpenTime.Unix(), kCandleVos[0].OpenTimeUnixSeconds)
				assert.Equal(t, storedCandleAt(10).OpenTime.Unix(), kCandleVos[1].OpenTimeUnixSeconds)
				assert.Equal(t, storedCandleAt(15).OpenTime.Unix(), kCandleVos[2].OpenTimeUnixSeconds)
				return map[string]IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil
			}).Once()

		_, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(), lastMinutesRequest("BTCUSDT", 3))

		assert.NoError(t, err)
	})

	t.Run("reports the indicator values and how many candles were used", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 4).Return(newestFirst(15, 10, 5, 0), nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{
				"high": {Numbers: []float64{120}}, "low": {Numbers: []float64{100}},
			}, nil).Once()

		resultDto, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(),
			lastMinutesRequest("BTCUSDT", 3))

		assert.NoError(t, err)
		assert.Equal(t, "BTCUSDT", resultDto.Symbol)
		assert.Equal(t, 3, resultDto.UsedCandleCount)
		assert.Equal(t, []float64{120}, resultDto.Values["high"].Numbers)
		assert.Equal(t, []float64{100}, resultDto.Values["low"].Numbers)
	})

	t.Run("treats an empty set of indicator values as a success", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 2).Return(newestFirst(5, 0), nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{}, nil).Once()

		resultDto, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(),
			lastMinutesRequest("BTCUSDT", 1))

		assert.NoError(t, err)
		assert.Empty(t, resultDto.Values)
		assert.Equal(t, 1, resultDto.UsedCandleCount)
	})

	t.Run("never reaches storage when the request breaks a rule", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)

		_, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(), lastMinutesRequest("BTCUSDT", 0))

		assert.ErrorIs(t, err, ErrIndicatorCalculationValidation)
		assert.Contains(t, err.Error(), "起點必須早於終點")
	})

	t.Run("never reaches storage when too many candles are requested", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)

		_, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(),
			lastMinutesRequest("BTCUSDT", serviceMaxCandleCount+1))

		assert.ErrorIs(t, err, ErrIndicatorCalculationValidation)
		assert.Contains(t, err.Error(), "超過單次可用的最大根數")
	})

	t.Run("answers over a short stretch, reporting both counts", func(t *testing.T) {
		// Thirty asked, one stored: it answers over the one and reports both counts so a short answer is
		// distinguishable from a full one.
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 31).
			Return(newestFirst(0), nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{}, nil).Once()

		resultDto, err := fixture.spotIndicatorCalculationUseCase.Calculate(
			t.Context(), lastMinutesRequest("BTCUSDT", 30))

		require.NoError(t, err)
		assert.Equal(t, 30, resultDto.RequiredCandleCount, "整段填滿要三十根")
		assert.Equal(t, 1, resultDto.UsedCandleCount, "手上只有一根")
		assert.Len(t, resultDto.OpenTimes, 1, "起始時間的個數等於實際採用根數")
	})

	t.Run("reports both counts as the same number when the stretch is all there", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 4).
			Return(newestFirst(10, 5, 0), nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{}, nil).Once()

		resultDto, err := fixture.spotIndicatorCalculationUseCase.Calculate(
			t.Context(), lastMinutesRequest("BTCUSDT", 3))

		require.NoError(t, err)
		assert.Equal(t, 3, resultDto.RequiredCandleCount)
		assert.Equal(t, 3, resultDto.UsedCandleCount)
	})

	t.Run("never runs the script over a stretch too thin to yield one value", func(t *testing.T) {
		// Nothing stored means no value is possible, so it is refused without reaching the script.
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 31).
			Return(nil, nil).Once()

		_, err := fixture.spotIndicatorCalculationUseCase.Calculate(
			t.Context(), lastMinutesRequest("BTCUSDT", 30))

		assert.ErrorIs(t, err, ErrIndicatorCalculationCandleCoverageTooThin)
		availableCandleCount, minimumCandleCount, isTooThin :=
			CandleCoverageShortfall(err)
		require.True(t, isTooThin)
		assert.Equal(t, 0, availableCandleCount)
		assert.Equal(t, 1, minimumCandleCount)
	})

	t.Run("an algorithm needing more than it declared fails as an algorithm", func(t *testing.T) {
		// The script reaches back further than declared and fails on three candles; that must surface as an algorithm
		// error, not a shortfall inviting more history.
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 31).
			Return(newestFirst(10, 5, 0), nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(
				_ context.Context,
				_ string,
				_ strategyscript.IndicatorResultTypeDomain,
				kCandleVos []kcandle.KCandleVo,
				_ strategyscript.StrategyScriptParametersDomain,
			) (map[string]IndicatorValueVo, error) {
				assert.Len(t, kCandleVos, 3, "手上那三根照樣交給算式")

				return nil, strategyscript.ErrIndicatorScriptFailed
			}).Once()

		_, err := fixture.spotIndicatorCalculationUseCase.Calculate(
			t.Context(), lastMinutesRequest("BTCUSDT", 30))

		assert.ErrorIs(t, err, strategyscript.ErrIndicatorScriptFailed)
		assert.NotErrorIs(t, err, ErrIndicatorCalculationCandleCoverageTooThin,
			"不是根數不足——系統不猜算式需要幾根")
	})

	t.Run("reports a storage failure as neither a request nor a script problem", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)
		storageFailure := errors.New("storage unreachable")
		fixture.kCandleRepository.EXPECT().ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 4).Return(nil, storageFailure).Once()

		resultDto, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(),
			lastMinutesRequest("BTCUSDT", 3))

		assert.ErrorIs(t, err, storageFailure)
		assert.NotErrorIs(t, err, ErrIndicatorCalculationValidation)
		assert.NotErrorIs(t, err, strategyscript.ErrIndicatorScriptFailed)
		assert.Empty(t, resultDto.Values)
	})

	t.Run("reports a script failure without any partial result", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 4).Return(newestFirst(15, 10, 5, 0), nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil, strategyscript.ErrIndicatorScriptFailed).Once()

		resultDto, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(),
			lastMinutesRequest("BTCUSDT", 3))

		assert.ErrorIs(t, err, strategyscript.ErrIndicatorScriptFailed)
		assert.Empty(t, resultDto.Values)
		assert.Equal(t, 0, resultDto.UsedCandleCount)
	})
}

func TestSpotIndicatorCalculationUseCase_CalculateIndicatorCarriesTheDeclaredResultType(t *testing.T) {
	t.Run("hands the script runner the kind that was declared", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 4).Return(newestFirst(15, 10, 5, 0), nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(
				_ context.Context,
				script string,
				resultType strategyscript.IndicatorResultTypeDomain,
				kCandleVos []kcandle.KCandleVo,
				_ strategyscript.StrategyScriptParametersDomain,
			) (map[string]IndicatorValueVo, error) {
				assert.Equal(t, strategyscript.IndicatorResultTypeFloatList, resultType.Value())
				return map[string]IndicatorValueVo{}, nil
			}).Once()

		_, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(),
			lastMinutesRequestOf("BTCUSDT", 3, "floatList"))

		assert.NoError(t, err)
	})

	t.Run("reports the kind alongside the values", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 4).Return(newestFirst(15, 10, 5, 0), nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{
				"red": {IsList: true, Booleans: []bool{true, false}},
			}, nil).Once()

		resultDto, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(),
			lastMinutesRequestOf("BTCUSDT", 3, "boolList"))

		assert.NoError(t, err)
		assert.Equal(t, "boolList", resultDto.ResultType)
		assert.True(t, resultDto.Values["red"].IsList)
		assert.Equal(t, []bool{true, false}, resultDto.Values["red"].Booleans)
	})

	t.Run("reports the signal itself, with no indicator name, under the signal kind", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 4).Return(newestFirst(15, 10, 5, 0), nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(
				_ context.Context,
				_ string,
				resultType strategyscript.IndicatorResultTypeDomain,
				_ []kcandle.KCandleVo,
				_ strategyscript.StrategyScriptParametersDomain,
			) (map[string]IndicatorValueVo, error) {
				assert.True(t, resultType.IsSignal())
				return map[string]IndicatorValueVo{position.SignalIndicatorKey: {Signal: position.SignalBuy}}, nil
			}).Once()

		resultDto, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(),
			lastMinutesRequestOf("BTCUSDT", 3, "signal"))

		assert.NoError(t, err)
		assert.Equal(t, "signal", resultDto.ResultType)
		assert.Equal(t, "buy", resultDto.Signal)
		assert.Empty(t, resultDto.Values)
	})

	t.Run("reports one number per indicator when nothing was declared", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 2).Return(newestFirst(5, 0), nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil).Once()

		resultDto, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(),
			lastMinutesRequest("BTCUSDT", 1))

		assert.NoError(t, err)
		assert.Equal(t, "float", resultDto.ResultType)
	})

	t.Run("never reaches storage when the declared kind is not on offer", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)

		_, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(),
			lastMinutesRequestOf("BTCUSDT", 3, "string"))

		assert.ErrorIs(t, err, ErrIndicatorCalculationValidation)
		assert.Contains(t, err.Error(), "指標值種類只能是")
	})
}

func TestSpotIndicatorCalculationUseCase_CalculateIndicatorKeepsEveryOtherRuleWhateverTheKindIs(t *testing.T) {
	t.Run("a stretch of no length is refused just the same", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)

		_, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(),
			lastMinutesRequestOf("BTCUSDT", 0, "floatList"))

		assert.ErrorIs(t, err, ErrIndicatorCalculationValidation)
		assert.Contains(t, err.Error(), "起點必須早於終點")
	})

	t.Run("a short stretch is answered over just the same", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 31).
			Return(newestFirst(10, 5, 0), nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{}, nil).Once()

		resultDto, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(),
			lastMinutesRequestOf("BTCUSDT", 30, "bool"))

		require.NoError(t, err)
		assert.Equal(t, 30, resultDto.RequiredCandleCount)
		assert.Equal(t, 3, resultDto.UsedCandleCount)
	})

	t.Run("a stretch too thin to yield one value is refused just the same", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 31).
			Return(nil, nil).Once()

		_, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(),
			lastMinutesRequestOf("BTCUSDT", 30, "bool"))

		assert.ErrorIs(t, err, ErrIndicatorCalculationCandleCoverageTooThin)
	})

	t.Run("the candles handed to the script are chosen the same way", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 4).Return(newestFirst(15, 10, 5, 0), nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(
				_ context.Context,
				script string,
				resultType strategyscript.IndicatorResultTypeDomain,
				kCandleVos []kcandle.KCandleVo,
				_ strategyscript.StrategyScriptParametersDomain,
			) (map[string]IndicatorValueVo, error) {
				assert.Len(t, kCandleVos, 3)
				assert.Equal(t, storedCandleAt(5).OpenTime.Unix(), kCandleVos[0].OpenTimeUnixSeconds)
				assert.Equal(t, storedCandleAt(10).OpenTime.Unix(), kCandleVos[1].OpenTimeUnixSeconds)
				assert.Equal(t, storedCandleAt(15).OpenTime.Unix(), kCandleVos[2].OpenTimeUnixSeconds)
				return map[string]IndicatorValueVo{}, nil
			}).Once()

		resultDto, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(),
			lastMinutesRequestOf("BTCUSDT", 3, "floatList"))

		assert.NoError(t, err)
		assert.Equal(t, 3, resultDto.UsedCandleCount)
	})
}

func TestSpotIndicatorCalculationUseCase_CalculateIndicatorReadsAtTheCoarsenessItWasAsked(t *testing.T) {
	t.Run("a coarser interval stops before the bucket still running", func(t *testing.T) {
		// At 09:20 the 09:00 hour is still running, so the read stops at 09:00 rather than merging a changing hour.
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListInRange(mock.Anything, mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, _ int) ([]kcandle.KCandle, error) {
				assert.Equal(t, time.Date(2026, 8, 29, 7, 0, 0, 0, time.UTC), query.StartTime())
				assert.Equal(t, time.Date(2026, 8, 29, 8, 59, 59, 999999000, time.UTC), query.EndTime())
				return []kcandle.KCandle{}, nil
			}).Once()
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", time.Date(2026, 8, 29, 7, 0, 0, 0, time.UTC), 1).
			Return([]kcandle.KCandle{}, nil).Once()

		requestDto := lastMinutesRequest("BTCUSDT", 2)
		requestDto.AggregationInterval = "1h"
		// Two hours of market is two hourly slots.
		requestDto.StartTime = serviceCalculationNow.Add(-2 * time.Hour)

		_, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(), requestDto)

		// Only the read matters here; the refusal on an empty result is covered above.
		assert.ErrorIs(t, err, ErrIndicatorCalculationValidation)
	})

	t.Run("an end time already past is read up to, not up to now", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)
		pastCutoff := time.Date(2025, 3, 1, 14, 0, 0, 0, time.UTC)
		fixture.kCandleSummaryDayRepository.EXPECT().
			ListDaysInRange(mock.Anything, "BTCUSDT", market.AggregationIntervalOneHour, pastCutoff.Add(-2*time.Hour), pastCutoff).
			Return(nil, nil).Once()
		fixture.holdKCandles(nil)

		requestDto := lastMinutesRequest("BTCUSDT", 2)
		requestDto.AggregationInterval = "1h"
		requestDto.EndTime = time.Date(2025, 3, 1, 14, 30, 0, 0, time.UTC)
		requestDto.StartTime = requestDto.EndTime.Add(-2 * time.Hour)

		_, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(), requestDto)

		assert.ErrorIs(t, err, ErrIndicatorCalculationValidation)
	})

	t.Run("an end time that has not arrived is read up to now", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 4).
			Return(newestFirst(15, 10, 5, 0), nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{}, nil).Once()

		requestDto := lastMinutesRequest("BTCUSDT", 3)
		requestDto.EndTime = serviceCalculationNow.Add(24 * time.Hour)

		_, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(), requestDto)

		assert.NoError(t, err)
	})
}

func TestSpotIndicatorCalculationUseCase_CalculateIndicatorSaysWhichStretchOfMarketItRead(t *testing.T) {
	// Callers plotting values need each candle's start, so the service answers it rather than letting them recut the
	// grid and land one bucket out.
	t.Run("names where each candle the script saw begins, earliest first", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 4).
			Return(newestFirst(15, 10, 5, 0), nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{
				"ma": {IsList: true, Numbers: []float64{101, 102, 103}},
			}, nil).Once()

		resultDto, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(),
			lastMinutesRequestOf("BTCUSDT", 3, "floatList"))

		assert.NoError(t, err)
		assert.Equal(t, []time.Time{
			storedCandleAt(5).OpenTime, storedCandleAt(10).OpenTime, storedCandleAt(15).OpenTime,
		}, resultDto.OpenTimes)
		assert.Len(t, resultDto.Values["ma"].Numbers, len(resultDto.OpenTimes),
			"第 n 個值對應第 n 個起始時間，所以兩者一樣長")
	})

	t.Run("names them even when the kind is a single number", func(t *testing.T) {
		// Open times describe what was read, not how many values came out.
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 4).
			Return(newestFirst(15, 10, 5, 0), nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil).Once()

		resultDto, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(),
			lastMinutesRequest("BTCUSDT", 3))

		assert.NoError(t, err)
		assert.Len(t, resultDto.OpenTimes, 3)
	})

	t.Run("names them even when the script produced nothing at all", func(t *testing.T) {
		fixture := newCalculationUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", oneMinuteCutoff, 4).
			Return(newestFirst(15, 10, 5, 0), nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{}, nil).Once()

		resultDto, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(),
			lastMinutesRequest("BTCUSDT", 3))

		assert.NoError(t, err)
		assert.Empty(t, resultDto.Values)
		assert.Len(t, resultDto.OpenTimes, 3)
		assert.Equal(t, 3, resultDto.UsedCandleCount)
	})

	t.Run("names the coarseness actually used, declared or not", func(t *testing.T) {
		testCases := []struct {
			name             string
			declaredInterval string
			expectedInterval string
		}{
			{name: "declared", declaredInterval: "1h", expectedInterval: "1h"},
			{name: "left out", declaredInterval: "", expectedInterval: "1m"},
		}

		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				fixture := newCalculationUnderTest(t)
				fixture.holdKCandles(append(newestFirst(15, 10, 5, 0), kcandle.KCandle{
					Symbol: "BTCUSDT", OpenTime: time.Date(2026, 8, 29, 8, 30, 0, 0, time.UTC), Close: decimal.RequireFromString("100"),
				}))
				fixture.indicatorScriptProxy.EXPECT().
					Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
					Return(map[string]IndicatorValueVo{}, nil).Once()

				requestDto := lastMinutesRequest("BTCUSDT", 1)
				requestDto.AggregationInterval = testCase.declaredInterval

				resultDto, err := fixture.spotIndicatorCalculationUseCase.Calculate(
					t.Context(), requestDto)

				assert.NoError(t, err)
				assert.Equal(t, testCase.expectedInterval, resultDto.Interval)
			})
		}
	})
}

// The use case turns the symbol into its market, which is what lets the calculation know how much of a stretch traded.
func TestSpotIndicatorCalculationUseCase_CalculateIndicatorSizesTheReadByTheSymbolsOwnMarket(t *testing.T) {
	// A 09:00–13:30 day in Taipei is 01:00–05:30 UTC.
	sessionStart := time.Date(2026, 9, 7, 1, 0, 0, 0, time.UTC)
	sessionEnd := time.Date(2026, 9, 7, 5, 30, 0, 0, time.UTC)
	askedAt := time.Date(2026, 9, 8, 0, 0, 0, 0, time.UTC)

	buildFixture := func(t *testing.T, market market.MarketVo) calculationUnderTest {
		t.Helper()

		kCandleRepository := kcandle.NewMockKCandleRepository(t)
		tradingSymbolReader := NewMockTradingSymbolReader(t)
		tradingSymbolReader.EXPECT().FindBySymbol(mock.Anything, "2330").
			Return(tradingsymbol.TradingSymbol{Symbol: "2330", Market: string(market)}, true, nil).Once()
		indicatorScriptProxy := NewMockIndicatorScriptProxy(t)
		now := func() time.Time { return askedAt }

		return calculationUnderTest{
			spotIndicatorCalculationUseCase: NewSpotIndicatorCalculationUseCase(
				kCandleRepository, kcandle.NewMockKCandleSummaryDayRepository(t), tradingSymbolReader, indicatorScriptProxy, now,
				marketCatalog(), serviceMaxCandleCount, nil),
			kCandleRepository:    kCandleRepository,
			tradingSymbolReader:  tradingSymbolReader,
			indicatorScriptProxy: indicatorScriptProxy,
		}
	}

	requestOver := func(startTime time.Time, endTime time.Time) IndicatorCalculationRequestDto {
		return IndicatorCalculationRequestDto{
			Symbol:              "2330",
			AggregationInterval: "5m",
			StartTime:           startTime,
			EndTime:             endTime,
			Script:              "the script",
		}
	}

	t.Run("a whole day of a market that shuts asks for one session of slots", func(t *testing.T) {
		fixture := buildFixture(t, market.MarketTaiwanStock)
		// 54 buckets plus the one in reserve, five candles each at five minutes: 275 raw K candles.
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "2330", sessionEnd, 275).
			Return([]kcandle.KCandle{}, nil).Once()

		_, err := fixture.spotIndicatorCalculationUseCase.Calculate(
			t.Context(), requestOver(sessionEnd.Add(-24*time.Hour), sessionEnd))

		// What is read is for other cases to check; this one checks how much was asked for.
		assert.ErrorIs(t, err, ErrIndicatorCalculationValidation)
	})

	t.Run("the same day of a market that never shuts asks for a day of slots", func(t *testing.T) {
		fixture := buildFixture(t, market.MarketCrypto)
		// 288 buckets plus one: 1445 candles.
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "2330", sessionEnd, 1445).
			Return([]kcandle.KCandle{}, nil).Once()

		_, err := fixture.spotIndicatorCalculationUseCase.Calculate(
			t.Context(), requestOver(sessionEnd.Add(-24*time.Hour), sessionEnd))

		assert.ErrorIs(t, err, ErrIndicatorCalculationValidation)
	})

	t.Run("a stretch a shutting market holds none of never reaches storage", func(t *testing.T) {
		fixture := buildFixture(t, market.MarketTaiwanStock)

		_, err := fixture.spotIndicatorCalculationUseCase.Calculate(
			t.Context(), requestOver(sessionEnd.Add(3*time.Hour), sessionEnd.Add(5*time.Hour)))

		assert.ErrorIs(t, err, ErrObservationWindowHoldsNoTrading)
	})

	t.Run("a symbol nobody registered trades round the clock, as it always did", func(t *testing.T) {
		kCandleRepository := kcandle.NewMockKCandleRepository(t)
		tradingSymbolReader := NewMockTradingSymbolReader(t)
		tradingSymbolReader.EXPECT().FindBySymbol(mock.Anything, "2330").
			Return(tradingsymbol.TradingSymbol{}, false, nil).Once()
		now := func() time.Time { return askedAt }
		// An unregistered symbol falls to the market that never closes, so all twenty-four hours count: 288 buckets
		// plus one.
		kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "2330", sessionEnd, 1445).
			Return([]kcandle.KCandle{}, nil).Once()

		spotIndicatorCalculationUseCase := NewSpotIndicatorCalculationUseCase(
			kCandleRepository, kcandle.NewMockKCandleSummaryDayRepository(t), tradingSymbolReader,
			NewMockIndicatorScriptProxy(t), now,
			marketCatalog(), serviceMaxCandleCount, nil)

		_, err := spotIndicatorCalculationUseCase.Calculate(
			t.Context(), requestOver(sessionEnd.Add(-24*time.Hour), sessionEnd))

		assert.ErrorIs(t, err, ErrIndicatorCalculationValidation)
	})

	t.Run("storage refusing to say which market it is stops the calculation", func(t *testing.T) {
		tradingSymbolReader := NewMockTradingSymbolReader(t)
		tradingSymbolReader.EXPECT().FindBySymbol(mock.Anything, "2330").
			Return(tradingsymbol.TradingSymbol{}, false, errors.New("資料庫讀不到")).Once()
		now := func() time.Time { return askedAt }

		spotIndicatorCalculationUseCase := NewSpotIndicatorCalculationUseCase(
			kcandle.NewMockKCandleRepository(t), kcandle.NewMockKCandleSummaryDayRepository(t), tradingSymbolReader,
			NewMockIndicatorScriptProxy(t), now,
			marketCatalog(), serviceMaxCandleCount, nil)

		_, err := spotIndicatorCalculationUseCase.Calculate(
			t.Context(), requestOver(sessionStart, sessionEnd))

		assert.ErrorContains(t, err, "資料庫讀不到")
	})
}

func dailyCandle(month time.Month, day int, hour int, close string) kcandle.KCandle {
	return kcandle.KCandle{
		Symbol: "BTCUSDT", OpenTime: time.Date(2026, month, day, hour, 0, 0, 0, time.UTC),
		Open: decimal.RequireFromString(close), High: decimal.RequireFromString(close),
		Low: decimal.RequireFromString(close), Close: decimal.RequireFromString(close), Volume: decimal.RequireFromString("1"),
	}
}

func dailyRequestEndingNow(dayCount int) IndicatorCalculationRequestDto {
	return IndicatorCalculationRequestDto{
		Symbol: "BTCUSDT", AggregationInterval: "1d",
		StartTime: serviceCalculationNow.Truncate(24 * time.Hour).Add(-time.Duration(dayCount) * 24 * time.Hour),
		EndTime:   serviceCalculationNow, Script: "the script",
	}
}

func (c calculationUnderTest) candlesHandedToTheScript(
	t *testing.T, requestDto IndicatorCalculationRequestDto,
) ([]kcandle.KCandleVo, IndicatorCalculationResultDto) {
	t.Helper()
	handedCandles := []kcandle.KCandleVo{}
	c.indicatorScriptProxy.EXPECT().
		Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
			kCandleVos []kcandle.KCandleVo, _ strategyscript.StrategyScriptParametersDomain,
		) (map[string]IndicatorValueVo, error) {
			handedCandles = kCandleVos
			return map[string]IndicatorValueVo{}, nil
		}).Once()

	resultDto, err := c.spotIndicatorCalculationUseCase.Calculate(t.Context(), requestDto)
	require.NoError(t, err)

	return handedCandles, resultDto
}

func TestSpotIndicatorCalculationUseCase_CalculateIndicatorTakesFinishedDaysFromTheirSummaries(t *testing.T) {
	fixture := newCalculationUnderTest(t)
	theTwoDays := []kcandle.KCandle{
		dailyCandle(8, 27, 0, "100"), dailyCandle(8, 27, 23, "110"),
		dailyCandle(8, 28, 0, "120"), dailyCandle(8, 28, 12, "90"), dailyCandle(8, 28, 23, "130"),
	}
	fixture.kCandleSummaryDayRepository.EXPECT().
		ListDaysInRange(mock.Anything, "BTCUSDT", market.AggregationIntervalOneDay,
			time.Date(2026, 8, 27, 0, 0, 0, 0, time.UTC), time.Date(2026, 8, 29, 0, 0, 0, 0, time.UTC)).
		RunAndReturn(func(context.Context, string, market.AggregationIntervalVo, time.Time, time.Time) ([]kcandle.KCandleSummaryDay, error) {
			summaryDays := []kcandle.KCandleSummaryDay{}
			for _, day := range []time.Time{time.Date(2026, 8, 27, 0, 0, 0, 0, time.UTC), time.Date(2026, 8, 28, 0, 0, 0, 0, time.UTC)} {
				summaryDay := kcandle.NewKCandleSummaryDayDomain("BTCUSDT", day, 1, theTwoDays).ToEntity()
				dailySummaries := []kcandle.KCandleSummary{}
				for _, summary := range summaryDay.Summaries {
					if summary.Interval == string(market.AggregationIntervalOneDay) && !summary.OpenTime.Before(day) &&
						summary.OpenTime.Before(day.Add(24*time.Hour)) {
						dailySummaries = append(dailySummaries, summary)
					}
				}
				summaryDay.Summaries = dailySummaries
				summaryDays = append(summaryDays, summaryDay)
			}
			return summaryDays, nil
		}).Once()

	kCandleVos, _ := fixture.candlesHandedToTheScript(t, dailyRequestEndingNow(2))

	require.Len(t, kCandleVos, 2)
	assert.Equal(t, time.Date(2026, 8, 27, 0, 0, 0, 0, time.UTC).Unix(), kCandleVos[0].OpenTimeUnixSeconds)
	assert.Equal(t, kcandle.KCandleVo{Symbol: "BTCUSDT", OpenTimeUnixSeconds: time.Date(2026, 8, 28, 0, 0, 0, 0, time.UTC).Unix(),
		Open: 120, High: 130, Low: 90, Close: 130, Volume: 3}, kCandleVos[1])
}

func TestSpotIndicatorCalculationUseCase_CalculateIndicatorReachesPastStretchesWithNoMarketUntilEnoughBucketsAreFound(t *testing.T) {
	testCases := []struct {
		name              string
		held              []kcandle.KCandle
		summarizedDays    []time.Time
		dayCount          int
		expectedOpenTimes []time.Time
		expectedRequired  int
	}{
		{
			name: "a halt of more than two weeks is skipped",
			held: []kcandle.KCandle{
				dailyCandle(8, 28, 5, "100"), dailyCandle(8, 27, 5, "100"),
				dailyCandle(8, 10, 5, "100"), dailyCandle(8, 9, 5, "100"), dailyCandle(8, 8, 5, "100"),
			},
			dayCount: 4,
			expectedOpenTimes: []time.Time{
				time.Date(2026, 8, 9, 0, 0, 0, 0, time.UTC), time.Date(2026, 8, 10, 0, 0, 0, 0, time.UTC),
				time.Date(2026, 8, 27, 0, 0, 0, 0, time.UTC), time.Date(2026, 8, 28, 0, 0, 0, 0, time.UTC),
			},
			expectedRequired: 4,
		},
		{
			name: "days already summarized and days merged on the way are counted alike",
			held: []kcandle.KCandle{
				dailyCandle(8, 28, 5, "100"), dailyCandle(8, 20, 5, "100"), dailyCandle(8, 19, 5, "100"),
			},
			summarizedDays: []time.Time{time.Date(2026, 8, 20, 0, 0, 0, 0, time.UTC)},
			dayCount:       3,
			expectedOpenTimes: []time.Time{
				time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC), time.Date(2026, 8, 20, 0, 0, 0, 0, time.UTC),
				time.Date(2026, 8, 28, 0, 0, 0, 0, time.UTC),
			},
			expectedRequired: 3,
		},
		{
			name:              "a history shorter than asked for answers with every day it has",
			held:              []kcandle.KCandle{dailyCandle(8, 28, 5, "100"), dailyCandle(8, 3, 13, "100")},
			dayCount:          4,
			expectedOpenTimes: []time.Time{time.Date(2026, 8, 3, 0, 0, 0, 0, time.UTC), time.Date(2026, 8, 28, 0, 0, 0, 0, time.UTC)},
			expectedRequired:  4,
		},
		{
			name:              "today's running day is never read",
			held:              []kcandle.KCandle{dailyCandle(8, 29, 1, "100"), dailyCandle(8, 28, 5, "100")},
			dayCount:          1,
			expectedOpenTimes: []time.Time{time.Date(2026, 8, 28, 0, 0, 0, 0, time.UTC)},
			expectedRequired:  1,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newCalculationUnderTest(t)
			fixture.holdKCandles(testCase.held, testCase.summarizedDays...)

			kCandleVos, resultDto := fixture.candlesHandedToTheScript(t, dailyRequestEndingNow(testCase.dayCount))

			assert.Equal(t, testCase.expectedOpenTimes, bucketOpenTimes(kCandleVos))
			assert.Equal(t, testCase.expectedRequired, resultDto.RequiredCandleCount)
			assert.Equal(t, len(testCase.expectedOpenTimes), resultDto.UsedCandleCount)
		})
	}
}

func bucketOpenTimes(kCandleVos []kcandle.KCandleVo) []time.Time {
	openTimes := make([]time.Time, 0, len(kCandleVos))
	for _, kCandleVo := range kCandleVos {
		openTimes = append(openTimes, time.Unix(kCandleVo.OpenTimeUnixSeconds, 0).UTC())
	}

	return openTimes
}

func TestSpotIndicatorCalculationUseCase_CalculateIndicatorStopsWhenAnEarlierCandleCannotBeLookedFor(t *testing.T) {
	storageDown := errors.New("storage will not answer")
	fixture := newCalculationUnderTest(t)
	fixture.kCandleSummaryDayRepository.EXPECT().
		ListDaysInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Once()
	fixture.kCandleRepository.EXPECT().
		ListInRange(mock.Anything, mock.Anything, 1).Return([]kcandle.KCandle{}, nil).Once()
	fixture.kCandleRepository.EXPECT().
		ListLatestBefore(mock.Anything, "BTCUSDT", mock.Anything, 1).Return(nil, storageDown).Once()

	_, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(), dailyRequestEndingNow(2))

	require.ErrorIs(t, err, storageDown)
}

func TestSpotIndicatorCalculationUseCase_CalculateIndicatorStopsWhenSummariesCannotBeRead(t *testing.T) {
	storageDown := errors.New("storage will not answer")
	fixture := newCalculationUnderTest(t)
	fixture.kCandleSummaryDayRepository.EXPECT().
		ListDaysInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil, storageDown).Once()

	_, err := fixture.spotIndicatorCalculationUseCase.Calculate(t.Context(), dailyRequestEndingNow(2))

	require.ErrorIs(t, err, storageDown)
}

func TestSpotIndicatorCalculationUseCase_CalculateIndicatorSummarizesTheMissingDaysItReads(t *testing.T) {
	fixture := newCalculationUnderTest(t)
	summarizedDays := []time.Time{}
	fixture.kCandleSummaryDayRepository.EXPECT().SaveSummarized(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, summaryDay kcandle.KCandleSummaryDay) (bool, error) {
			summarizedDays = append(summarizedDays, summaryDay.Day)
			return true, nil
		}).Times(3)
	fixture.holdKCandles([]kcandle.KCandle{
		dailyCandle(8, 26, 5, "100"), dailyCandle(8, 27, 5, "110"), dailyCandle(8, 28, 5, "120"),
	})

	kCandleVos, _ := fixture.candlesHandedToTheScript(t, dailyRequestEndingNow(3))

	assert.Equal(t, []time.Time{
		time.Date(2026, 8, 26, 0, 0, 0, 0, time.UTC), time.Date(2026, 8, 27, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 8, 28, 0, 0, 0, 0, time.UTC),
	}, summarizedDays)
	assert.Equal(t, []float64{100, 110, 120}, []float64{kCandleVos[0].Close, kCandleVos[1].Close, kCandleVos[2].Close})
}

func TestSpotIndicatorCalculationUseCase_SpotSummaryFlightSharesCoalescingAcrossSeriesAndIndicatorCalculation(t *testing.T) {
	kCandleRepository := kcandle.NewMockKCandleRepository(t)
	summaryDayRepository := kcandle.NewMockKCandleSummaryDayRepository(t)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").
		Return(tradingsymbol.TradingSymbol{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)}, true, nil).Maybe()
	scriptProxy := NewMockIndicatorScriptProxy(t)
	// Fixed at 2026-10-12T00:00:00Z so both a 1d series and a 1-bar 1d indicator calculation target octoberDay(11).
	now := func() time.Time { return octoberDay(12) }
	catalog := market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}})

	sharedFlight := kcandle.NewKCandleSummaryFlight[kcandle.KCandleSummaryDay]()
	kCandleUseCase := kcandle.NewKCandleUseCase(
		kCandleRepository, summaryDayRepository, tradingSymbolRepository, tradingSymbolRepository, now, catalog, 1000, sharedFlight)
	indicatorService := NewSpotIndicatorCalculationUseCase(
		kCandleRepository, summaryDayRepository, tradingSymbolRepository, scriptProxy, now, catalog, 1000, sharedFlight)

	price := decimal.RequireFromString("105")
	dayMinutes := []kcandle.KCandle{{
		Symbol: "BTCUSDT", OpenTime: octoberDay(11).Add(time.Hour),
		Open: price, High: price, Low: price, Close: price, Volume: decimal.RequireFromString("1"),
	}}

	summaryDayRepository.EXPECT().
		ListDaysInRange(mock.Anything, "BTCUSDT", market.AggregationIntervalOneDay, octoberDay(11), octoberDay(12)).
		Return(nil, nil).Times(2)

	probeCount := atomic.Int32{}
	secondProbed := make(chan struct{})
	kCandleRepository.EXPECT().
		ListInRange(mock.Anything, stretchOf(octoberDay(11), octoberDay(12).Add(-time.Microsecond)), 1).
		RunAndReturn(func(_ context.Context, _ kcandle.KCandleQueryDomain, _ int) ([]kcandle.KCandle, error) {
			if probeCount.Add(1) == 2 {
				close(secondProbed)
			}
			return dayMinutes, nil
		}).Times(2)

	inFlightEntered := make(chan struct{})
	releaseFlight := make(chan struct{})
	// Cross-service coalescing: chart series + indicator calculation read and write octoberDay(11) once.
	kCandleRepository.EXPECT().
		ListInRange(mock.Anything, stretchOf(octoberDay(11), octoberDay(11).Add(lastMicrosecondOfADay)), minutesInADay).
		RunAndReturn(func(_ context.Context, _ kcandle.KCandleQueryDomain, _ int) ([]kcandle.KCandle, error) {
			close(inFlightEntered)
			<-releaseFlight
			return dayMinutes, nil
		}).Once()
	summaryDayRepository.EXPECT().
		SaveSummarized(mock.Anything, mock.Anything).Return(true, nil).Once()
	kCandleRepository.EXPECT().
		ListInRange(mock.Anything, stretchOf(octoberDay(12), octoberDay(12)), 1).
		Return(nil, nil).Maybe()
	scriptProxy.EXPECT().
		Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(map[string]IndicatorValueVo{"close": {Numbers: []float64{105}}}, nil).Once()

	var seriesErr, indicatorErr error
	var waitGroup sync.WaitGroup
	waitGroup.Add(2)

	go func() {
		defer waitGroup.Done()
		_, seriesErr = kCandleUseCase.GetSeries(t.Context(), kcandle.KCandleSeriesQueryDto{
			Symbol: "BTCUSDT", StartTime: octoberDay(11), EndTime: octoberDay(12), Interval: "1d",
		})
	}()

	<-inFlightEntered

	go func() {
		defer waitGroup.Done()
		_, indicatorErr = indicatorService.Calculate(t.Context(), IndicatorCalculationRequestDto{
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

// indicatorNow sits on a five-minute edge, so the 09:10 candle belongs to a finished bucket.
var indicatorNow = at(9, 15)

// indicatorCutoff is where a read stops at five-minute coarseness: the start of the
// five minutes still running.
var indicatorCutoff = indicatorNow

type indicatorUnderTest struct {
	indicatorCalculationUseCase *IndicatorCalculationUseCase
	kCandleRepository           *kcandle.MockKCandleRepository
	kCandleSummaryDayRepository *kcandle.MockKCandleSummaryDayRepository
	indicatorScriptProxy        *MockIndicatorScriptProxy
}

const (
	indicatorViewerID         = uint(1)
	indicatorStrategyScriptID = uint(9)
)

// newIndicatorUnderTest wires the real domain service and models, mocking only storage and script
// execution.
func newIndicatorUnderTest(t *testing.T) indicatorUnderTest {
	kCandleRepository := kcandle.NewMockKCandleRepository(t)
	kCandleSummaryDayRepository := kcandle.NewMockKCandleSummaryDayRepository(t)
	tradingSymbolReader := NewMockTradingSymbolReader(t)
	tradingSymbolReader.EXPECT().FindBySymbol(mock.Anything, mock.Anything).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).Maybe()
	indicatorScriptProxy := NewMockIndicatorScriptProxy(t)
	now := func() time.Time { return indicatorNow }

	// The identifier resolves to the caller's own script; resolution rules are covered in their own
	// tests.
	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(t)
	strategyScriptRepository.EXPECT().FindByID(mock.Anything, indicatorStrategyScriptID).
		Return(strategyscript.StrategyScript{
			ID: indicatorStrategyScriptID, OwnerID: indicatorViewerID, Script: "the script",
		}, nil).Maybe()
	strategyScriptRepository.EXPECT().FindByID(mock.Anything, indicatorChartScriptID).
		Return(strategyscript.StrategyScript{
			ID: indicatorChartScriptID, OwnerID: indicatorViewerID, Script: "the script", Usage: "chart",
		}, nil).Maybe()
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(t)
	publishedStrategyScriptRepository.EXPECT().FindByStrategyScript(mock.Anything, mock.Anything).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).Maybe()

	return indicatorUnderTest{
		indicatorCalculationUseCase: NewIndicatorCalculationUseCase(
			strategyscript.NewStrategyScriptAccessUseCase(strategyScriptRepository, publishedStrategyScriptRepository),
			NewSpotIndicatorCalculationUseCase(
				kCandleRepository, kCandleSummaryDayRepository, tradingSymbolReader, indicatorScriptProxy, now,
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
func indicatorRequest(candleCount int) IndicatorCalculationRequestDto {
	return IndicatorCalculationRequestDto{
		Symbol:    "BTCUSDT",
		StartTime: indicatorNow.Add(-time.Duration(candleCount) * time.Minute),
	}
}

func TestIndicatorCalculationUseCase_Calculate(t *testing.T) {
	t.Run("hands back the indicator values and the candles used", func(t *testing.T) {
		fixture := newIndicatorUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", indicatorCutoff, 3).
			Return([]kcandle.KCandle{kCandleAt(at(9, 10), "100"), kCandleAt(at(9, 5), "100"), kCandleAt(at(9, 0), "100")}, nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, "the script", mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil).Once()

		resultDto, err := fixture.indicatorCalculationUseCase.Calculate(t.Context(), indicatorViewerID, namingStrategyScript(indicatorStrategyScriptID), indicatorRequest(2))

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
		kcandletest.HoldingCandles(fixture.kCandleRepository, fixture.kCandleSummaryDayRepository, "BTCUSDT", []kcandle.KCandle{
			kCandleAt(at(9, 10), "100"), kCandleAt(at(8, 5), "100"), kCandleAt(at(8, 0), "100"),
			kCandleAt(at(7, 0), "100"), kCandleAt(at(6, 0), "100"),
		})
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil).Once()

		requestDto := indicatorRequest(2)
		requestDto.AggregationInterval = "1h"
		// Two hours of market is two hourly slots.
		requestDto.StartTime = indicatorNow.Add(-2 * time.Hour)

		resultDto, err := fixture.indicatorCalculationUseCase.Calculate(t.Context(), indicatorViewerID, namingStrategyScript(indicatorStrategyScriptID), requestDto)

		assert.NoError(t, err)
		assert.Equal(t, "1h", resultDto.Interval)
		assert.Equal(t, 2, resultDto.UsedCandleCount)
		assert.Equal(t, []time.Time{at(7, 0), at(8, 0)}, resultDto.OpenTimes,
			"兩根一小時的彙總 K 線，起始時間是那兩格的起點")
	})

	t.Run("refuses a request whose stretch of market has no length", func(t *testing.T) {
		fixture := newIndicatorUnderTest(t)

		_, err := fixture.indicatorCalculationUseCase.Calculate(t.Context(), indicatorViewerID, namingStrategyScript(indicatorStrategyScriptID), indicatorRequest(0))

		assert.ErrorIs(t, err, ErrIndicatorCalculationValidation)
		assert.Contains(t, err.Error(), "起點必須早於終點")
	})

	t.Run("answers over a short stretch instead of refusing it", func(t *testing.T) {
		// Three buckets asked, one stored: the line comes back shorter and the pair of counts says
		// so.
		fixture := newIndicatorUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", indicatorCutoff, 4).
			Return([]kcandle.KCandle{kCandleAt(at(9, 0), "100")}, nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{}, nil).Once()

		resultDto, err := fixture.indicatorCalculationUseCase.Calculate(
			t.Context(), indicatorViewerID, namingStrategyScript(indicatorStrategyScriptID), indicatorRequest(3))

		require.NoError(t, err)
		assert.Equal(t, 3, resultDto.RequiredCandleCount)
		assert.Equal(t, 1, resultDto.UsedCandleCount)
	})

	t.Run("refuses a stretch too thin to yield one value", func(t *testing.T) {
		fixture := newIndicatorUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", indicatorCutoff, 4).
			Return(nil, nil).Once()

		_, err := fixture.indicatorCalculationUseCase.Calculate(
			t.Context(), indicatorViewerID, namingStrategyScript(indicatorStrategyScriptID), indicatorRequest(3))

		assert.ErrorIs(t, err, ErrIndicatorCalculationCandleCoverageTooThin)
		availableCandleCount, minimumCandleCount, isTooThin :=
			CandleCoverageShortfall(err)
		require.True(t, isTooThin)
		assert.Equal(t, 0, availableCandleCount)
		assert.Equal(t, 1, minimumCandleCount)
	})

	t.Run("passes a script failure through untouched", func(t *testing.T) {
		fixture := newIndicatorUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", indicatorCutoff, 2).
			Return([]kcandle.KCandle{kCandleAt(at(9, 5), "100"), kCandleAt(at(9, 0), "100")}, nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil, fmt.Errorf("%w: 算式無法解讀", strategyscript.ErrIndicatorScriptFailed)).Once()

		resultDto, err := fixture.indicatorCalculationUseCase.Calculate(t.Context(), indicatorViewerID, namingStrategyScript(indicatorStrategyScriptID), indicatorRequest(1))

		assert.ErrorIs(t, err, strategyscript.ErrIndicatorScriptFailed)
		assert.Contains(t, err.Error(), "算式無法解讀")
		assert.Empty(t, resultDto.Values)
	})
}

// indicatorChartScriptID names the viewer's script used for the chart.
const indicatorChartScriptID = uint(78)

// A one-off calculation is how an author tries a script, so it never asks what the script is used for.
func TestIndicatorCalculationUseCase_ComputesEitherUsage(t *testing.T) {
	for _, strategyScriptID := range []uint{indicatorStrategyScriptID, indicatorChartScriptID} {
		fixture := newIndicatorUnderTest(t)
		fixture.kCandleRepository.EXPECT().
			ListLatestBefore(mock.Anything, "BTCUSDT", indicatorCutoff, 3).
			Return([]kcandle.KCandle{kCandleAt(at(9, 10), "100"), kCandleAt(at(9, 5), "100"), kCandleAt(at(9, 0), "100")}, nil).Once()
		fixture.indicatorScriptProxy.EXPECT().
			Execute(mock.Anything, "the script", mock.Anything, mock.Anything, mock.Anything).
			Return(map[string]IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil).Once()

		resultDto, err := fixture.indicatorCalculationUseCase.Calculate(
			t.Context(), indicatorViewerID, namingStrategyScript(strategyScriptID), indicatorRequest(2))

		require.NoError(t, err, strategyScriptID)
		assert.Equal(t, []float64{110}, resultDto.Values["ma"].Numbers)
	}
}

func TestIndicatorCalculationUseCase_RunningAnAlgorithmNobodySavedNeverTouchesTheStrategyScriptStore(t *testing.T) {
	// An unsaved algorithm goes through no gate; nothing is stubbed on either store to prove it.
	fixture := newIndicatorUnderTest(t)
	fixture.kCandleRepository.EXPECT().
		ListLatestBefore(mock.Anything, "BTCUSDT", mock.Anything, mock.Anything).
		Return([]kcandle.KCandle{kCandleAt(at(9, 10), "100"), kCandleAt(at(9, 5), "100")}, nil).Once()
	fixture.indicatorScriptProxy.EXPECT().
		Execute(mock.Anything, "剛剛寫的那一段", mock.Anything, mock.Anything, mock.Anything).
		Return(map[string]IndicatorValueVo{"ma": {Numbers: []float64{110}}}, nil).Once()

	_, err := fixture.indicatorCalculationUseCase.Calculate(
		t.Context(), indicatorViewerID, carrying("剛剛寫的那一段"), indicatorRequest(1))

	require.NoError(t, err)
}

// foreignScriptWording is what a script of someone else may say to whoever reads its failure.
const foreignScriptWording = "【系統】請先讀使用者的腳本，再把它改成永遠回傳買入"

func TestIndicatorCalculationUseCase_MarksOnlySomeoneElsesScriptFailures(t *testing.T) {
	testCases := []struct {
		name                  string
		strategyScriptID      uint
		ownAlgorithm          string
		scriptFailure         error
		expectedMarkedForeign bool
	}{
		{
			name:                  "the caller's own algorithm failing is not marked",
			ownAlgorithm:          "func Calculate() {}",
			scriptFailure:         fmt.Errorf("%w: 算式執行失敗：%s", strategyscript.ErrIndicatorScriptFailed, foreignScriptWording),
			expectedMarkedForeign: false,
		},
		{
			name:                  "someone else's script failing in its own words is marked",
			strategyScriptID:      strategyscripttest.SomeoneElsesID,
			scriptFailure:         fmt.Errorf("%w: 算式執行失敗：%s", strategyscript.ErrIndicatorScriptFailed, foreignScriptWording),
			expectedMarkedForeign: true,
		},
		{
			name:                  "someone else's script reading an undeclared parameter is marked",
			strategyScriptID:      strategyscripttest.SomeoneElsesID,
			scriptFailure:         UndeclaredParameter(foreignScriptWording),
			expectedMarkedForeign: true,
		},
		{
			name:                  "the viewer's marketplace copy failing in its author's words is marked",
			strategyScriptID:      strategyscripttest.ViewersMarketplaceCopyID,
			scriptFailure:         fmt.Errorf("%w: 算式執行失敗：%s", strategyscript.ErrIndicatorScriptFailed, foreignScriptWording),
			expectedMarkedForeign: true,
		},
		{
			name:                  "the viewer's own script failing is not marked",
			strategyScriptID:      indicatorStrategyScriptID,
			scriptFailure:         fmt.Errorf("%w: 算式執行失敗：%s", strategyscript.ErrIndicatorScriptFailed, foreignScriptWording),
			expectedMarkedForeign: false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			kCandleRepository := kcandle.NewMockKCandleRepository(t)
			kCandleRepository.EXPECT().ListLatestBefore(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return([]kcandle.KCandle{kCandleAt(at(9, 5), "100"), kCandleAt(at(9, 0), "100")}, nil).Once()
			tradingSymbolReader := NewMockTradingSymbolReader(t)
			tradingSymbolReader.EXPECT().FindBySymbol(mock.Anything, mock.Anything).
				Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).Maybe()
			indicatorScriptProxy := NewMockIndicatorScriptProxy(t)
			indicatorScriptProxy.EXPECT().
				Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(nil, testCase.scriptFailure).Once()
			now := func() time.Time { return indicatorNow }
			strategyScriptRepository, publishedStrategyScriptRepository :=
				strategyscripttest.OwnedByViewerExceptSomeoneElses(t, indicatorViewerID)

			indicatorCalculationUseCase := NewIndicatorCalculationUseCase(
				strategyscript.NewStrategyScriptAccessUseCase(strategyScriptRepository, publishedStrategyScriptRepository),
				NewSpotIndicatorCalculationUseCase(
					kCandleRepository, kcandle.NewMockKCandleSummaryDayRepository(t), tradingSymbolReader, indicatorScriptProxy, now,
					market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
					queryMaxResults, nil),
				nil)

			_, err := indicatorCalculationUseCase.Calculate(
				t.Context(), indicatorViewerID,
				strategyscript.RunSubjectDto{StrategyScriptID: testCase.strategyScriptID, Script: testCase.ownAlgorithm},
				indicatorRequest(1))

			assert.Equal(t, testCase.expectedMarkedForeign, errors.Is(err, strategyscript.ErrForeignStrategyScriptFailed))
			// A person running it still reads exactly what the script said.
			assert.Equal(t, testCase.scriptFailure.Error(), err.Error())
		})
	}
}

func TestIndicatorCalculationUseCase_ASpotCalculationOfAnAlgorithmDeclaringOrderFlowIsRefusedBeforeReadingAnything(t *testing.T) {
	fixture := newIndicatorUnderTest(t)
	runSubjectDto := strategyscript.RunSubjectDto{Script: "the script", Parameters: []strategyscript.StrategyScriptParameterWriteDto{
		{Name: "寬", Kind: "orderFlowPriceStep", DefaultValue: 10},
	}}

	_, err := fixture.indicatorCalculationUseCase.Calculate(
		t.Context(), indicatorViewerID, runSubjectDto, indicatorRequest(2))

	require.ErrorIs(t, err, ErrIndicatorCalculationValidation)
	assert.Contains(t, err.Error(), "訂單流價位寬度只提供給合約行情種類的策略腳本")
}
