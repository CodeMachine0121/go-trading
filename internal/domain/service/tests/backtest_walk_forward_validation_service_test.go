package service_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/tradingsymboltest"
)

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
) ([]map[string]vo.IndicatorValueVo, error)

type walkForwardServiceUnderTest struct {
	walkForwardService *service.BacktestWalkForwardValidationService
	replaysMutex       sync.Mutex
	replays            []walkForwardReplay
}

func newWalkForwardServiceUnderTest(t *testing.T, script walkForwardScript) *walkForwardServiceUnderTest {
	t.Helper()
	controller := gomock.NewController(t)
	clockProxy := mocks.NewMockIClockProxy(controller)
	clockProxy.EXPECT().Now().Return(backtestRunServiceNow).AnyTimes()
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
	fixture := &walkForwardServiceUnderTest{}
	indicatorScriptProxy := mocks.NewMockIIndicatorScriptProxy(controller)
	indicatorScriptProxy.EXPECT().
		ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			executionContext context.Context, _ string, _ strategyscript.IndicatorResultTypeDomain,
			kCandles []kcandle.KCandleVo, parameters strategyscript.StrategyScriptParametersDomain, _ domaininterface.IReplayProgressSink,
		) ([]map[string]vo.IndicatorValueVo, error) {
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
		}).AnyTimes()

	backtestService := service.NewBacktestService(kCandleRepository, indicatorScriptProxy, clockProxy,
		tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), 1000, 0)
	fixture.walkForwardService = service.NewBacktestWalkForwardValidationService(
		service.NewBacktestParameterSweepService(backtestService, newContractBacktestServiceUnderTest(t, func(contractBacktestServiceMocks) {}), 100),
		clockProxy, 100)

	return fixture
}

func (fixture *walkForwardServiceUnderTest) replaysSoFar() []walkForwardReplay {
	fixture.replaysMutex.Lock()
	defer fixture.replaysMutex.Unlock()

	return append([]walkForwardReplay{}, fixture.replays...)
}

// holdingForThreshold buys on the first traded bar and sells after as many bars as the threshold's tens (10 → 1, 20 → 2); 30 never trades.
func holdingForThreshold(_ context.Context, threshold float64, kCandles []kcandle.KCandleVo) ([]map[string]vo.IndicatorValueVo, error) {
	perBar := make([]map[string]vo.IndicatorValueVo, 0, len(kCandles))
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
		perBar = append(perBar, map[string]vo.IndicatorValueVo{position.SignalIndicatorKey: {Signal: signal}})
	}

	return perBar, nil
}

// walkForwardSpotScript sweeps the threshold over the four-day stretch, two-day tuning, one-day validation.
func walkForwardSpotScript(thresholds ...int64) dto.BacktestRunRequestDto {
	request := dto.BacktestRequestDto{
		Symbol: "BTCUSDT", AggregationInterval: "1h",
		StartTime: walkForwardFirstDay, EndTime: walkForwardFirstDay.AddDate(0, 0, 4).Add(-time.Nanosecond),
		Script: "the script", InitialCapital: decimal.NewFromInt(10000), PositionSizingMode: "allIn",
		Parameters:            []strategyscript.StrategyScriptParameterWriteDto{{Name: "門檻", Kind: "number", DefaultValue: 10}},
		DefaultWarmupBarCount: walkForwardWarmupBarCount,
	}

	return dto.BacktestRunRequestDto{
		SpotScript:            &request,
		ParameterSweep:        &dto.ParameterSweepDto{Axes: []dto.ParameterSweepAxisDto{sweepAxisListing("strategyScriptParameter", "門檻", thresholds...)}},
		WalkForwardValidation: &dto.WalkForwardValidationDto{TuningStretchDays: 2, ValidationStretchDays: 1},
	}
}

func walkForwardRequest(run dto.BacktestRunRequestDto) dto.WalkForwardValidationRequestDto {
	return dto.WalkForwardValidationRequestDto{
		Kind: "spotScript", Request: run, SubmittedAt: backtestRunServiceNow, TimeAllowance: time.Minute,
	}
}

