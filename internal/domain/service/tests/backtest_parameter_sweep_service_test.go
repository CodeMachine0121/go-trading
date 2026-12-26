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

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/tradingsymboltest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// sweptScriptReplay stands in for the script proxy, seeing the threshold the cell sets.
type sweptScriptReplay func(
	executionContext context.Context, threshold float64, kCandles []kcandle.KCandleVo, progress indicator.IReplayProgressSink,
) ([]map[string]indicator.IndicatorValueVo, error)

type parameterSweepServiceUnderTest struct {
	sweepService    *service.BacktestParameterSweepService
	backtestService *service.BacktestService
}

func newParameterSweepServiceUnderTest(
	t *testing.T, replay sweptScriptReplay, ladderFor func(contractBacktestServiceMocks),
) parameterSweepServiceUnderTest {
	t.Helper()
	controller := gomock.NewController(t)
	now := func() time.Time { return backtestRunServiceNow }
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(context.Context, kcandle.KCandleQueryDomain, int) ([]kcandle.KCandle, error) {
			kCandles := make([]kcandle.KCandle, 0, 3)
			for hour, closePrice := range []int64{100, 110, 120} {
				price := decimal.NewFromInt(closePrice)
				kCandles = append(kCandles, kcandle.KCandle{
					Symbol: "BTCUSDT", OpenTime: contractBacktestServiceStart.Add(time.Duration(hour) * time.Hour),
					Open: price, High: price, Low: price, Close: price,
				})
			}
			return kCandles, nil
		}).AnyTimes()
	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(controller)
	indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			executionContext context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
			kCandles []kcandle.KCandleVo, parameters strategyscript.StrategyScriptParametersDomain, progress indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			threshold, _ := parameters.NumberOf("門檻")
			return replay(executionContext, threshold, kCandles, progress)
		}).AnyTimes()

	backtestService := service.NewBacktestService(kCandleRepository, indicatorScriptProxy, now, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), 1000, 0)

	return parameterSweepServiceUnderTest{
		sweepService: service.NewBacktestParameterSweepService(
			backtestService, newContractBacktestServiceUnderTest(t, ladderFor), 100),
		backtestService: backtestService,
	}
}

// sellingAfterThreshold buys on the first bar and sells on the bar the threshold names (10 → second, 30 → third), reporting every bar; 20 makes the script fail.
func sellingAfterThreshold(
	_ context.Context, threshold float64, kCandles []kcandle.KCandleVo, progress indicator.IReplayProgressSink,
) ([]map[string]indicator.IndicatorValueVo, error) {
	if threshold == 20 {
		return nil, errors.New("腳本在第 2 根 K 線出錯")
	}
	sellingBar := 1
	if threshold >= 30 {
		sellingBar = 2
	}
	perBar := make([]map[string]indicator.IndicatorValueVo, 0, len(kCandles))
	for barIndex := range kCandles {
		signal := position.SignalHold
		switch barIndex {
		case 0:
			signal = position.SignalBuy
		case sellingBar:
			signal = position.SignalSell
		}
		perBar = append(perBar, map[string]indicator.IndicatorValueVo{position.SignalIndicatorKey: {Signal: signal}})
		if progress != nil {
			progress.ReplayAdvanced(barIndex+1, len(kCandles))
		}
	}

	return perBar, nil
}

func sweptSpotScript() backtest.BacktestRequestDto {
	requestDto := *spotScriptRun().SpotScript
	requestDto.Parameters = []strategyscript.StrategyScriptParameterWriteDto{{Name: "門檻", Kind: "number", DefaultValue: 10}}

	return requestDto
}

func sweepAxisListing(field string, name string, values ...int64) backtest.ParameterSweepAxisDto {
	decimals := make([]decimal.Decimal, 0, len(values))
	for _, value := range values {
		decimals = append(decimals, decimal.NewFromInt(value))
	}

	return backtest.ParameterSweepAxisDto{Field: field, StrategyScriptParameterName: name, Values: decimals}
}

