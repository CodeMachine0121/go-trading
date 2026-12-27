package backtest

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

	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/tradingsymboltest"
)

var walkForwardStretchStart = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

// dailyBacktestRequestDto replays daily bars over so many whole days from 2025-01-01.
func dailyBacktestRequestDto(dayCount int) BacktestRequestDto {
	requestDto := backtestRequestDto()
	requestDto.AggregationInterval = "1d"
	requestDto.StartTime = walkForwardStretchStart
	requestDto.EndTime = walkForwardStretchStart.AddDate(0, 0, dayCount).Add(-time.Nanosecond)

	return requestDto
}

func walkingForward(tuningDays int, validationDays int, metric string) *WalkForwardValidationDto {
	return &WalkForwardValidationDto{TuningStretchDays: tuningDays, ValidationStretchDays: validationDays, SelectionMetric: metric}
}

func TestSubmitBacktestWithAWalkForwardValidation(t *testing.T) {
	t.Run("a year is queued at once as one run cut into six windows", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		saved := fixture.runQueue.acceptsOneRun(0)

		runDto, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestViewerID, BacktestSubmissionDto{
			RunSubject: carryingALookback(), Request: dailyBacktestRequestDto(365),
			ParameterSweep:        sweeping(sweepingValues("stopLossPercentage", 1, 2)),
			WalkForwardValidation: walkingForward(180, 30, ""),
		})

		require.NoError(t, err)
		assert.Equal(t, "queued", runDto.Status)
		require.NotNil(t, runDto.WalkForwardValidation)
		assert.Equal(t, WalkForwardValidationDescriptionDto{
			TuningStretchDays: 180, ValidationStretchDays: 30, SelectionMetric: "totalReturnRate", WindowCount: 6,
		}, *runDto.WalkForwardValidation)
		require.NotNil(t, saved.Request.WalkForwardValidation)
		assert.Equal(t, 180, saved.Request.WalkForwardValidation.TuningStretchDays)
		require.NotNil(t, saved.Request.ParameterSweep)
	})

	t.Run("24 windows of 4 cells are within the caps", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		saved := fixture.runQueue.acceptsOneRun(0)

		runDto, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestViewerID, BacktestSubmissionDto{
			RunSubject: carryingALookback(), Request: dailyBacktestRequestDto(25),
			ParameterSweep:        sweeping(sweepingValues("stopLossPercentage", 1, 2, 3, 4)),
			WalkForwardValidation: walkingForward(1, 1, ""),
		})

		require.NoError(t, err)
		assert.Equal(t, 24, runDto.WalkForwardValidation.WindowCount)
		assert.NotNil(t, saved.Request.WalkForwardValidation)
	})

	t.Run("4 windows of 25 cells reach the trial cap exactly and are queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		saved := fixture.runQueue.acceptsOneRun(0)

		runDto, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestViewerID, BacktestSubmissionDto{
			RunSubject: carryingALookback(), Request: dailyBacktestRequestDto(5),
			ParameterSweep:        sweeping(sweepingRange("stopLossPercentage", "", 1, 25, 1)),
			WalkForwardValidation: walkingForward(1, 1, ""),
		})

		require.NoError(t, err)
		assert.Equal(t, 4, runDto.WalkForwardValidation.WindowCount)
		assert.Equal(t, 25, runDto.ParameterSweep.CellCount)
		assert.NotNil(t, saved.Request.WalkForwardValidation)
	})

	t.Run("refused once the owner's places are all taken, as any backtest is", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.refusesAtTheLimit()

		_, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestViewerID, BacktestSubmissionDto{
			RunSubject: carryingALookback(), Request: dailyBacktestRequestDto(365),
			ParameterSweep:        sweeping(sweepingValues("stopLossPercentage", 1, 2)),
			WalkForwardValidation: walkingForward(180, 30, ""),
		})

		ownerActiveLimit, limitReached := BacktestRunOwnerLimit(err)
		require.True(t, limitReached)
		assert.Equal(t, backtestRunOwnerActiveLimit, ownerActiveLimit)
	})

	withValidationStart := dailyBacktestRequestDto(365)
	withValidationStart.ValidationStartTime = walkForwardStretchStart.AddDate(0, 6, 0)
	endingBeforeItStarts := dailyBacktestRequestDto(365)
	endingBeforeItStarts.EndTime = walkForwardStretchStart.Add(-time.Hour)
	refusals := []struct {
		name            string
		requestDto      BacktestRequestDto
		sweep           *ParameterSweepDto
		walkForward     *WalkForwardValidationDto
		expectedError   error
		expectedReasons []string
	}{
		{name: "no window fits", requestDto: dailyBacktestRequestDto(200),
			sweep: sweeping(sweepingValues("stopLossPercentage", 1, 2)), walkForward: walkingForward(180, 30, ""),
			expectedError: ErrWalkForwardValidationInvalid, expectedReasons: []string{"放不下任何一個窗格"}},
		{name: "a validation stretch of zero days", requestDto: dailyBacktestRequestDto(365),
			sweep: sweeping(sweepingValues("stopLossPercentage", 1, 2)), walkForward: walkingForward(180, 0, ""),
			expectedError: ErrWalkForwardValidationInvalid, expectedReasons: []string{"驗證段長度要是正整數天"}},
		{name: "a validation start as well", requestDto: withValidationStart,
			sweep: sweeping(sweepingValues("stopLossPercentage", 1, 2)), walkForward: walkingForward(180, 30, ""),
			expectedError: ErrWalkForwardValidationInvalid, expectedReasons: []string{"不能再指定驗證起點"}},
		{name: "a selection metric not on the list", requestDto: dailyBacktestRequestDto(365),
			sweep: sweeping(sweepingValues("stopLossPercentage", 1, 2)), walkForward: walkingForward(180, 30, "sharpeRatio"),
			expectedError:   ErrWalkForwardValidationInvalid,
			expectedReasons: []string{"totalReturnRate", "maximumDrawdown", "winRate"}},
		{name: "no sweep", requestDto: dailyBacktestRequestDto(365), walkForward: walkingForward(180, 30, ""),
			expectedError: ErrWalkForwardValidationInvalid, expectedReasons: []string{"掃描軸"}},
		{name: "25 windows", requestDto: dailyBacktestRequestDto(26),
			sweep: sweeping(sweepingValues("stopLossPercentage", 1, 2, 3, 4)), walkForward: walkingForward(1, 1, ""),
			expectedError: ErrWalkForwardValidationInvalid, expectedReasons: []string{"最多 24 個窗格", "這次是 25 個"}},
		{name: "more trials than one full sweep", requestDto: dailyBacktestRequestDto(6),
			sweep: sweeping(sweepingRange("stopLossPercentage", "", 1, 25, 1)), walkForward: walkingForward(1, 1, ""),
			expectedError: ErrWalkForwardValidationInvalid, expectedReasons: []string{"試算最多 100 次", "這次是 125 次"}},
		{name: "a stretch ending before it starts is the plain backtest refusal", requestDto: endingBeforeItStarts,
			sweep: sweeping(sweepingValues("stopLossPercentage", 1, 2)), walkForward: walkingForward(180, 30, ""),
			expectedError: ErrBacktestValidation},
		{name: "a bad sweep is the sweep's refusal", requestDto: dailyBacktestRequestDto(365),
			sweep: sweeping(sweepingRange("stopLossPercentage", "", 30, 10, 1)), walkForward: walkingForward(180, 30, ""),
			expectedError: ErrParameterSweepInvalid, expectedReasons: []string{"起點不能大於終點"}},
	}
	for _, refusal := range refusals {
		t.Run("refused and nothing queued: "+refusal.name, func(t *testing.T) {
			fixture := newContractBacktestUnderTest(t)
			fixture.runQueue.queuesNothing()

			_, err := fixture.backtestSubmissionUseCase.SubmitBacktest(t.Context(), backtestViewerID, BacktestSubmissionDto{
				RunSubject: carryingALookback(), Request: refusal.requestDto,
				ParameterSweep:        refusal.sweep,
				WalkForwardValidation: refusal.walkForward,
			})

			require.ErrorIs(t, err, refusal.expectedError)
			if !errors.Is(refusal.expectedError, ErrWalkForwardValidationInvalid) {
				assert.NotErrorIs(t, err, ErrWalkForwardValidationInvalid)
			}
			for _, expectedReason := range refusal.expectedReasons {
				assert.Contains(t, err.Error(), expectedReason)
			}
		})
	}
}

