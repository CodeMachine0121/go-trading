package yaegi

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

func TestIndicatorScriptProxy_ReplayReportsEveryBarAsItIsComputed(t *testing.T) {
	progress := indicator.NewMockReplayProgressSink(t)
	reportsMutex := sync.Mutex{}
	completedCounts := []int{}
	progress.EXPECT().ReplayAdvanced(mock.Anything, 50).
		Run(func(completedBarCount int, _ int) {
			reportsMutex.Lock()
			defer reportsMutex.Unlock()
			completedCounts = append(completedCounts, completedBarCount)
		}).Times(50)

	perCandleIndicatorValues, err := spotIndicatorScriptProxy(2*time.Second).ExecuteForEachCandle(
		t.Context(), candleCountScript, resultTypeOf(t, "float"),
		candlesWithClosePrices(make([]float64, 50)...), noStrategyScriptParameters(t), progress)

	require.NoError(t, err)
	require.Len(t, perCandleIndicatorValues, 50)
	assert.Equal(t, []float64{50}, perCandleIndicatorValues[49]["seen"].Numbers)
	reportsMutex.Lock()
	defer reportsMutex.Unlock()
	for index, completedCount := range completedCounts {
		assert.Equal(t, index+1, completedCount)
	}
}

func TestContractIndicatorScriptProxy_ReplayAnsweredForFewerBarsThanItWasGivenFails(t *testing.T) {
	isolation := isolationWith(2 * time.Second)
	isolation.WorkerEnvironment = []string{shortAnswerRoleVariable + "=1"}

	testCases := []struct {
		name   string
		replay func() (int, error)
	}{
		{name: "a spot replay", replay: func() (int, error) {
			perCandleIndicatorValues, err := NewIndicatorScriptProxy(isolation).ExecuteForEachCandle(
				t.Context(), candleCountScript, resultTypeOf(t, "float"),
				candlesWithClosePrices(100, 110, 120), noStrategyScriptParameters(t), nil)
			return len(perCandleIndicatorValues), err
		}},
		{name: "a contract replay", replay: func() (int, error) {
			perCandleIndicatorValues, err := NewContractIndicatorScriptProxy(isolation).ExecuteForEachCandle(
				t.Context(), averageCloseOfContractBarsScript, resultTypeOf(t, "float"),
				contractBarsWithClosePrices(100, 110, 120), noStrategyScriptParameters(t), nil)
			return len(perCandleIndicatorValues), err
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			answeredCount, err := testCase.replay()

			require.ErrorIs(t, err, strategyscript.ErrIndicatorScriptFailed)
			assert.Contains(t, err.Error(), "交回 1 根的結果，應有 3 根")
			assert.Zero(t, answeredCount)
		})
	}
}