func sweptSpotTradingStrategy() backtest.TradingStrategyBacktestRequestDto {
	return backtest.TradingStrategyBacktestRequestDto{
		Symbol: "BTCUSDT", StartTime: contractBacktestServiceStart, EndTime: contractBacktestServiceStart.Add(4 * time.Hour),
		SignalSources: []backtest.ResolvedSignalSourceDto{{
			Label: "A", AggregationInterval: "1h", Script: "the script", MarketDataKind: "kCandle",
			Parameters: []strategyscript.StrategyScriptParameterWriteDto{{Name: "門檻", Kind: "number", DefaultValue: 10}},
		}},
		BuyCondition:                  tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "buy"},
		SellCondition:                 tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "sell"},
		TradingStrategyMarketDataKind: "kCandle",
		InitialCapital:                decimal.NewFromInt(10000),
		PositionSizingMode:            "allIn",
	}
}

func TestParameterSweepServiceRunsEveryCellAsASingleReplayWould(t *testing.T) {
	fixture := newParameterSweepServiceUnderTest(t, sellingAfterThreshold, func(contractBacktestServiceMocks) {})
	requestDto := sweptSpotScript()
	requestDto.TimeAllowance = time.Minute

	resultDto, err := fixture.sweepService.RunSweep(t.Context(), backtest.ParameterSweepRequestDto{
		Kind:    "spotScript",
		Request: backtest.BacktestRunRequestDto{SpotScript: &requestDto},
		Sweep: backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{
			sweepAxisListing("strategyScriptParameter", "門檻", 10, 30),
			sweepAxisListing("stopLossPercentage", "", 50, 60),
		}},
		TimeAllowance: time.Minute,
	}, nil)

	require.NoError(t, err)
	require.Len(t, resultDto.Axes, 2)
	assert.Equal(t, "門檻", resultDto.Axes[0].Label)
	assert.Equal(t, "回測止損距離", resultDto.Axes[1].Label)
	require.Len(t, resultDto.Cells, 4)
	expectedValues := [][]int64{{10, 50}, {10, 60}, {30, 50}, {30, 60}}
	for cellIndex, cell := range resultDto.Cells {
		assert.True(t, decimal.NewFromInt(expectedValues[cellIndex][0]).Equal(cell.Values[0]), "cell %d", cellIndex)
		assert.True(t, decimal.NewFromInt(expectedValues[cellIndex][1]).Equal(cell.Values[1]), "cell %d", cellIndex)
		require.NotNil(t, cell.Summary, "cell %d", cellIndex)
		assert.Empty(t, cell.FailureReason)
	}
	assert.InDelta(t, 0.1, resultDto.Cells[0].Summary.Spot.TotalReturnRate, 1e-9)
	assert.InDelta(t, 0.2, resultDto.Cells[2].Summary.Spot.TotalReturnRate, 1e-9)

	single := sweptSpotScript()
	single.ParameterValues = []strategyscript.StrategyScriptParameterValueDto{{Name: "門檻", Value: 30}}
	single.StopLossPercentage = decimal.NewFromInt(60)
	singleResult, singleError := fixture.backtestService.RunBacktest(t.Context(), single, nil)
	require.NoError(t, singleError)
	assert.Equal(t, singleResult.Summary, *resultDto.Cells[3].Summary.Spot)
}

func TestParameterSweepServiceRecordsAFailingCellAndRunsTheRest(t *testing.T) {
	fixture := newParameterSweepServiceUnderTest(t, sellingAfterThreshold, func(contractBacktestServiceMocks) {})
	requestDto := sweptSpotScript()

	resultDto, err := fixture.sweepService.RunSweep(t.Context(), backtest.ParameterSweepRequestDto{
		Kind:    "spotScript",
		Request: backtest.BacktestRunRequestDto{SpotScript: &requestDto},
		Sweep: backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{
			sweepAxisListing("strategyScriptParameter", "門檻", 10, 20),
			sweepAxisListing("stopLossPercentage", "", 50, 60),
		}},
	}, nil)

	require.NoError(t, err)
	require.Len(t, resultDto.Cells, 4)
	assert.NotNil(t, resultDto.Cells[0].Summary)
	assert.NotNil(t, resultDto.Cells[1].Summary)
	for _, failedCell := range resultDto.Cells[2:] {
		assert.Nil(t, failedCell.Summary)
		assert.Contains(t, failedCell.FailureReason, "腳本在第 2 根 K 線出錯")
		assert.True(t, decimal.NewFromInt(20).Equal(failedCell.Values[0]))
	}
}