func TestSubmitContractBacktestWithAWalkForwardValidation(t *testing.T) {
	dailyContractRequestDto := func(dayCount int) ContractBacktestRequestDto {
		requestDto := contractBacktestRequestDto()
		requestDto.AggregationInterval = "1d"
		requestDto.StartTime = walkForwardStretchStart
		requestDto.EndTime = walkForwardStretchStart.AddDate(0, 0, dayCount).Add(-time.Nanosecond)

		return requestDto
	}

	t.Run("accepted", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		// The symbol is read for the base request and once more for the whole sweep; the walk-forward validation reads nothing.
		for range 2 {
			fixture.expectTheSymbolIsSpecified()
		}
		saved := fixture.runQueue.acceptsOneRun(0)

		runDto, err := fixture.backtestSubmissionUseCase.SubmitContractBacktest(t.Context(), backtestViewerID, ContractBacktestSubmissionDto{
			RunSubject: namingStrategyScript(contractReplayScriptID), Request: dailyContractRequestDto(210),
			ParameterSweep:        sweeping(sweepingValues("leverage", 2, 3)),
			WalkForwardValidation: walkingForward(180, 30, "maximumDrawdown"),
		})

		require.NoError(t, err)
		require.NotNil(t, runDto.WalkForwardValidation)
		assert.Equal(t, 1, runDto.WalkForwardValidation.WindowCount)
		assert.Equal(t, "maximumDrawdown", runDto.WalkForwardValidation.SelectionMetric)
		require.NotNil(t, saved.Request.ContractScript)
		assert.NotNil(t, saved.Request.WalkForwardValidation)
	})

	t.Run("refused and nothing queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		for range 2 {
			fixture.expectTheSymbolIsSpecified()
		}
		fixture.runQueue.queuesNothing()

		_, err := fixture.backtestSubmissionUseCase.SubmitContractBacktest(t.Context(), backtestViewerID, ContractBacktestSubmissionDto{
			RunSubject: namingStrategyScript(contractReplayScriptID), Request: dailyContractRequestDto(200),
			ParameterSweep:        sweeping(sweepingValues("leverage", 2, 3)),
			WalkForwardValidation: walkingForward(180, 30, ""),
		})

		require.ErrorIs(t, err, ErrWalkForwardValidationInvalid)
	})
}

