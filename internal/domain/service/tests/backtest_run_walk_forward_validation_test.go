package service_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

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
func walkForwardRun(dayCount int) dto.BacktestRunRequestDto {
	run := spotScriptRun()
	run.SpotScript.StartTime = walkForwardRunFirstDay
	run.SpotScript.EndTime = walkForwardRunFirstDay.AddDate(0, 0, dayCount).Add(-time.Nanosecond)
	run.ParameterSweep = &dto.ParameterSweepDto{Axes: []dto.ParameterSweepAxisDto{sweepAxisListing("stopLossPercentage", "", 50)}}
	run.WalkForwardValidation = &dto.WalkForwardValidationDto{TuningStretchDays: 1, ValidationStretchDays: 1}

	return run
}

func TestBacktestRunnerStoresAWalkForwardValidationsWindowsInPlaceOfAReport(t *testing.T) {
	fixture := newBacktestRunServiceReading(t, time.Minute, time.Minute, time.Minute, 100, buyingThenSelling, everyHourOfTheRead)
	fixture.queueHolds(vo.BacktestRunSpotScript, walkForwardRun(3))
	stored := entities.BacktestRunResult{}
	fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, result entities.BacktestRunResult) error {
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
	assert.Equal(t, 100, domains.NewBacktestRunDomain(ending).ProgressPercent())
}

func TestBacktestRunnerCompletesAWalkForwardValidationWithNothingToChoose(t *testing.T) {
	holdingThroughout := func(
		_ context.Context, kCandles []kcandle.KCandleVo, _ domaininterface.IReplayProgressSink,
	) ([]map[string]vo.IndicatorValueVo, error) {
		perBar := make([]map[string]vo.IndicatorValueVo, 0, len(kCandles))
		for range kCandles {
			perBar = append(perBar, map[string]vo.IndicatorValueVo{position.SignalIndicatorKey: {Signal: position.SignalHold}})
		}
		return perBar, nil
	}
	fixture := newBacktestRunServiceReading(t, time.Minute, time.Minute, time.Minute, 100, holdingThroughout, everyHourOfTheRead)
	fixture.queueHolds(vo.BacktestRunSpotScript, walkForwardRun(4))
	stored := entities.BacktestRunResult{}
	fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, result entities.BacktestRunResult) error {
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
	assert.Nil(t, domains.NewBacktestRunDomain(ending).ToDto().WalkForwardValidation.WalkForwardEfficiency)
}

func TestBacktestRunnerWritesProgressByFinishedWindows(t *testing.T) {
	released := make(chan struct{})
	replayed := atomic.Int32{}
	// Each window replays its tuning day then its validation day; the seventh replay is the fourth window's tuning day.
	fixture := newBacktestRunServiceReading(t, time.Minute, time.Minute, time.Minute, 100, func(
		executionContext context.Context, kCandles []kcandle.KCandleVo, progress domaininterface.IReplayProgressSink,
	) ([]map[string]vo.IndicatorValueVo, error) {
		if replayed.Add(1) == 7 {
			<-released
		}
		return buyingThenSelling(executionContext, kCandles, progress)
	}, everyHourOfTheRead)
	fixture.queueHolds(vo.BacktestRunSpotScript, walkForwardRun(7))
	fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)

	fixture.claim(t)

	require.Eventually(t, func() bool { return replayed.Load() == 7 }, 5*time.Second, 5*time.Millisecond)
	writes := fixture.writtenSoFar()
	require.NotEmpty(t, writes)
	assert.Equal(t, 50, domains.NewBacktestRunDomain(writes[len(writes)-1]).ProgressPercent())
	close(released)
	require.Eventually(t, fixture.runnerHasEnded, 5*time.Second, 5*time.Millisecond)
	assert.Equal(t, "succeeded", fixture.lastWrite(t).Status)
}

// waitingOutTheWindow holds a replay until its context ends; a walk-forward validation's replays report no bars.
func waitingOutTheWindow(
	executionContext context.Context, _ []kcandle.KCandleVo, _ domaininterface.IReplayProgressSink,
) ([]map[string]vo.IndicatorValueVo, error) {
	<-executionContext.Done()

	return nil, executionContext.Err()
}

func TestBacktestRunnerFailsAWalkForwardValidationPastTheSweepAllowance(t *testing.T) {
	// The single-run allowance is long, so only the sweep's allowance, which a walk-forward validation shares, can end it.
	fixture := newBacktestRunServiceReading(t, time.Minute, time.Hour, 30*time.Millisecond, 100,
		waitingOutTheWindow, everyHourOfTheRead)
	fixture.queueHolds(vo.BacktestRunSpotScript, walkForwardRun(3))
	fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)

	ending := fixture.claimAndWaitForTheEnding(t)

	assert.Equal(t, "failed", ending.Status)
	assert.Equal(t, "超過時間上限", ending.FailureReason)
}

func TestBacktestRunnerStoresNothingForACancelledWalkForwardValidation(t *testing.T) {
	fixture := newBacktestRunServiceReading(t, time.Minute, time.Minute, time.Minute, 1, buyingThenSelling, everyHourOfTheRead)
	// The first window's progress write finds the run cancelled, so the second window never finishes.
	fixture.stillRunning = func(entities.BacktestRun) bool { return false }
	fixture.queueHolds(vo.BacktestRunSpotScript, walkForwardRun(3))
	fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)

	fixture.claim(t)

	require.Eventually(t, fixture.runnerHasEnded, 5*time.Second, 5*time.Millisecond)
	for _, write := range fixture.writtenSoFar() {
		assert.Equal(t, "running", write.Status)
	}
}