func TestParameterSweepServiceCarriesTheInSampleAndValidationSummaries(t *testing.T) {
	fixture := newParameterSweepServiceUnderTest(t, sellingAfterThreshold, func(contractBacktestServiceMocks) {})
	requestDto := sweptSpotScript()
	requestDto.ValidationStartTime = contractBacktestServiceStart.Add(time.Hour)

	resultDto, err := fixture.sweepService.RunSweep(t.Context(), backtest.ParameterSweepRequestDto{
		Kind: "spotScript", Request: backtest.BacktestRunRequestDto{SpotScript: &requestDto},
		Sweep: backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{sweepAxisListing("stopLossPercentage", "", 50)}},
	}, nil)

	require.NoError(t, err)
	require.Len(t, resultDto.Cells, 1)
	assert.NotNil(t, resultDto.Cells[0].InSampleSummary)
	assert.NotNil(t, resultDto.Cells[0].ValidationSummary)
}

func TestParameterSweepServiceRunsEveryKind(t *testing.T) {
	contractScript := contractBacktestServiceRequest()
	contractStrategy := contractTradingStrategyBacktestServiceRequest()
	spotStrategy := sweptSpotTradingStrategy()
	spotScript := sweptSpotScript()
	testCases := []struct {
		kind       string
		request    backtest.BacktestRunRequestDto
		isContract bool
	}{
		{kind: "spotScript", request: backtest.BacktestRunRequestDto{SpotScript: &spotScript}},
		{kind: "spotTradingStrategy", request: backtest.BacktestRunRequestDto{SpotTradingStrategy: &spotStrategy}},
		{kind: "contractScript", request: backtest.BacktestRunRequestDto{ContractScript: &contractScript}, isContract: true},
		{kind: "contractTradingStrategy", request: backtest.BacktestRunRequestDto{ContractTradingStrategy: &contractStrategy},
			isContract: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.kind, func(t *testing.T) {
			fixture := newParameterSweepServiceUnderTest(t, sellingAfterThreshold, func(contractBacktestServiceMocks) {})

			resultDto, err := fixture.sweepService.RunSweep(t.Context(), backtest.ParameterSweepRequestDto{
				Kind: testCase.kind, Request: testCase.request,
				Sweep: backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{sweepAxisListing("takeProfitPercentage", "", 50, 80)}},
			}, nil)

			require.NoError(t, err)
			require.Len(t, resultDto.Cells, 2)
			for _, cell := range resultDto.Cells {
				require.NotNil(t, cell.Summary, cell.FailureReason)
				assert.Equal(t, testCase.isContract, cell.Summary.Contract != nil)
				assert.Equal(t, !testCase.isContract, cell.Summary.Spot != nil)
			}
		})
	}
}

func TestParameterSweepServiceRunsAnAcceptedSweepEvenOverTheCurrentCap(t *testing.T) {
	fixture := newParameterSweepServiceUnderTest(t, sellingAfterThreshold, func(contractBacktestServiceMocks) {})
	requestDto := sweptSpotScript()
	stopLosses, takeProfits := []int64{}, []int64{}
	for value := range int64(11) {
		stopLosses = append(stopLosses, value+1)
	}
	for value := range int64(10) {
		takeProfits = append(takeProfits, value+1)
	}

	resultDto, err := fixture.sweepService.RunSweep(t.Context(), backtest.ParameterSweepRequestDto{
		Kind: "spotScript", Request: backtest.BacktestRunRequestDto{SpotScript: &requestDto},
		Sweep: backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{
			sweepAxisListing("stopLossPercentage", "", stopLosses...),
			sweepAxisListing("takeProfitPercentage", "", takeProfits...),
		}},
	}, nil)

	require.NoError(t, err)
	assert.Len(t, resultDto.Cells, 110)
}