func TestSubmitTradingStrategyBacktestWithAWalkForwardValidation(t *testing.T) {
	// Three whole hourly days before now: one-day tuning and validation stretches cut two windows.
	threeDaysStart := time.Date(2026, 8, 26, 0, 0, 0, 0, time.UTC)
	threeDaysEnd := threeDaysStart.AddDate(0, 0, 3).Add(-time.Nanosecond)
	contractRequest := contractTradingStrategyBacktestRequestDto()
	contractRequest.StartTime, contractRequest.EndTime = threeDaysStart, threeDaysEnd
	spotRequest := tradingStrategyBacktestRequestDto()
	spotRequest.StartTime, spotRequest.EndTime = threeDaysStart, threeDaysEnd
	spotTradingStrategy := aContractTradingStrategy("kCandle")
	spotTradingStrategy.SignalSources[0].StrategyScriptID = contractReplayKCandleScriptID

	t.Run("a contract trading strategy is queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, contractReplayTradingStrategyID).
			Return(aContractTradingStrategy("contractKCandle"), nil).Once()
		for range 2 {
			fixture.expectTheSymbolIsSpecified()
		}
		fixture.runQueue.acceptsOneRun(0)

		runDto, err := fixture.tradingStrategyBacktestUseCase.SubmitContractTradingStrategyBacktest(t.Context(), backtestViewerID, ContractTradingStrategyBacktestSubmissionDto{
			TradingStrategyID: contractReplayTradingStrategyID, Request: contractRequest,
			ParameterSweep:        sweeping(sweepingValues("stopLossPercentage", 1, 2)),
			WalkForwardValidation: walkingForward(1, 1, "winRate"),
		})

		require.NoError(t, err)
		require.NotNil(t, runDto.WalkForwardValidation)
		assert.Equal(t, 2, runDto.WalkForwardValidation.WindowCount)
	})

	t.Run("a contract trading strategy is refused and nothing queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, contractReplayTradingStrategyID).
			Return(aContractTradingStrategy("contractKCandle"), nil).Once()
		for range 2 {
			fixture.expectTheSymbolIsSpecified()
		}
		fixture.runQueue.queuesNothing()

		_, err := fixture.tradingStrategyBacktestUseCase.SubmitContractTradingStrategyBacktest(t.Context(), backtestViewerID, ContractTradingStrategyBacktestSubmissionDto{
			TradingStrategyID: contractReplayTradingStrategyID, Request: contractRequest,
			ParameterSweep:        sweeping(sweepingValues("stopLossPercentage", 1, 2)),
			WalkForwardValidation: walkingForward(3, 1, ""),
		})

		require.ErrorIs(t, err, ErrWalkForwardValidationInvalid)
		assert.Contains(t, err.Error(), "放不下任何一個窗格")
	})

	t.Run("a spot trading strategy is queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, contractReplayTradingStrategyID).
			Return(spotTradingStrategy, nil).Once()
		saved := fixture.runQueue.acceptsOneRun(0)

		runDto, err := fixture.tradingStrategyBacktestUseCase.SubmitTradingStrategyBacktest(t.Context(), backtestViewerID, TradingStrategyBacktestSubmissionDto{
			TradingStrategyID: contractReplayTradingStrategyID, Request: spotRequest,
			ParameterSweep:        sweeping(sweepingValues("stopLossPercentage", 1, 2)),
			WalkForwardValidation: walkingForward(1, 1, ""),
		})

		require.NoError(t, err)
		assert.Equal(t, 2, runDto.WalkForwardValidation.WindowCount)
		require.NotNil(t, saved.Request.SpotTradingStrategy)
		assert.NotNil(t, saved.Request.WalkForwardValidation)
	})

	t.Run("a spot trading strategy is refused and nothing queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(mock.Anything, contractReplayTradingStrategyID).
			Return(spotTradingStrategy, nil).Once()
		fixture.runQueue.queuesNothing()

		_, err := fixture.tradingStrategyBacktestUseCase.SubmitTradingStrategyBacktest(t.Context(), backtestViewerID, TradingStrategyBacktestSubmissionDto{
			TradingStrategyID: contractReplayTradingStrategyID, Request: spotRequest,
			ParameterSweep:        sweeping(sweepingValues("stopLossPercentage", 1, 2)),
			WalkForwardValidation: walkingForward(1, 1, "sharpeRatio"),
		})

		require.ErrorIs(t, err, ErrWalkForwardValidationInvalid)
	})
}

// walkForwardFirstDay starts a four-day stretch that, cut into two-day tuning and one-day validation stretches, makes two windows before the fixture's now.
var walkForwardFirstDay = time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)

// walkForwardWarmupBarCount bars are read before every stretch, so each replay's script sees history before its start.
const walkForwardWarmupBarCount = 3

// walkForwardReplay is one script run: the threshold the cell set and the bars the replay trades.
type walkForwardReplay struct {
	threshold        float64
	firstReadBarTime time.Time
	firstTradedTime  time.Time
	tradedBarTimes   []time.Time
}

// walkForwardScript decides a replay's per-bar values from the cell's threshold and the bars it reads.
type walkForwardScript func(
	executionContext context.Context, threshold float64, kCandles []kcandle.KCandleVo,
) ([]map[string]indicator.IndicatorValueVo, error)

type walkForwardUseCaseUnderTest struct {
	walkForwardUseCase *BacktestWalkForwardValidationUseCase
	replaysMutex       sync.Mutex
	replays            []walkForwardReplay
}

