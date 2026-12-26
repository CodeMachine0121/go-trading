package service_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
)

// endedPortfolioRun claims one queued portfolio run and reports how it ended and what it stored.
func endedPortfolioRun(
	t *testing.T, request dto.BacktestRunRequestDto, closes map[string][]int64, timeAllowance time.Duration, replay scriptReplay,
) (entities.BacktestRun, *entities.BacktestRunResult) {
	t.Helper()
	writes, stored := portfolioRunWrites(t, request, closes, timeAllowance, replay)

	return writes[len(writes)-1], stored
}

// portfolioRunWrites is endedPortfolioRun with every write along the way, the ending last; progress is written every 100 bars.
func portfolioRunWrites(
	t *testing.T, request dto.BacktestRunRequestDto, closes map[string][]int64, timeAllowance time.Duration, replay scriptReplay,
) ([]entities.BacktestRun, *entities.BacktestRunResult) {
	t.Helper()
	controller := gomock.NewController(t)
	now := func() time.Time { return backtestRunServiceNow }
	transactionRepository := backtest.NewMockTransactionRepository(controller)
	transactionRepository.EXPECT().Atomically(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
			return work(executionContext)
		}).AnyTimes()
	queued := claimedBacktestRun(vo.BacktestRunSpotScript, request, vo.BacktestRunQueued)
	runRepository := mocks.NewMockIBacktestRunRepository(controller)
	runRepository.EXPECT().LockOldestQueued(gomock.Any()).Return(queued, true, nil)
	runRepository.EXPECT().SaveClaim(gomock.Any(), gomock.Any()).Return(nil)
	writesMutex, writes := sync.Mutex{}, make([]entities.BacktestRun, 0)
	runRepository.EXPECT().UpdateIfRunning(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, write entities.BacktestRun) (bool, error) {
			writesMutex.Lock()
			defer writesMutex.Unlock()
			writes = append(writes, write)
			return true, nil
		}).AnyTimes()
	var stored *entities.BacktestRunResult
	resultRepository := mocks.NewMockIBacktestRunResultRepository(controller)
	resultRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, result entities.BacktestRunResult) error {
			stored = &result
			return nil
		}).AnyTimes()
	portfolioService := newPortfolioService(t, closes, portfolioSymbolRepository(t, nil, nil), replay)
	backtestRunService := service.NewBacktestRunService(runRepository, resultRepository, transactionRepository, now, testsupport.NeverSleeps(t),
		nil, nil, nil, nil, portfolioService, domains.NewBacktestRunAdmissionDomain(3), "replica-a",
		timeAllowance, timeAllowance, 100, time.Minute)

	claimed, claimError := backtestRunService.ClaimAndRun(t.Context())
	require.NoError(t, claimError)
	require.True(t, claimed)
	require.Eventually(t, func() bool { return backtestRunService.RunningCount() == 0 }, 5*time.Second, 5*time.Millisecond)
	writesMutex.Lock()
	defer writesMutex.Unlock()

	require.NotEmpty(t, writes)

	return writes, stored
}

func TestAPortfolioIsOneRun(t *testing.T) {
	ending, stored := endedPortfolioRun(
		t, scriptPortfolioRun("0050", "2330", "2454"), portfolioCloses, time.Minute, buyingAndHolding)

	assert.Equal(t, "succeeded", ending.Status, ending.FailureReason)
	require.NotNil(t, ending.TotalReturnRate)
	assert.InDelta(t, 0.12, *ending.TotalReturnRate, 1e-12)
	require.NotNil(t, stored)
	assert.Equal(t, claimedBacktestRunID, stored.BacktestRunID)
	require.NotNil(t, stored.SpotResult)
	assert.Len(t, stored.SpotResult.SymbolResults, 3)
}

func TestAShorterSymbolStillWritesItsProgress(t *testing.T) {
	barCounts := map[float64]int{100: 1000, 200: 400}
	reportingEveryBar := func(
		executionContext context.Context, kCandles []kcandle.KCandleVo, progress indicator.IReplayProgressSink,
	) ([]map[string]indicator.IndicatorValueVo, error) {
		barCount := barCounts[kCandles[0].Close]
		for completed := 1; completed <= barCount; completed++ {
			progress.ReplayAdvanced(completed, barCount)
		}

		return buyingAndHolding(executionContext, kCandles, nil)
	}

	writes, _ := portfolioRunWrites(t, scriptPortfolioRun("0050", "2330"),
		map[string][]int64{"0050": {100, 100}, "2330": {200, 200}}, time.Minute, reportingEveryBar)

	percents := make([]int, 0)
	for _, write := range writes[:len(writes)-1] {
		// The second symbol counts out of 800, the first out of 2000.
		if write.TotalBarCount == 800 {
			percents = append(percents, write.CompletedBarCount*100/write.TotalBarCount)
		}
	}
	assert.Equal(t, []int{50, 62, 75, 87, 100}, percents)
}

func TestAPortfolioThatCannotFinishLeavesItsReasonAndNoReport(t *testing.T) {
	testCases := []struct {
		name           string
		closes         map[string][]int64
		timeAllowance  time.Duration
		replay         scriptReplay
		expectedReason string
	}{
		{"one symbol has no candles", map[string][]int64{"0050": {100, 100}, "2330": {100, 100}}, time.Minute, buyingAndHolding, "2454"},
		{"running past the time allowance", portfolioCloses, 20 * time.Millisecond,
			func(executionContext context.Context, _ []kcandle.KCandleVo, _ indicator.IReplayProgressSink) ([]map[string]indicator.IndicatorValueVo, error) {
				<-executionContext.Done()
				return nil, errors.New("stopped")
			}, "超過時間上限"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ending, stored := endedPortfolioRun(
				t, scriptPortfolioRun("0050", "2330", "2454"), testCase.closes, testCase.timeAllowance, testCase.replay)

			assert.Equal(t, "failed", ending.Status)
			assert.Contains(t, ending.FailureReason, testCase.expectedReason)
			assert.Nil(t, stored)
		})
	}
}