func TestParameterSweepServiceRefusesASweepItCannotRead(t *testing.T) {
	fixture := newParameterSweepServiceUnderTest(t, sellingAfterThreshold, func(contractBacktestServiceMocks) {})
	requestDto := sweptSpotScript()

	_, err := fixture.sweepService.RunSweep(t.Context(), backtest.ParameterSweepRequestDto{
		Kind: "spotScript", Request: backtest.BacktestRunRequestDto{SpotScript: &requestDto},
	}, nil)

	assert.ErrorIs(t, err, domains.ErrParameterSweepInvalid)
}

func TestParameterSweepServiceReplaysOneCellAtATime(t *testing.T) {
	replaying, mostAtOnce := atomic.Int32{}, atomic.Int32{}
	fixture := newParameterSweepServiceUnderTest(t, func(
		executionContext context.Context, threshold float64, kCandles []kcandle.KCandleVo, progress indicator.IReplayProgressSink,
	) ([]map[string]indicator.IndicatorValueVo, error) {
		now := replaying.Add(1)
		defer replaying.Add(-1)
		if now > mostAtOnce.Load() {
			mostAtOnce.Store(now)
		}
		time.Sleep(5 * time.Millisecond)
		return sellingAfterThreshold(executionContext, threshold, kCandles, progress)
	}, func(contractBacktestServiceMocks) {})
	requestDto := sweptSpotScript()

	_, err := fixture.sweepService.RunSweep(t.Context(), backtest.ParameterSweepRequestDto{
		Kind: "spotScript", Request: backtest.BacktestRunRequestDto{SpotScript: &requestDto},
		Sweep: backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{sweepAxisListing("stopLossPercentage", "", 1, 2, 3, 4)}},
	}, nil)

	require.NoError(t, err)
	assert.Equal(t, int32(1), mostAtOnce.Load())
}

func TestParameterSweepServiceReportsProgressAsAShareOfEveryCell(t *testing.T) {
	controller := gomock.NewController(t)
	progress := indicator.NewMockReplayProgressSink(controller)
	reportsMutex := sync.Mutex{}
	reports := [][2]int{}
	progress.EXPECT().ReplayAdvanced(gomock.Any(), gomock.Any()).Do(func(completed int, total int) {
		reportsMutex.Lock()
		defer reportsMutex.Unlock()
		reports = append(reports, [2]int{completed, total})
	}).AnyTimes()
	fixture := newParameterSweepServiceUnderTest(t, sellingAfterThreshold, func(contractBacktestServiceMocks) {})
	requestDto := sweptSpotScript()

	_, err := fixture.sweepService.RunSweep(t.Context(), backtest.ParameterSweepRequestDto{
		Kind: "spotScript", Request: backtest.BacktestRunRequestDto{SpotScript: &requestDto},
		Sweep: backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{
			sweepAxisListing("stopLossPercentage", "", 1, 2, 3),
			sweepAxisListing("takeProfitPercentage", "", 1, 2),
		}},
	}, progress)

	require.NoError(t, err)
	// Three bars a cell, six cells: the third cell's last bar is half of everything.
	assert.Contains(t, reports, [2]int{9, 18})
	assert.Equal(t, [2]int{18, 18}, reports[len(reports)-1])
	for reportIndex := 1; reportIndex < len(reports); reportIndex++ {
		assert.GreaterOrEqual(t, reports[reportIndex][0], reports[reportIndex-1][0])
	}
}