func newWalkForwardServiceUnderTest(t *testing.T, script walkForwardScript) *walkForwardUseCaseUnderTest {
	t.Helper()
	controller := gomock.NewController(t)
	now := func() time.Time { return backtestRunUseCaseNow }
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)
	// Every hour from the read's start to its end, at a price one higher each hour, so holding longer earns more.
	kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, _ int) ([]kcandle.KCandle, error) {
			kCandles := []kcandle.KCandle{}
			for openTime := query.StartTime().Truncate(time.Hour); !openTime.After(query.EndTime()); openTime = openTime.Add(time.Hour) {
				price := decimal.NewFromInt(20000 + int64(openTime.Sub(walkForwardFirstDay)/time.Hour))
				kCandles = append(kCandles, kcandle.KCandle{
					Symbol: "BTCUSDT", OpenTime: openTime, Open: price, High: price, Low: price, Close: price,
				})
			}
			return kCandles, nil
		}).AnyTimes()
	fixture := &walkForwardUseCaseUnderTest{}
	indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(t)
	indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			executionContext context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
			kCandles []kcandle.KCandleVo, parameters strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			threshold, _ := parameters.NumberOf("門檻")
			tradedBarTimes := []time.Time{}
			for _, kCandle := range kCandles[walkForwardWarmupBarCount:] {
				tradedBarTimes = append(tradedBarTimes, time.Unix(kCandle.OpenTimeUnixSeconds, 0).UTC())
			}
			fixture.replaysMutex.Lock()
			fixture.replays = append(fixture.replays, walkForwardReplay{
				threshold: threshold, firstReadBarTime: time.Unix(kCandles[0].OpenTimeUnixSeconds, 0).UTC(),
				firstTradedTime: tradedBarTimes[0], tradedBarTimes: tradedBarTimes,
			})
			fixture.replaysMutex.Unlock()
			return script(executionContext, threshold, kCandles)
		}).Maybe()

	backtestUseCase := NewBacktestUseCase(kCandleRepository, indicatorScriptProxy, now,
		tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), 1000, 0)
	fixture.walkForwardUseCase = NewBacktestWalkForwardValidationUseCase(
		NewBacktestParameterSweepUseCase(backtestUseCase, newContractBacktestUseCaseUnderTest(t, func(contractBacktestUseCaseMocks) {}), 100),
		now, 100)

	return fixture
}

func (fixture *walkForwardUseCaseUnderTest) replaysSoFar() []walkForwardReplay {
	fixture.replaysMutex.Lock()
	defer fixture.replaysMutex.Unlock()

	return append([]walkForwardReplay{}, fixture.replays...)
}

// holdingForThreshold buys on the first traded bar and sells after as many bars as the threshold's tens (10 → 1, 20 → 2); 30 never trades.
func holdingForThreshold(_ context.Context, threshold float64, kCandles []kcandle.KCandleVo) ([]map[string]indicator.IndicatorValueVo, error) {
	perBar := make([]map[string]indicator.IndicatorValueVo, 0, len(kCandles))
	heldBarCount := int(threshold / 10)
	for barIndex := range kCandles {
		signal := position.SignalHold
		switch {
		case threshold >= 30:
		case barIndex == walkForwardWarmupBarCount:
			signal = position.SignalBuy
		case barIndex == walkForwardWarmupBarCount+heldBarCount:
			signal = position.SignalSell
		}
		perBar = append(perBar, map[string]indicator.IndicatorValueVo{position.SignalIndicatorKey: {Signal: signal}})
	}

	return perBar, nil
}

// walkForwardSpotScript sweeps the threshold over the four-day stretch, two-day tuning, one-day validation.
func walkForwardSpotScript(thresholds ...int64) BacktestRunRequestDto {
	request := BacktestRequestDto{
		Symbol: "BTCUSDT", AggregationInterval: "1h",
		StartTime: walkForwardFirstDay, EndTime: walkForwardFirstDay.AddDate(0, 0, 4).Add(-time.Nanosecond),
		Script: "the script", InitialCapital: decimal.NewFromInt(10000), PositionSizingMode: "allIn",
		Parameters:            []strategyscript.StrategyScriptParameterWriteDto{{Name: "門檻", Kind: "number", DefaultValue: 10}},
		DefaultWarmupBarCount: walkForwardWarmupBarCount,
	}

	return BacktestRunRequestDto{
		SpotScript:            &request,
		ParameterSweep:        &ParameterSweepDto{Axes: []ParameterSweepAxisDto{sweepAxisListing("strategyScriptParameter", "門檻", thresholds...)}},
		WalkForwardValidation: &WalkForwardValidationDto{TuningStretchDays: 2, ValidationStretchDays: 1},
	}
}

func walkForwardRequest(run BacktestRunRequestDto) WalkForwardValidationRequestDto {
	return WalkForwardValidationRequestDto{
		Kind: "spotScript", Request: run, SubmittedAt: backtestRunUseCaseNow, TimeAllowance: time.Minute,
	}
}

func TestWalkForwardValidationChoosesOnTuningAndReplaysTheChoiceOnValidation(t *testing.T) {
	fixture := newWalkForwardServiceUnderTest(t, holdingForThreshold)
	progress := indicator.NewMockReplayProgressSink(t)
	mock.InOrder(progress.EXPECT().ReplayAdvanced(1, 2).Once(), progress.EXPECT().ReplayAdvanced(2, 2).Once())

	resultDto, err := fixture.walkForwardUseCase.RunWalkForwardValidation(
		t.Context(), walkForwardRequest(walkForwardSpotScript(10, 20)), progress)

	require.NoError(t, err)
	assert.Equal(t, "totalReturnRate", resultDto.SelectionMetric)
	require.Len(t, resultDto.Axes, 1)
	assert.Equal(t, "門檻", resultDto.Axes[0].Label)
	require.Len(t, resultDto.Windows, 2)
	compounded := 1.0
	for windowIndex, window := range resultDto.Windows {
		validationStart := walkForwardFirstDay.AddDate(0, 0, windowIndex+2)
		assert.Equal(t, walkForwardFirstDay.AddDate(0, 0, windowIndex), window.TuningStartTime)
		assert.Equal(t, validationStart, window.ValidationStartTime)
		assert.False(t, window.NoSelectableValues)
		assert.Equal(t, []decimal.Decimal{decimal.NewFromInt(20)}, window.ChosenValues)
		require.NotNil(t, window.TuningSummary)
		require.NotNil(t, window.TuningSelectionFigure)
		assert.Equal(t, window.TuningSummary.Spot.TotalReturnRate, *window.TuningSelectionFigure)
		require.NotNil(t, window.ValidationSummary)
		// The validation replay opened its own one position from the initial capital.
		assert.Equal(t, 1, window.ValidationSummary.Spot.PositionOpenCount)
		assert.Positive(t, window.ValidationSummary.Spot.TotalReturnRate)
		assert.Empty(t, window.FailureReason)
		compounded *= 1 + window.ValidationSummary.Spot.TotalReturnRate
	}
	require.NotNil(t, resultDto.CombinedValidationReturnRate)
	assert.InDelta(t, compounded-1, *resultDto.CombinedValidationReturnRate, 1e-12)
	require.NotNil(t, resultDto.WalkForwardEfficiency)

	// Each window: two tuning replays, then one validation replay of the chosen threshold.
	replays := fixture.replaysSoFar()
	require.Len(t, replays, 6)
	for windowIndex := range 2 {
		validationReplay := replays[windowIndex*3+2]
		validationStart := walkForwardFirstDay.AddDate(0, 0, windowIndex+2)
		assert.Equal(t, 20.0, validationReplay.threshold)
		assert.Equal(t, validationStart, validationReplay.firstTradedTime)
		assert.True(t, validationReplay.firstReadBarTime.Before(validationStart))
	}
}