func TestWalkForwardValidationChoosesOnTuningAndReplaysTheChoiceOnValidation(t *testing.T) {
	fixture := newWalkForwardServiceUnderTest(t, holdingForThreshold)
	controller := gomock.NewController(t)
	progress := mocks.NewMockIReplayProgressSink(controller)
	gomock.InOrder(progress.EXPECT().ReplayAdvanced(1, 2), progress.EXPECT().ReplayAdvanced(2, 2))

	resultDto, err := fixture.walkForwardService.RunWalkForwardValidation(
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
		validation                 dto.WalkForwardValidationDto
		expectedWindowCount        int
		expectedTuningBarCount     int
		expectedValidationBarCount int
	}{
		{name: "daily bars over a year", aggregationInterval: "1d", barLength: 24 * time.Hour, dayCount: 365,
			validation:          dto.WalkForwardValidationDto{TuningStretchDays: 180, ValidationStretchDays: 30},
			expectedWindowCount: 6, expectedTuningBarCount: 180, expectedValidationBarCount: 30},
		{name: "the shortest validation stretch daily bars can replay", aggregationInterval: "1d", barLength: 24 * time.Hour, dayCount: 31,
			validation:          dto.WalkForwardValidationDto{TuningStretchDays: 20, ValidationStretchDays: 2},
			expectedWindowCount: 5, expectedTuningBarCount: 20, expectedValidationBarCount: 2},
		{name: "four-hour bars over one-day validation stretches", aggregationInterval: "4h", barLength: 4 * time.Hour, dayCount: 4,
			validation:          dto.WalkForwardValidationDto{TuningStretchDays: 2, ValidationStretchDays: 1},
			expectedWindowCount: 2, expectedTuningBarCount: 12, expectedValidationBarCount: 6},
		{name: "hourly bars over one-day validation stretches", aggregationInterval: "1h", barLength: time.Hour, dayCount: 4,
			validation:          dto.WalkForwardValidationDto{TuningStretchDays: 2, ValidationStretchDays: 1},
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

			resultDto, err := fixture.walkForwardService.RunWalkForwardValidation(t.Context(), walkForwardRequest(request), nil)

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

	resultDto, err := fixture.walkForwardService.RunWalkForwardValidation(t.Context(), walkForwardRequest(request), nil)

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

	resultDto, err := fixture.walkForwardService.RunWalkForwardValidation(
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
	) ([]map[string]vo.IndicatorValueVo, error) {
		if time.Unix(kCandles[walkForwardWarmupBarCount].OpenTimeUnixSeconds, 0).UTC().Equal(secondValidationStart) {
			return nil, errors.New("腳本在第 7 根 K 線出錯")
		}
		return holdingForThreshold(executionContext, threshold, kCandles)
	})

	resultDto, err := fixture.walkForwardService.RunWalkForwardValidation(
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
	waitingOutTheReplay := func(executionContext context.Context, _ float64, _ []kcandle.KCandleVo) ([]map[string]vo.IndicatorValueVo, error) {
		<-executionContext.Done()
		return nil, executionContext.Err()
	}
	t.Run("a cancel", func(t *testing.T) {
		fixture := newWalkForwardServiceUnderTest(t, waitingOutTheReplay)
		cancelled, cancel := context.WithCancel(t.Context())
		time.AfterFunc(20*time.Millisecond, cancel)

		resultDto, err := fixture.walkForwardService.RunWalkForwardValidation(
			cancelled, walkForwardRequest(walkForwardSpotScript(10, 20)), nil)

		require.ErrorIs(t, err, context.Canceled)
		assert.NotErrorIs(t, err, domains.ErrBacktestTimeAllowanceSpent)
		assert.Nil(t, resultDto.Windows)
	})
	t.Run("the allowance running out", func(t *testing.T) {
		fixture := newWalkForwardServiceUnderTest(t, waitingOutTheReplay)
		requestDto := walkForwardRequest(walkForwardSpotScript(10, 20))
		requestDto.TimeAllowance = 20 * time.Millisecond

		resultDto, err := fixture.walkForwardService.RunWalkForwardValidation(t.Context(), requestDto, nil)

		require.ErrorIs(t, err, domains.ErrBacktestTimeAllowanceSpent)
		assert.Nil(t, resultDto.Windows)
	})
	t.Run("the allowance running out on a validation stretch", func(t *testing.T) {
		started := time.Now()
		fixture := newWalkForwardServiceUnderTest(t, func(
			executionContext context.Context, threshold float64, kCandles []kcandle.KCandleVo,
		) ([]map[string]vo.IndicatorValueVo, error) {
			if time.Unix(kCandles[walkForwardWarmupBarCount].OpenTimeUnixSeconds, 0).UTC().Equal(walkForwardFirstDay.AddDate(0, 0, 2)) {
				return waitingOutTheReplay(executionContext, threshold, kCandles)
			}
			return holdingForThreshold(executionContext, threshold, kCandles)
		})
		requestDto := walkForwardRequest(walkForwardSpotScript(10, 20))
		requestDto.TimeAllowance = 200 * time.Millisecond

		_, err := fixture.walkForwardService.RunWalkForwardValidation(t.Context(), requestDto, nil)

		require.ErrorIs(t, err, domains.ErrBacktestTimeAllowanceSpent)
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
		request       dto.BacktestRunRequestDto
		expectedError error
	}{
		{name: "an unreadable walk-forward validation", request: withoutWalkForward, expectedError: domains.ErrWalkForwardValidationInvalid},
		{name: "an unreadable sweep axis", request: withUnreadableAxis, expectedError: domains.ErrParameterSweepInvalid},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newWalkForwardServiceUnderTest(t, holdingForThreshold)

			_, err := fixture.walkForwardService.RunWalkForwardValidation(t.Context(), walkForwardRequest(testCase.request), nil)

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
	endingTomorrow.SpotScript.StartTime = backtestRunServiceNow.Add(-24 * time.Hour)
	endingTomorrow.SpotScript.EndTime = backtestRunServiceNow.Add(48 * time.Hour)
	testCases := []struct {
		name          string
		request       dto.BacktestRunRequestDto
		expectedError error
		expectedPart  string
	}{
		{name: "accepted", request: walkForwardSpotScript(10, 20)},
		{name: "no sweep", request: withoutSweep, expectedError: domains.ErrWalkForwardValidationInvalid, expectedPart: "掃描軸"},
		{name: "an unreadable axis", request: withUnreadableAxis, expectedError: domains.ErrParameterSweepInvalid},
		{name: "more trials than the sweep's cell cap", request: tooManyTrials,
			expectedError: domains.ErrWalkForwardValidationInvalid, expectedPart: "這次是 102 次"},
		{name: "a stretch that ends in the future", request: endingTomorrow,
			expectedError: domains.ErrWalkForwardValidationInvalid, expectedPart: "放不下任何一個窗格"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newWalkForwardServiceUnderTest(t, holdingForThreshold)

			err := fixture.walkForwardService.ValidateWalkForwardValidation("spotScript", testCase.request)

			if testCase.expectedError == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, testCase.expectedError)
			assert.Contains(t, err.Error(), testCase.expectedPart)
		})
	}
}
