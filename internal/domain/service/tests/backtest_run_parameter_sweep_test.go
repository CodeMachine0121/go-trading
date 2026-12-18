package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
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
	fixture := newBacktestRunServiceUnderTest(t, 30*time.Millisecond, 1, waitingForTheEnd(started))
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
}