func TestWalkForwardValidationReplaysEveryBarOfEachStretch(t *testing.T) {
	testCases := []struct {
		name                       string
		aggregationInterval        string
		barLength                  time.Duration
		dayCount                   int
		validation                 WalkForwardValidationDto
		expectedWindowCount        int
		expectedTuningBarCount     int
		expectedValidationBarCount int
	}{
		{name: "daily bars over a year", aggregationInterval: "1d", barLength: 24 * time.Hour, dayCount: 365,
			validation:          WalkForwardValidationDto{TuningStretchDays: 180, ValidationStretchDays: 30},
			expectedWindowCount: 6, expectedTuningBarCount: 180, expectedValidationBarCount: 30},
		{name: "the shortest validation stretch daily bars can replay", aggregationInterval: "1d", barLength: 24 * time.Hour, dayCount: 31,
			validation:          WalkForwardValidationDto{TuningStretchDays: 20, ValidationStretchDays: 2},
			expectedWindowCount: 5, expectedTuningBarCount: 20, expectedValidationBarCount: 2},
		{name: "four-hour bars over one-day validation stretches", aggregationInterval: "4h", barLength: 4 * time.Hour, dayCount: 4,
			validation:          WalkForwardValidationDto{TuningStretchDays: 2, ValidationStretchDays: 1},
			expectedWindowCount: 2, expectedTuningBarCount: 12, expectedValidationBarCount: 6},
		{name: "hourly bars over one-day validation stretches", aggregationInterval: "1h", barLength: time.Hour, dayCount: 4,
			validation:          WalkForwardValidationDto{TuningStretchDays: 2, ValidationStretchDays: 1},
			expectedWindowCount: 2, expectedTuningBarCount: 48, expectedValidationBarCount: 24},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newWalkForwardServiceUnderTest(t, holdingForThreshold)
			firstDay := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
			request := walkForwardSpotScript(10)
			request.SpotScript.AggregationInterval = testCase.aggregationInterval
			request.SpotScript.StartTime = firstDay
			request.SpotScript.EndTime = firstDay.AddDate(0, 0, testCase.dayCount).Add(-time.Nanosecond)
			request.WalkForwardValidation = &testCase.validation

			resultDto, err := fixture.walkForwardUseCase.RunWalkForwardValidation(t.Context(), walkForwardRequest(request), nil)

			require.NoError(t, err)
			require.Len(t, resultDto.Windows, testCase.expectedWindowCount)
			// Each window: one tuning replay, then one validation replay.
			replays := fixture.replaysSoFar()
			require.Len(t, replays, testCase.expectedWindowCount*2)
			nextValidationBarTime := resultDto.Windows[0].ValidationStartTime
			for windowIndex, window := range resultDto.Windows {
				assert.Empty(t, window.FailureReason)
				assert.NotNil(t, window.ValidationSummary)

				tuningBarTimes := replays[windowIndex*2].tradedBarTimes
				require.Len(t, tuningBarTimes, testCase.expectedTuningBarCount)
				assert.Equal(t, window.TuningStartTime, tuningBarTimes[0])
				assert.Equal(t, window.ValidationStartTime, tuningBarTimes[len(tuningBarTimes)-1].Add(testCase.barLength))

				// Consecutive validation stretches replay every bar once: no gap and no overlap.
				validationBarTimes := replays[windowIndex*2+1].tradedBarTimes
				require.Len(t, validationBarTimes, testCase.expectedValidationBarCount)
				for _, validationBarTime := range validationBarTimes {
					assert.Equal(t, nextValidationBarTime, validationBarTime)
					nextValidationBarTime = nextValidationBarTime.Add(testCase.barLength)
				}
			}
		})
	}
}

// A one-day stretch of daily bars is a single bar, which any replay refuses: a decision on it has no later price to be judged at.
func TestWalkForwardValidationRecordsAValidationStretchOfASingleBarAsTooShort(t *testing.T) {
	fixture := newWalkForwardServiceUnderTest(t, holdingForThreshold)
	request := walkForwardSpotScript(10)
	request.SpotScript.AggregationInterval = "1d"

	resultDto, err := fixture.walkForwardUseCase.RunWalkForwardValidation(t.Context(), walkForwardRequest(request), nil)

	require.NoError(t, err)
	require.Len(t, resultDto.Windows, 2)
	for _, window := range resultDto.Windows {
		assert.NotNil(t, window.TuningSummary)
		assert.Nil(t, window.ValidationSummary)
		assert.Contains(t, window.FailureReason, "目前湊得出 1 根，至少需要 2 根")
	}
}

