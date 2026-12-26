package service_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

func sweptSpotScriptRun(stopLossPercentages ...int64) dto.BacktestRunRequestDto {
	run := spotScriptRun()
	run.ParameterSweep = &dto.ParameterSweepDto{Axes: []dto.ParameterSweepAxisDto{
		sweepAxisListing("stopLossPercentage", "", stopLossPercentages...),
	}}

	return run
}

func TestBacktestRunnerStoresASweepsMatrixInPlaceOfAReport(t *testing.T) {
	fixture := newBacktestRunServiceUnderTest(t, time.Minute, 1, buyingThenSelling)
	fixture.queueHolds(vo.BacktestRunSpotScript, sweptSpotScriptRun(50, 60))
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
	assert.Nil(t, stored.ContractResult)
	require.NotNil(t, stored.ParameterSweepResult)
	require.Len(t, stored.ParameterSweepResult.Cells, 2)
	for _, cell := range stored.ParameterSweepResult.Cells {
		require.NotNil(t, cell.Summary)
		assert.InDelta(t, 0.1, cell.Summary.Spot.TotalReturnRate, 1e-9)
	}
	// Two cells of three bars each make six bars in all.
	assert.Equal(t, 6, ending.CompletedBarCount)
	assert.Equal(t, 6, ending.TotalBarCount)
}

func TestBacktestRunnerFailsASweepPastItsAllowanceWithNoMatrix(t *testing.T) {
	started := make(chan struct{})
	// The single-run allowance is long, so only the sweep's own allowance can end it.
	fixture := newBacktestRunServiceAllowing(t, time.Minute, time.Hour, 30*time.Millisecond, 1, waitingForTheEnd(started))
	fixture.queueHolds(vo.BacktestRunSpotScript, sweptSpotScriptRun(50, 60))
	fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)

	ending := fixture.claimAndWaitForTheEnding(t)

	assert.Equal(t, "failed", ending.Status)
	assert.Equal(t, "超過時間上限", ending.FailureReason)
}

func TestBacktestRunnerStoresNoMatrixForACancelledSweep(t *testing.T) {
	started := make(chan struct{})
	fixture := newBacktestRunServiceUnderTest(t, time.Minute, 1, waitingForTheEnd(started))
	fixture.stillRunning = func(entities.BacktestRun) bool { return false }
	fixture.queueHolds(vo.BacktestRunSpotScript, sweptSpotScriptRun(50, 60))
	fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Times(0)

	fixture.claim(t)

	require.Eventually(t, fixture.runnerHasEnded, 5*time.Second, 5*time.Millisecond)
	// The cancel already ended the run; the runner writes no ending of its own over it.
	for _, write := range fixture.writtenSoFar() {
		assert.Equal(t, "running", write.Status)
	}
}

func TestBacktestRunnerGivesASweepItsOwnAllowanceRatherThanASingleRuns(t *testing.T) {
	fixture := newBacktestRunServiceAllowing(t, time.Minute, 30*time.Millisecond, time.Minute, 1,
		func(executionContext context.Context, kCandles []kcandle.KCandleVo, progress domaininterface.IReplayProgressSink,
		) ([]map[string]vo.IndicatorValueVo, error) {
			time.Sleep(40 * time.Millisecond)
			return buyingThenSelling(executionContext, kCandles, progress)
		})
	fixture.queueHolds(vo.BacktestRunSpotScript, sweptSpotScriptRun(50, 60))
	fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)

	ending := fixture.claimAndWaitForTheEnding(t)

	assert.Equal(t, "succeeded", ending.Status)
}

func TestBacktestRunnerCompletesASweepWhoseCellsFail(t *testing.T) {
	testCases := []struct {
		name             string
		failingStopLoss  map[string]bool
		expectedFailures int
	}{
		{name: "some cells fail", failingStopLoss: map[string]bool{"60": true}, expectedFailures: 1},
		{name: "every cell fails", failingStopLoss: map[string]bool{"50": true, "60": true}, expectedFailures: 2},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			replayed := atomic.Int32{}
			fixture := newBacktestRunServiceUnderTest(t, time.Minute, 1, func(
				executionContext context.Context, kCandles []kcandle.KCandleVo, progress domaininterface.IReplayProgressSink,
			) ([]map[string]vo.IndicatorValueVo, error) {
				stopLoss := []string{"50", "60"}[replayed.Add(1)-1]
				if testCase.failingStopLoss[stopLoss] {
					return nil, errors.New("腳本在第 2 根 K 線出錯")
				}
				return buyingThenSelling(executionContext, kCandles, progress)
			})
			fixture.queueHolds(vo.BacktestRunSpotScript, sweptSpotScriptRun(50, 60))
			stored := entities.BacktestRunResult{}
			fixture.resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, result entities.BacktestRunResult) error {
					stored = result
					return nil
				})

			ending := fixture.claimAndWaitForTheEnding(t)

			assert.Equal(t, "succeeded", ending.Status)
			require.NotNil(t, stored.ParameterSweepResult)
			failures := 0
			for _, cell := range stored.ParameterSweepResult.Cells {
				if cell.FailureReason != "" {
					failures++
					assert.Contains(t, cell.FailureReason, "腳本在第 2 根 K 線出錯")
					assert.Nil(t, cell.Summary)
				}
			}
			assert.Equal(t, testCase.expectedFailures, failures)
		})
	}
}