func TestParameterSweepServiceEndsWithNoMatrixWhenStopped(t *testing.T) {
	blockedUntilTheEnd := func(
		executionContext context.Context, _ float64, _ []kcandle.KCandleVo, _ indicator.IReplayProgressSink,
	) ([]map[string]indicator.IndicatorValueVo, error) {
		<-executionContext.Done()
		return nil, errors.New("算式已中止")
	}

	t.Run("its own time allowance running out", func(t *testing.T) {
		fixture := newParameterSweepServiceUnderTest(t, blockedUntilTheEnd, func(contractBacktestServiceMocks) {})
		requestDto := sweptSpotScript()

		resultDto, err := fixture.sweepService.RunSweep(t.Context(), backtest.ParameterSweepRequestDto{
			Kind: "spotScript", Request: backtest.BacktestRunRequestDto{SpotScript: &requestDto},
			Sweep:         backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{sweepAxisListing("stopLossPercentage", "", 1, 2)}},
			TimeAllowance: 20 * time.Millisecond,
		}, nil)

		require.ErrorIs(t, err, domains.ErrBacktestTimeAllowanceSpent)
		assert.Empty(t, resultDto.Cells)
	})

	t.Run("a cancel", func(t *testing.T) {
		fixture := newParameterSweepServiceUnderTest(t, blockedUntilTheEnd, func(contractBacktestServiceMocks) {})
		requestDto := sweptSpotScript()
		executionContext, cancel := context.WithCancel(t.Context())
		time.AfterFunc(20*time.Millisecond, cancel)

		resultDto, err := fixture.sweepService.RunSweep(executionContext, backtest.ParameterSweepRequestDto{
			Kind: "spotScript", Request: backtest.BacktestRunRequestDto{SpotScript: &requestDto},
			Sweep:         backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{sweepAxisListing("stopLossPercentage", "", 1, 2)}},
			TimeAllowance: time.Minute,
		}, nil)

		require.ErrorIs(t, err, context.Canceled)
		assert.NotErrorIs(t, err, domains.ErrBacktestTimeAllowanceSpent)
		assert.Empty(t, resultDto.Cells)
	})
}

func withBitcoinLeverageCappedAt(maximumLeverage int) func(contractBacktestServiceMocks) {
	return func(boundaries contractBacktestServiceMocks) {
		boundaries.tierRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
			Return([]contractmarketdata.ContractMaintenanceMarginTier{{
				Symbol: "BTCUSDT", Tier: 1, NotionalFloor: decimal.Zero, NotionalCap: decimal.RequireFromString("1000000"),
				MaintenanceMarginRate: decimal.RequireFromString("0.004"), MaximumLeverage: maximumLeverage,
				ConfirmedAt: contractBacktestServiceStart,
			}}, nil).AnyTimes()
	}
}