func TestWalkForwardValidationSkipsTheValidationOfAWindowWithNothingToChoose(t *testing.T) {
	fixture := newWalkForwardServiceUnderTest(t, holdingForThreshold)

	resultDto, err := fixture.walkForwardUseCase.RunWalkForwardValidation(
		t.Context(), walkForwardRequest(walkForwardSpotScript(30)), nil)

	require.NoError(t, err)
	require.Len(t, resultDto.Windows, 2)
	for _, window := range resultDto.Windows {
		assert.True(t, window.NoSelectableValues)
		assert.Nil(t, window.ChosenValues)
		assert.Nil(t, window.ValidationSummary)
	}
	assert.Nil(t, resultDto.CombinedValidationReturnRate)
	assert.Nil(t, resultDto.WalkForwardEfficiency)
	// Only the two tuning replays ran.
	assert.Len(t, fixture.replaysSoFar(), 2)
}

func TestWalkForwardValidationRecordsAFailedValidationOnItsWindowOnly(t *testing.T) {
	secondValidationStart := walkForwardFirstDay.AddDate(0, 0, 3)
	fixture := newWalkForwardServiceUnderTest(t, func(
		executionContext context.Context, threshold float64, kCandles []kcandle.KCandleVo,
	) ([]map[string]indicator.IndicatorValueVo, error) {
		if time.Unix(kCandles[walkForwardWarmupBarCount].OpenTimeUnixSeconds, 0).UTC().Equal(secondValidationStart) {
			return nil, errors.New("腳本在第 7 根 K 線出錯")
		}
		return holdingForThreshold(executionContext, threshold, kCandles)
	})

	resultDto, err := fixture.walkForwardUseCase.RunWalkForwardValidation(
		t.Context(), walkForwardRequest(walkForwardSpotScript(10, 20)), nil)

	require.NoError(t, err)
	require.Len(t, resultDto.Windows, 2)
	assert.NotNil(t, resultDto.Windows[0].ValidationSummary)
	assert.Empty(t, resultDto.Windows[0].FailureReason)
	assert.Nil(t, resultDto.Windows[1].ValidationSummary)
	assert.Contains(t, resultDto.Windows[1].FailureReason, "腳本在第 7 根 K 線出錯")
	assert.Equal(t, []decimal.Decimal{decimal.NewFromInt(20)}, resultDto.Windows[1].ChosenValues)
	require.NotNil(t, resultDto.CombinedValidationReturnRate)
	assert.InDelta(t, resultDto.Windows[0].ValidationSummary.Spot.TotalReturnRate, *resultDto.CombinedValidationReturnRate, 1e-12)
}

func TestWalkForwardValidationEndsWithNoResultWhenStopped(t *testing.T) {
	// waitingOutTheReplay holds every replay until its context ends.
	waitingOutTheReplay := func(executionContext context.Context, _ float64, _ []kcandle.KCandleVo) ([]map[string]indicator.IndicatorValueVo, error) {
		<-executionContext.Done()
		return nil, executionContext.Err()
	}
	t.Run("a cancel", func(t *testing.T) {
		fixture := newWalkForwardServiceUnderTest(t, waitingOutTheReplay)
		cancelled, cancel := context.WithCancel(t.Context())
		time.AfterFunc(20*time.Millisecond, cancel)

		resultDto, err := fixture.walkForwardUseCase.RunWalkForwardValidation(
			cancelled, walkForwardRequest(walkForwardSpotScript(10, 20)), nil)

		require.ErrorIs(t, err, context.Canceled)
		assert.NotErrorIs(t, err, ErrBacktestTimeAllowanceSpent)
		assert.Nil(t, resultDto.Windows)
	})
	t.Run("the allowance running out", func(t *testing.T) {
		fixture := newWalkForwardServiceUnderTest(t, waitingOutTheReplay)
		requestDto := walkForwardRequest(walkForwardSpotScript(10, 20))
		requestDto.TimeAllowance = 20 * time.Millisecond

		resultDto, err := fixture.walkForwardUseCase.RunWalkForwardValidation(t.Context(), requestDto, nil)

		require.ErrorIs(t, err, ErrBacktestTimeAllowanceSpent)
		assert.Nil(t, resultDto.Windows)
	})
	t.Run("the allowance running out on a validation stretch", func(t *testing.T) {
		started := time.Now()
		fixture := newWalkForwardServiceUnderTest(t, func(
			executionContext context.Context, threshold float64, kCandles []kcandle.KCandleVo,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			if time.Unix(kCandles[walkForwardWarmupBarCount].OpenTimeUnixSeconds, 0).UTC().Equal(walkForwardFirstDay.AddDate(0, 0, 2)) {
				return waitingOutTheReplay(executionContext, threshold, kCandles)
			}
			return holdingForThreshold(executionContext, threshold, kCandles)
		})
		requestDto := walkForwardRequest(walkForwardSpotScript(10, 20))
		requestDto.TimeAllowance = 200 * time.Millisecond

		_, err := fixture.walkForwardUseCase.RunWalkForwardValidation(t.Context(), requestDto, nil)

		require.ErrorIs(t, err, ErrBacktestTimeAllowanceSpent)
		assert.Less(t, time.Since(started), 5*time.Second)
	})
}

