package application_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
)

var walkForwardStretchStart = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

// dailyBacktestRequestDto replays daily bars over so many whole days from 2025-01-01.
func dailyBacktestRequestDto(dayCount int) backtest.BacktestRequestDto {
	requestDto := backtestRequestDto()
	requestDto.AggregationInterval = "1d"
	requestDto.StartTime = walkForwardStretchStart
	requestDto.EndTime = walkForwardStretchStart.AddDate(0, 0, dayCount).Add(-time.Nanosecond)

	return requestDto
}

func walkingForward(tuningDays int, validationDays int, metric string) *backtest.WalkForwardValidationDto {
	return &backtest.WalkForwardValidationDto{TuningStretchDays: tuningDays, ValidationStretchDays: validationDays, SelectionMetric: metric}
}

func TestSubmitBacktestWithAWalkForwardValidation(t *testing.T) {
	t.Run("a year is queued at once as one run cut into six windows", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		saved := fixture.runQueue.acceptsOneRun(0)

		runDto, err := fixture.backtestApplication.SubmitBacktest(t.Context(), backtestViewerID, carryingALookback(t),
			dailyBacktestRequestDto(365), sweeping(sweepingValues("stopLossPercentage", 1, 2)), walkingForward(180, 30, ""), nil)

		require.NoError(t, err)
		assert.Equal(t, "queued", runDto.Status)
		require.NotNil(t, runDto.WalkForwardValidation)
		assert.Equal(t, backtest.WalkForwardValidationDescriptionDto{
			TuningStretchDays: 180, ValidationStretchDays: 30, SelectionMetric: "totalReturnRate", WindowCount: 6,
		}, *runDto.WalkForwardValidation)
		require.NotNil(t, saved.Request.WalkForwardValidation)
		assert.Equal(t, 180, saved.Request.WalkForwardValidation.TuningStretchDays)
		require.NotNil(t, saved.Request.ParameterSweep)
	})

	t.Run("24 windows of 4 cells are within the caps", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		saved := fixture.runQueue.acceptsOneRun(0)

		runDto, err := fixture.backtestApplication.SubmitBacktest(t.Context(), backtestViewerID, carryingALookback(t),
			dailyBacktestRequestDto(25), sweeping(sweepingValues("stopLossPercentage", 1, 2, 3, 4)), walkingForward(1, 1, ""), nil)

		require.NoError(t, err)
		assert.Equal(t, 24, runDto.WalkForwardValidation.WindowCount)
		assert.NotNil(t, saved.Request.WalkForwardValidation)
	})

	t.Run("4 windows of 25 cells reach the trial cap exactly and are queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		saved := fixture.runQueue.acceptsOneRun(0)

		runDto, err := fixture.backtestApplication.SubmitBacktest(t.Context(), backtestViewerID, carryingALookback(t),
			dailyBacktestRequestDto(5), sweeping(sweepingRange("stopLossPercentage", "", 1, 25, 1)), walkingForward(1, 1, ""), nil)

		require.NoError(t, err)
		assert.Equal(t, 4, runDto.WalkForwardValidation.WindowCount)
		assert.Equal(t, 25, runDto.ParameterSweep.CellCount)
		assert.NotNil(t, saved.Request.WalkForwardValidation)
	})

	t.Run("refused once the owner's places are all taken, as any backtest is", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.runQueue.refusesAtTheLimit()

		_, err := fixture.backtestApplication.SubmitBacktest(t.Context(), backtestViewerID, carryingALookback(t),
			dailyBacktestRequestDto(365), sweeping(sweepingValues("stopLossPercentage", 1, 2)), walkingForward(180, 30, ""), nil)

		ownerActiveLimit, limitReached := domains.BacktestRunOwnerLimit(err)
		require.True(t, limitReached)
		assert.Equal(t, backtestRunOwnerActiveLimit, ownerActiveLimit)
	})

	withValidationStart := dailyBacktestRequestDto(365)
	withValidationStart.ValidationStartTime = walkForwardStretchStart.AddDate(0, 6, 0)
	endingBeforeItStarts := dailyBacktestRequestDto(365)
	endingBeforeItStarts.EndTime = walkForwardStretchStart.Add(-time.Hour)
	refusals := []struct {
		name            string
		requestDto      backtest.BacktestRequestDto
		sweep           *backtest.ParameterSweepDto
		walkForward     *backtest.WalkForwardValidationDto
		expectedError   error
		expectedReasons []string
	}{
		{name: "no window fits", requestDto: dailyBacktestRequestDto(200),
			sweep: sweeping(sweepingValues("stopLossPercentage", 1, 2)), walkForward: walkingForward(180, 30, ""),
			expectedError: domains.ErrWalkForwardValidationInvalid, expectedReasons: []string{"放不下任何一個窗格"}},
		{name: "a validation stretch of zero days", requestDto: dailyBacktestRequestDto(365),
			sweep: sweeping(sweepingValues("stopLossPercentage", 1, 2)), walkForward: walkingForward(180, 0, ""),
			expectedError: domains.ErrWalkForwardValidationInvalid, expectedReasons: []string{"驗證段長度要是正整數天"}},
		{name: "a validation start as well", requestDto: withValidationStart,
			sweep: sweeping(sweepingValues("stopLossPercentage", 1, 2)), walkForward: walkingForward(180, 30, ""),
			expectedError: domains.ErrWalkForwardValidationInvalid, expectedReasons: []string{"不能再指定驗證起點"}},
		{name: "a selection metric not on the list", requestDto: dailyBacktestRequestDto(365),
			sweep: sweeping(sweepingValues("stopLossPercentage", 1, 2)), walkForward: walkingForward(180, 30, "sharpeRatio"),
			expectedError:   domains.ErrWalkForwardValidationInvalid,
			expectedReasons: []string{"totalReturnRate", "maximumDrawdown", "winRate"}},
		{name: "no sweep", requestDto: dailyBacktestRequestDto(365), walkForward: walkingForward(180, 30, ""),
			expectedError: domains.ErrWalkForwardValidationInvalid, expectedReasons: []string{"掃描軸"}},
		{name: "25 windows", requestDto: dailyBacktestRequestDto(26),
			sweep: sweeping(sweepingValues("stopLossPercentage", 1, 2, 3, 4)), walkForward: walkingForward(1, 1, ""),
			expectedError: domains.ErrWalkForwardValidationInvalid, expectedReasons: []string{"最多 24 個窗格", "這次是 25 個"}},
		{name: "more trials than one full sweep", requestDto: dailyBacktestRequestDto(6),
			sweep: sweeping(sweepingRange("stopLossPercentage", "", 1, 25, 1)), walkForward: walkingForward(1, 1, ""),
			expectedError: domains.ErrWalkForwardValidationInvalid, expectedReasons: []string{"試算最多 100 次", "這次是 125 次"}},
		{name: "a stretch ending before it starts is the plain backtest refusal", requestDto: endingBeforeItStarts,
			sweep: sweeping(sweepingValues("stopLossPercentage", 1, 2)), walkForward: walkingForward(180, 30, ""),
			expectedError: domains.ErrBacktestValidation},
		{name: "a bad sweep is the sweep's refusal", requestDto: dailyBacktestRequestDto(365),
			sweep: sweeping(sweepingRange("stopLossPercentage", "", 30, 10, 1)), walkForward: walkingForward(180, 30, ""),
			expectedError: domains.ErrParameterSweepInvalid, expectedReasons: []string{"起點不能大於終點"}},
	}
	for _, refusal := range refusals {
		t.Run("refused and nothing queued: "+refusal.name, func(t *testing.T) {
			fixture := newContractBacktestUnderTest(t)
			fixture.runQueue.queuesNothing()

			_, err := fixture.backtestApplication.SubmitBacktest(t.Context(), backtestViewerID, carryingALookback(t),
				refusal.requestDto, refusal.sweep, refusal.walkForward, nil)

			require.ErrorIs(t, err, refusal.expectedError)
			if !errors.Is(refusal.expectedError, domains.ErrWalkForwardValidationInvalid) {
				assert.NotErrorIs(t, err, domains.ErrWalkForwardValidationInvalid)
			}
			for _, expectedReason := range refusal.expectedReasons {
				assert.Contains(t, err.Error(), expectedReason)
			}
		})
	}
}