func TestParameterSweepServiceJudgesEveryValueAtSubmit(t *testing.T) {
	lookbackScript := sweptSpotScript()
	lookbackScript.Parameters = []strategyscript.StrategyScriptParameterWriteDto{{Name: "均線週期", Kind: "lookbackCount", DefaultValue: 10}}
	lookbackStrategy := sweptSpotTradingStrategy()
	lookbackStrategy.SignalSources[0].Parameters = lookbackScript.Parameters
	contractScript := contractBacktestServiceRequest()
	contractStrategy := contractTradingStrategyBacktestServiceRequest()
	lookbackAxis := sweepAxisListing("strategyScriptParameter", "均線週期", 0, 10, 20)
	sourcedLookbackAxis := lookbackAxis
	sourcedLookbackAxis.SignalSourceLabel = "A"
	testCases := []struct {
		name            string
		kind            string
		request         backtest.BacktestRunRequestDto
		axes            []backtest.ParameterSweepAxisDto
		expectedReasons []string
	}{
		{name: "a look-back of zero in a script", kind: "spotScript",
			request: backtest.BacktestRunRequestDto{SpotScript: &lookbackScript},
			axes:    []backtest.ParameterSweepAxisDto{lookbackAxis}, expectedReasons: []string{"均線週期 的 0 不合法"}},
		{name: "a look-back of zero in a trading strategy", kind: "spotTradingStrategy",
			request: backtest.BacktestRunRequestDto{SpotTradingStrategy: &lookbackStrategy},
			axes:    []backtest.ParameterSweepAxisDto{sourcedLookbackAxis}, expectedReasons: []string{"A／均線週期 的 0 不合法"}},
		{name: "a leverage over the symbol's cap", kind: "contractScript",
			request:         backtest.BacktestRunRequestDto{ContractScript: &contractScript},
			axes:            []backtest.ParameterSweepAxisDto{sweepAxisListing("leverage", "", 10, 50, 200)},
			expectedReasons: []string{"槓桿 的 200 不合法", "125"}},
		{name: "a leverage over the cap in a contract trading strategy", kind: "contractTradingStrategy",
			request:         backtest.BacktestRunRequestDto{ContractTradingStrategy: &contractStrategy},
			axes:            []backtest.ParameterSweepAxisDto{sweepAxisListing("leverage", "", 200)},
			expectedReasons: []string{"槓桿 的 200 不合法"}},
		{name: "too many cells", kind: "spotScript",
			request: backtest.BacktestRunRequestDto{SpotScript: &lookbackScript},
			axes: []backtest.ParameterSweepAxisDto{
				{Field: "stopLossPercentage", From: axisBound("1"), To: axisBound("11"), Step: axisBound("1")},
				{Field: "takeProfitPercentage", From: axisBound("1"), To: axisBound("10"), Step: axisBound("1")},
			}, expectedReasons: []string{"100", "110"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newParameterSweepServiceUnderTest(t, sellingAfterThreshold, withBitcoinLeverageCappedAt(125))

			err := fixture.sweepService.ValidateSweep(t.Context(), testCase.kind, testCase.request,
				backtest.ParameterSweepDto{Axes: testCase.axes})

			require.ErrorIs(t, err, domains.ErrParameterSweepInvalid)
			for _, expectedReason := range testCase.expectedReasons {
				assert.Contains(t, err.Error(), expectedReason)
			}
		})
	}

	t.Run("a refused value is named before too many cells", func(t *testing.T) {
		fixture := newParameterSweepServiceUnderTest(t, sellingAfterThreshold, withBitcoinLeverageCappedAt(125))

		err := fixture.sweepService.ValidateSweep(t.Context(), "spotScript",
			backtest.BacktestRunRequestDto{SpotScript: &lookbackScript}, backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{
				{Field: "strategyScriptParameter", StrategyScriptParameterName: "均線週期",
					From: axisBound("0"), To: axisBound("10"), Step: axisBound("1")},
				{Field: "stopLossPercentage", From: axisBound("1"), To: axisBound("10"), Step: axisBound("1")},
			}})

		require.ErrorIs(t, err, domains.ErrParameterSweepInvalid)
		assert.Contains(t, err.Error(), "均線週期 的 0 不合法（搭配 回測止損距離 1）")
		assert.NotContains(t, err.Error(), "110")
	})

	t.Run("every value acceptable", func(t *testing.T) {
		fixture := newParameterSweepServiceUnderTest(t, sellingAfterThreshold, withBitcoinLeverageCappedAt(125))

		assert.NoError(t, fixture.sweepService.ValidateSweep(t.Context(), "spotScript",
			backtest.BacktestRunRequestDto{SpotScript: &lookbackScript},
			backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{sweepAxisListing("strategyScriptParameter", "均線週期", 5, 10)}}))
		assert.NoError(t, fixture.sweepService.ValidateSweep(t.Context(), "contractScript",
			backtest.BacktestRunRequestDto{ContractScript: &contractScript},
			backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{sweepAxisListing("leverage", "", 10, 50, 125)}}))
	})
}

func axisBound(value string) *decimal.Decimal {
	parsed := decimal.RequireFromString(value)

	return &parsed
}

func TestParameterSweepServicePassesOnAFailureToReadTheVenueRules(t *testing.T) {
	contractScript := contractBacktestServiceRequest()
	contractStrategy := contractTradingStrategyBacktestServiceRequest()
	testCases := []struct {
		kind    string
		request backtest.BacktestRunRequestDto
	}{
		{kind: "contractScript", request: backtest.BacktestRunRequestDto{ContractScript: &contractScript}},
		{kind: "contractTradingStrategy", request: backtest.BacktestRunRequestDto{ContractTradingStrategy: &contractStrategy}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.kind, func(t *testing.T) {
			fixture := newParameterSweepServiceUnderTest(t, sellingAfterThreshold,
				func(boundaries contractBacktestServiceMocks) {
					boundaries.tierRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
						Return(nil, errStorageUnavailable)
				})

			err := fixture.sweepService.ValidateSweep(t.Context(), testCase.kind, testCase.request,
				backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{
					sweepAxisListing("leverage", "", 2, 3), sweepAxisListing("stopLossPercentage", "", 1, 2),
				}})

			require.ErrorIs(t, err, errStorageUnavailable)
			assert.NotErrorIs(t, err, domains.ErrParameterSweepInvalid)
		})
	}
}