func TestWalkForwardValidationRefusesAStoredRequestItCannotRun(t *testing.T) {
	withoutWalkForward := walkForwardSpotScript(10, 20)
	withoutWalkForward.WalkForwardValidation.ValidationStretchDays = 0
	withUnreadableAxis := walkForwardSpotScript(10, 20)
	withUnreadableAxis.ParameterSweep.Axes[0].Field = "initialCapital"
	testCases := []struct {
		name          string
		request       BacktestRunRequestDto
		expectedError error
	}{
		{name: "an unreadable walk-forward validation", request: withoutWalkForward, expectedError: ErrWalkForwardValidationInvalid},
		{name: "an unreadable sweep axis", request: withUnreadableAxis, expectedError: ErrParameterSweepInvalid},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newWalkForwardServiceUnderTest(t, holdingForThreshold)

			_, err := fixture.walkForwardUseCase.RunWalkForwardValidation(t.Context(), walkForwardRequest(testCase.request), nil)

			require.ErrorIs(t, err, testCase.expectedError)
			assert.Empty(t, fixture.replaysSoFar())
		})
	}
}

func TestWalkForwardValidationIsJudgedAtSubmit(t *testing.T) {
	withoutSweep := walkForwardSpotScript(10, 20)
	withoutSweep.ParameterSweep = nil
	withUnreadableAxis := walkForwardSpotScript(10, 20)
	withUnreadableAxis.ParameterSweep.Axes[0].Field = "initialCapital"
	// 51 cells over two windows is 102 trials, past the sweep's 100-cell cap.
	tooManyTrials := walkForwardSpotScript()
	tooManyTrials.ParameterSweep.Axes[0].Values = nil
	from, to, step := decimal.NewFromInt(1), decimal.NewFromInt(51), decimal.NewFromInt(1)
	tooManyTrials.ParameterSweep.Axes[0].From, tooManyTrials.ParameterSweep.Axes[0].To, tooManyTrials.ParameterSweep.Axes[0].Step = &from, &to, &step
	// An end in the future is cut at now, which leaves the stretch too short for a window.
	endingTomorrow := walkForwardSpotScript(10, 20)
	endingTomorrow.SpotScript.StartTime = backtestRunUseCaseNow.Add(-24 * time.Hour)
	endingTomorrow.SpotScript.EndTime = backtestRunUseCaseNow.Add(48 * time.Hour)
	testCases := []struct {
		name          string
		request       BacktestRunRequestDto
		expectedError error
		expectedPart  string
	}{
		{name: "accepted", request: walkForwardSpotScript(10, 20)},
		{name: "no sweep", request: withoutSweep, expectedError: ErrWalkForwardValidationInvalid, expectedPart: "掃描軸"},
		{name: "an unreadable axis", request: withUnreadableAxis, expectedError: ErrParameterSweepInvalid},
		{name: "more trials than the sweep's cell cap", request: tooManyTrials,
			expectedError: ErrWalkForwardValidationInvalid, expectedPart: "這次是 102 次"},
		{name: "a stretch that ends in the future", request: endingTomorrow,
			expectedError: ErrWalkForwardValidationInvalid, expectedPart: "放不下任何一個窗格"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newWalkForwardServiceUnderTest(t, holdingForThreshold)

			err := fixture.walkForwardUseCase.ValidateWalkForwardValidation("spotScript", testCase.request)

			if testCase.expectedError == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, testCase.expectedError)
			assert.Contains(t, err.Error(), testCase.expectedPart)
		})
	}
}

// walkForwardRunFirstDay starts a stretch of whole days well before the fixture's now.
var walkForwardRunFirstDay = time.Date(2026, 8, 20, 0, 0, 0, 0, time.UTC)

// everyHourOfTheRead answers one candle per hour of the read, one higher in price each hour.
func everyHourOfTheRead(query kcandle.KCandleQueryDomain) []kcandle.KCandle {
	kCandles := []kcandle.KCandle{}
	for openTime := query.StartTime().Truncate(time.Hour); !openTime.After(query.EndTime()); openTime = openTime.Add(time.Hour) {
		price := decimal.NewFromInt(1000 + int64(openTime.Sub(walkForwardRunFirstDay)/time.Hour))
		kCandles = append(kCandles, kcandle.KCandle{
			Symbol: "BTCUSDT", OpenTime: openTime, Open: price, High: price, Low: price, Close: price,
		})
	}

	return kCandles
}

// walkForwardRun rolls a one-value stop-loss sweep through windows of one tuning day and one validation day over so many days.
func walkForwardRun(dayCount int) BacktestRunRequestDto {
	run := spotScriptRun()
	run.SpotScript.StartTime = walkForwardRunFirstDay
	run.SpotScript.EndTime = walkForwardRunFirstDay.AddDate(0, 0, dayCount).Add(-time.Nanosecond)
	run.ParameterSweep = &ParameterSweepDto{Axes: []ParameterSweepAxisDto{sweepAxisListing("stopLossPercentage", "", 50)}}
	run.WalkForwardValidation = &WalkForwardValidationDto{TuningStretchDays: 1, ValidationStretchDays: 1}

	return run
}