func TestSubmitContractBacktestWithAWalkForwardValidation(t *testing.T) {
	dailyContractRequestDto := func(dayCount int) backtest.ContractBacktestRequestDto {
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

		runDto, err := fixture.backtestApplication.SubmitContractBacktest(t.Context(), backtestViewerID,
			namingStrategyScript(t, contractReplayScriptID), dailyContractRequestDto(210),
			sweeping(sweepingValues("leverage", 2, 3)), walkingForward(180, 30, "maximumDrawdown"))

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

		_, err := fixture.backtestApplication.SubmitContractBacktest(t.Context(), backtestViewerID,
			namingStrategyScript(t, contractReplayScriptID), dailyContractRequestDto(200),
			sweeping(sweepingValues("leverage", 2, 3)), walkingForward(180, 30, ""))

		require.ErrorIs(t, err, domains.ErrWalkForwardValidationInvalid)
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
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractReplayTradingStrategyID).
			Return(aContractTradingStrategy("contractKCandle"), nil)
		for range 2 {
			fixture.expectTheSymbolIsSpecified()
		}
		fixture.runQueue.acceptsOneRun(0)

		runDto, err := fixture.tradingStrategyBacktestApplication.SubmitContractTradingStrategyBacktest(
			t.Context(), backtestViewerID, contractReplayTradingStrategyID, contractRequest,
			sweeping(sweepingValues("stopLossPercentage", 1, 2)), walkingForward(1, 1, "winRate"))

		require.NoError(t, err)
		require.NotNil(t, runDto.WalkForwardValidation)
		assert.Equal(t, 2, runDto.WalkForwardValidation.WindowCount)
	})

	t.Run("a contract trading strategy is refused and nothing queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractReplayTradingStrategyID).
			Return(aContractTradingStrategy("contractKCandle"), nil)
		for range 2 {
			fixture.expectTheSymbolIsSpecified()
		}
		fixture.runQueue.queuesNothing()

		_, err := fixture.tradingStrategyBacktestApplication.SubmitContractTradingStrategyBacktest(
			t.Context(), backtestViewerID, contractReplayTradingStrategyID, contractRequest,
			sweeping(sweepingValues("stopLossPercentage", 1, 2)), walkingForward(3, 1, ""))

		require.ErrorIs(t, err, domains.ErrWalkForwardValidationInvalid)
		assert.Contains(t, err.Error(), "放不下任何一個窗格")
	})

	t.Run("a spot trading strategy is queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractReplayTradingStrategyID).
			Return(spotTradingStrategy, nil)
		saved := fixture.runQueue.acceptsOneRun(0)

		runDto, err := fixture.tradingStrategyBacktestApplication.SubmitTradingStrategyBacktest(
			t.Context(), backtestViewerID, contractReplayTradingStrategyID, spotRequest,
			sweeping(sweepingValues("stopLossPercentage", 1, 2)), walkingForward(1, 1, ""), nil)

		require.NoError(t, err)
		assert.Equal(t, 2, runDto.WalkForwardValidation.WindowCount)
		require.NotNil(t, saved.Request.SpotTradingStrategy)
		assert.NotNil(t, saved.Request.WalkForwardValidation)
	})

	t.Run("a spot trading strategy is refused and nothing queued", func(t *testing.T) {
		fixture := newContractBacktestUnderTest(t)
		fixture.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), contractReplayTradingStrategyID).
			Return(spotTradingStrategy, nil)
		fixture.runQueue.queuesNothing()

		_, err := fixture.tradingStrategyBacktestApplication.SubmitTradingStrategyBacktest(
			t.Context(), backtestViewerID, contractReplayTradingStrategyID, spotRequest,
			sweeping(sweepingValues("stopLossPercentage", 1, 2)), walkingForward(1, 1, "sharpeRatio"), nil)

		require.ErrorIs(t, err, domains.ErrWalkForwardValidationInvalid)
	})
}