func TestBacktestRunnerStoresAWalkForwardValidationsWindowsInPlaceOfAReport(t *testing.T) {
	fixture := newBacktestRunUseCaseReading(t, time.Minute, time.Minute, time.Minute, 100, buyingThenSelling, everyHourOfTheRead)
	fixture.queueHolds(BacktestRunSpotScript, walkForwardRun(3))
	stored := BacktestRunResult{}
	fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, result BacktestRunResult) error {
			stored = result
			return nil
		})

	ending := fixture.claimAndWaitForTheEnding(t)

	assert.Equal(t, "succeeded", ending.Status)
	assert.Equal(t, claimedBacktestRunID, stored.BacktestRunID)
	assert.Nil(t, stored.SpotResult)
	assert.Nil(t, stored.ParameterSweepResult)
	require.NotNil(t, stored.WalkForwardValidationResult)
	require.Len(t, stored.WalkForwardValidationResult.Windows, 2)
	require.NotNil(t, stored.WalkForwardValidationResult.CombinedValidationReturnRate)
	require.NotNil(t, ending.CombinedValidationReturnRate)
	assert.Equal(t, *stored.WalkForwardValidationResult.CombinedValidationReturnRate, *ending.CombinedValidationReturnRate)
	require.NotNil(t, stored.WalkForwardValidationResult.WalkForwardEfficiency)
	require.NotNil(t, ending.WalkForwardEfficiency)
	assert.Equal(t, *stored.WalkForwardValidationResult.WalkForwardEfficiency, *ending.WalkForwardEfficiency)
	assert.Equal(t, 100, NewBacktestRunDomain(ending).ProgressPercent())
}

func TestBacktestRunnerCompletesAWalkForwardValidationWithNothingToChoose(t *testing.T) {
	holdingThroughout := func(
		_ context.Context, kCandles []kcandle.KCandleVo, _ indicator.IReplayProgressSink,
	) ([]map[string]indicator.IndicatorValueVo, error) {
		perBar := make([]map[string]indicator.IndicatorValueVo, 0, len(kCandles))
		for range kCandles {
			perBar = append(perBar, map[string]indicator.IndicatorValueVo{position.SignalIndicatorKey: {Signal: position.SignalHold}})
		}
		return perBar, nil
	}
	fixture := newBacktestRunUseCaseReading(t, time.Minute, time.Minute, time.Minute, 100, holdingThroughout, everyHourOfTheRead)
	fixture.queueHolds(BacktestRunSpotScript, walkForwardRun(4))
	stored := BacktestRunResult{}
	fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, result BacktestRunResult) error {
			stored = result
			return nil
		})

	ending := fixture.claimAndWaitForTheEnding(t)

	assert.Equal(t, "succeeded", ending.Status)
	require.NotNil(t, stored.WalkForwardValidationResult)
	require.Len(t, stored.WalkForwardValidationResult.Windows, 3)
	for _, window := range stored.WalkForwardValidationResult.Windows {
		assert.True(t, window.NoSelectableValues)
	}
	assert.Nil(t, ending.CombinedValidationReturnRate)
	assert.Nil(t, ending.WalkForwardEfficiency)
	assert.Nil(t, NewBacktestRunDomain(ending).ToDto().WalkForwardValidation.WalkForwardEfficiency)
}

func TestBacktestRunnerWritesProgressByFinishedWindows(t *testing.T) {
	released := make(chan struct{})
	replayed := atomic.Int32{}
	// Each window replays its tuning day then its validation day; the seventh replay is the fourth window's tuning day.
	fixture := newBacktestRunUseCaseReading(t, time.Minute, time.Minute, time.Minute, 100, func(
		executionContext context.Context, kCandles []kcandle.KCandleVo, progress indicator.IReplayProgressSink,
	) ([]map[string]indicator.IndicatorValueVo, error) {
		if replayed.Add(1) == 7 {
			<-released
		}
		return buyingThenSelling(executionContext, kCandles, progress)
	}, everyHourOfTheRead)
	fixture.queueHolds(BacktestRunSpotScript, walkForwardRun(7))
	fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)

	fixture.claim(t)

	require.Eventually(t, func() bool { return replayed.Load() == 7 }, 5*time.Second, 5*time.Millisecond)
	writes := fixture.writtenSoFar()
	require.NotEmpty(t, writes)
	assert.Equal(t, 50, NewBacktestRunDomain(writes[len(writes)-1]).ProgressPercent())
	close(released)
	require.Eventually(t, fixture.runnerHasEnded, 5*time.Second, 5*time.Millisecond)
	assert.Equal(t, "succeeded", fixture.lastWrite(t).Status)
}

// waitingOutTheWindow holds a replay until its context ends; a walk-forward validation's replays report no bars.
func waitingOutTheWindow(
	executionContext context.Context, _ []kcandle.KCandleVo, _ indicator.IReplayProgressSink,
) ([]map[string]indicator.IndicatorValueVo, error) {
	<-executionContext.Done()

	return nil, executionContext.Err()
}

func TestBacktestRunnerFailsAWalkForwardValidationPastTheSweepAllowance(t *testing.T) {
	// The single-run allowance is long, so only the sweep's allowance, which a walk-forward validation shares, can end it.
	fixture := newBacktestRunUseCaseReading(t, time.Minute, time.Hour, 30*time.Millisecond, 100,
		waitingOutTheWindow, everyHourOfTheRead)
	fixture.queueHolds(BacktestRunSpotScript, walkForwardRun(3))
	fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)

	ending := fixture.claimAndWaitForTheEnding(t)

	assert.Equal(t, "failed", ending.Status)
	assert.Equal(t, "超過時間上限", ending.FailureReason)
}

func TestBacktestRunnerStoresNothingForACancelledWalkForwardValidation(t *testing.T) {
	fixture := newBacktestRunUseCaseReading(t, time.Minute, time.Minute, time.Minute, 1, buyingThenSelling, everyHourOfTheRead)
	// The first window's progress write finds the run cancelled, so the second window never finishes.
	fixture.stillRunning = func(BacktestRun) bool { return false }
	fixture.queueHolds(BacktestRunSpotScript, walkForwardRun(3))
	fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)

	fixture.claim(t)

	require.Eventually(t, fixture.runnerHasEnded, 5*time.Second, 5*time.Millisecond)
	for _, write := range fixture.writtenSoFar() {
		assert.Equal(t, "running", write.Status)
	}
}
