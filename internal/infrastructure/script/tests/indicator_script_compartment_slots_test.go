package script_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/script"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

const spinsForeverScript = `
package main

import "indicator"

func Calculate(data []indicator.KCandle) map[string]float64 {
	total := 0.0
	for {
		total++
	}
	return map[string]float64{"never": total}
}
`

const panicsOnPurposeScript = `
package main

import "indicator"

func Calculate(data []indicator.KCandle) map[string]float64 {
	panic("boom")
}
`

func isolationWithSlots(executionTimeout time.Duration, slots *script.IndicatorScriptCompartmentSlots) script.IndicatorScriptIsolation {
	isolation := isolationWith(executionTimeout)
	isolation.CompartmentSlots = slots

	return isolation
}

func isolationWithWorkload(
	executionTimeout time.Duration,
	slots *script.IndicatorScriptCompartmentSlots,
	workload script.IndicatorScriptWorkload,
) script.IndicatorScriptIsolation {
	isolation := isolationWithSlots(executionTimeout, slots)
	isolation.Workload = workload

	return isolation
}

func calculateLastClosePrice(
	executionContext context.Context, t *testing.T, isolation script.IndicatorScriptIsolation,
) (float64, error) {
	indicatorValues, err := script.NewYaegiIndicatorScriptProxy(isolation).Execute(
		executionContext, lastClosePriceScript, resultTypeOf(t, "float"),
		candlesWithClosePrices(100, 110, 120), noStrategyScriptParameters(t))
	if err != nil {
		return 0, err
	}

	return numberOf(indicatorValues, "close"), nil
}

// occupyWorkloads fills slots with the specified workloads using scripts that never end and waits until a probe of probeWorkload reports busy.
func occupyWorkloads(
	t *testing.T,
	slots *script.IndicatorScriptCompartmentSlots,
	holderWorkloads []script.IndicatorScriptWorkload,
	probeWorkload script.IndicatorScriptWorkload,
) []func() {
	t.Helper()
	leaves := make([]func(), 0, len(holderWorkloads))
	for _, workload := range holderWorkloads {
		holderContext, leave := context.WithCancel(t.Context())
		holderEnded := make(chan struct{})
		go func(holderWorkload script.IndicatorScriptWorkload) {
			defer close(holderEnded)
			_, _ = script.NewYaegiIndicatorScriptProxy(isolationWithWorkload(time.Minute, slots, holderWorkload)).Execute(
				holderContext, spinsForeverScript, resultTypeOf(t, "float"),
				candlesWithClosePrices(100), noStrategyScriptParameters(t))
		}(workload)
		leaves = append(leaves, func() {
			leave()
			<-holderEnded
		})
	}
	t.Cleanup(func() {
		for _, leave := range leaves {
			leave()
		}
	})

	// A probe that finds the share taken proves the holders have claimed every slot in it.
	occupiedBy := time.Now().Add(10 * time.Second)
	for time.Now().Before(occupiedBy) {
		probeContext, stopProbing := context.WithTimeout(t.Context(), 20*time.Millisecond)
		_, probeError := calculateLastClosePrice(probeContext, t, isolationWithWorkload(time.Minute, slots, probeWorkload))
		stopProbing()
		if errors.Is(probeError, domains.ErrIndicatorScriptCompartmentsBusy) {
			return leaves
		}
	}

	t.Fatal("the holders never took every slot")
	return nil
}

// occupyEverySlot fills all slots with scripts that never end; each returned function ends one of them and returns once its slot is back.
func occupyEverySlot(t *testing.T, slots *script.IndicatorScriptCompartmentSlots, capacity int) []func() {
	t.Helper()
	workloads := make([]script.IndicatorScriptWorkload, capacity)
	for index := range workloads {
		workloads[index] = script.InteractiveIndicatorScriptWorkload
	}
	return occupyWorkloads(t, slots, workloads, script.InteractiveIndicatorScriptWorkload)
}

func TestCompartmentSlotsLetACalculationStartWhileASlotIsFree(t *testing.T) {
	testCases := []struct {
		name          string
		occupiedCount int
	}{
		{name: "nothing else running", occupiedCount: 0},
		{name: "one of two slots taken", occupiedCount: 1},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			slots := script.NewIndicatorScriptCompartmentSlots(2, 0)
			if testCase.occupiedCount > 0 {
				// Filling both and freeing one leaves exactly one taken.
				occupyEverySlot(t, slots, 2)[0]()
			}

			// The holder never ends, so finishing within this deadline means nothing waited for it.
			callerContext, giveUp := context.WithTimeout(t.Context(), 5*time.Second)
			defer giveUp()
			closePrice, err := calculateLastClosePrice(callerContext, t, isolationWithSlots(time.Minute, slots))

			require.NoError(t, err)
			assert.Equal(t, 120.0, closePrice)
		})
	}
}

func TestCompartmentSlotsMakeACalculationWaitForAFreedSlot(t *testing.T) {
	slots := script.NewIndicatorScriptCompartmentSlots(1, 0)
	leave := occupyEverySlot(t, slots, 1)[0]
	time.AfterFunc(300*time.Millisecond, leave)

	closePrice, err := calculateLastClosePrice(t.Context(), t, isolationWithSlots(time.Minute, slots))

	require.NoError(t, err)
	assert.Equal(t, 120.0, closePrice)
}

func TestCompartmentSlotsReportBusyWhenTheCallerStopsWaiting(t *testing.T) {
	slots := script.NewIndicatorScriptCompartmentSlots(1, 0)
	occupyEverySlot(t, slots, 1)

	callerContext, giveUp := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer giveUp()
	startedAt := time.Now()
	_, err := calculateLastClosePrice(callerContext, t, isolationWithSlots(time.Minute, slots))

	require.ErrorIs(t, err, domains.ErrIndicatorScriptCompartmentsBusy)
	assert.NotErrorIs(t, err, strategyscript.ErrIndicatorScriptFailed)
	assert.Contains(t, err.Error(), "算式隔間目前全數忙碌中，請稍後再試")
	waited := time.Since(startedAt)
	assert.GreaterOrEqual(t, waited, 200*time.Millisecond)
	assert.Less(t, waited, 2*time.Second)
}

func TestCompartmentSlotsAreReturnedHoweverACalculationEnds(t *testing.T) {
	testCases := []struct {
		name          string
		endPrevious   func(t *testing.T, slots *script.IndicatorScriptCompartmentSlots) error
		expectedError error
	}{
		{
			name: "the script failed on purpose",
			endPrevious: func(t *testing.T, slots *script.IndicatorScriptCompartmentSlots) error {
				_, err := script.NewYaegiIndicatorScriptProxy(isolationWithSlots(time.Minute, slots)).Execute(
					t.Context(), panicsOnPurposeScript, resultTypeOf(t, "float"),
					candlesWithClosePrices(100), noStrategyScriptParameters(t))
				return err
			},
			expectedError: strategyscript.ErrIndicatorScriptFailed,
		},
		{
			name: "the script ran out of time",
			endPrevious: func(t *testing.T, slots *script.IndicatorScriptCompartmentSlots) error {
				_, err := script.NewYaegiIndicatorScriptProxy(isolationWithSlots(300*time.Millisecond, slots)).Execute(
					t.Context(), spinsForeverScript, resultTypeOf(t, "float"),
					candlesWithClosePrices(100), noStrategyScriptParameters(t))
				return err
			},
			expectedError: strategyscript.ErrIndicatorScriptFailed,
		},
		{
			name: "the caller left mid-run",
			endPrevious: func(t *testing.T, slots *script.IndicatorScriptCompartmentSlots) error {
				callerContext, leave := context.WithTimeout(t.Context(), 300*time.Millisecond)
				defer leave()
				_, err := script.NewYaegiIndicatorScriptProxy(isolationWithSlots(time.Minute, slots)).Execute(
					callerContext, spinsForeverScript, resultTypeOf(t, "float"),
					candlesWithClosePrices(100), noStrategyScriptParameters(t))
				return err
			},
			expectedError: strategyscript.ErrIndicatorScriptFailed,
		},
		{
			name: "the caller left while queueing",
			endPrevious: func(t *testing.T, slots *script.IndicatorScriptCompartmentSlots) error {
				leaveHolder := occupyEverySlot(t, slots, 1)[0]
				defer leaveHolder()
				callerContext, leave := context.WithTimeout(t.Context(), 100*time.Millisecond)
				defer leave()
				_, err := calculateLastClosePrice(callerContext, t, isolationWithSlots(time.Minute, slots))
				return err
			},
			expectedError: domains.ErrIndicatorScriptCompartmentsBusy,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			slots := script.NewIndicatorScriptCompartmentSlots(1, 0)
			require.ErrorIs(t, testCase.endPrevious(t, slots), testCase.expectedError)

			callerContext, giveUp := context.WithTimeout(t.Context(), 5*time.Second)
			defer giveUp()
			closePrice, err := calculateLastClosePrice(callerContext, t, isolationWithSlots(time.Minute, slots))

			require.NoError(t, err)
			assert.Equal(t, 120.0, closePrice)
		})
	}
}

func TestCompartmentSlotsServeStrategyBotRoundsFirst(t *testing.T) {
	testCases := []struct {
		name                  string
		earlierWorkload       script.IndicatorScriptWorkload
		laterWorkload         script.IndicatorScriptWorkload
		expectedFirstFinisher string
	}{
		{
			name:                  "a bot round overtakes a queued interactive calculation",
			earlierWorkload:       script.InteractiveIndicatorScriptWorkload,
			laterWorkload:         script.StrategyBotIndicatorScriptWorkload,
			expectedFirstFinisher: "later",
		},
		{
			name:                  "an interactive calculation overtakes a queued background batch",
			earlierWorkload:       script.BackgroundBatchIndicatorScriptWorkload,
			laterWorkload:         script.InteractiveIndicatorScriptWorkload,
			expectedFirstFinisher: "later",
		},
		{
			name:                  "interactive calculations go first come first served",
			earlierWorkload:       script.InteractiveIndicatorScriptWorkload,
			laterWorkload:         script.InteractiveIndicatorScriptWorkload,
			expectedFirstFinisher: "earlier",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			slots := script.NewIndicatorScriptCompartmentSlots(1, 0)
			leave := occupyEverySlot(t, slots, 1)[0]

			finishers := make(chan string, 2)
			queue := func(name string, workload script.IndicatorScriptWorkload) {
				isolation := isolationWithWorkload(time.Minute, slots, workload)
				go func() {
					_, err := calculateLastClosePrice(t.Context(), t, isolation)
					if err == nil {
						finishers <- name
					}
				}()
				// Long enough for the waiter to join the queue before the next one arrives.
				time.Sleep(200 * time.Millisecond)
			}
			queue("earlier", testCase.earlierWorkload)
			queue("later", testCase.laterWorkload)

			leave()
			firstFinisher := <-finishers
			secondFinisher := <-finishers

			assert.Equal(t, testCase.expectedFirstFinisher, firstFinisher)
			assert.NotEqual(t, firstFinisher, secondFinisher)
		})
	}
}

func TestCompartmentSlotsReserveInteractiveCapacityAgainstNonInteractiveSaturation(t *testing.T) {
	slots := script.NewIndicatorScriptCompartmentSlots(6, 2)
	// Fill all 4 non-interactive slots with background batches and a strategy bot.
	occupyWorkloads(t, slots, []script.IndicatorScriptWorkload{
		script.BackgroundBatchIndicatorScriptWorkload,
		script.BackgroundBatchIndicatorScriptWorkload,
		script.BackgroundBatchIndicatorScriptWorkload,
		script.StrategyBotIndicatorScriptWorkload,
	}, script.BackgroundBatchIndicatorScriptWorkload)

	// Queue a 5th background batch behind the non-interactive cap.
	queuedBatchContext, cancelQueuedBatch := context.WithCancel(t.Context())
	queuedBatchEnded := make(chan struct{})
	go func() {
		defer close(queuedBatchEnded)
		_, _ = calculateLastClosePrice(
			queuedBatchContext, t, isolationWithWorkload(time.Minute, slots, script.BackgroundBatchIndicatorScriptWorkload))
	}()
	t.Cleanup(func() {
		cancelQueuedBatch()
		<-queuedBatchEnded
	})
	time.Sleep(100 * time.Millisecond)

	// Two interactive calculations must start and complete immediately on the 2 reserved slots.
	type result struct {
		closePrice float64
		err        error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			callerContext, giveUp := context.WithTimeout(t.Context(), 5*time.Second)
			defer giveUp()
			closePrice, err := calculateLastClosePrice(
				callerContext, t, isolationWithWorkload(time.Minute, slots, script.InteractiveIndicatorScriptWorkload))
			results <- result{closePrice: closePrice, err: err}
		}()
	}

	for range 2 {
		outcome := <-results
		require.NoError(t, outcome.err)
		assert.Equal(t, 120.0, outcome.closePrice)
	}
}

func TestCompartmentSlotsLetInteractiveBurstToFullCapacityWhenIdle(t *testing.T) {
	slots := script.NewIndicatorScriptCompartmentSlots(6, 2)
	// Fill all 6 slots with interactive scripts and free 1, proving 5 interactive holders can coexist and a 6th starts immediately.
	occupyEverySlot(t, slots, 6)[0]()

	callerContext, giveUp := context.WithTimeout(t.Context(), 5*time.Second)
	defer giveUp()
	closePrice, err := calculateLastClosePrice(
		callerContext, t, isolationWithWorkload(time.Minute, slots, script.InteractiveIndicatorScriptWorkload))

	require.NoError(t, err)
	assert.Equal(t, 120.0, closePrice)
}

func TestCompartmentAbortsAlreadyCanceledRequestBeforeClaimingSlotOrForking(t *testing.T) {
	testCases := []struct {
		name           string
		occupyAllSlots bool
	}{
		{name: "slots available", occupyAllSlots: false},
		{name: "all slots occupied", occupyAllSlots: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			slots := script.NewIndicatorScriptCompartmentSlots(1, 0)
			if testCase.occupyAllSlots {
				occupyEverySlot(t, slots, 1)
			}

			canceledContext, cancel := context.WithCancel(t.Context())
			cancel()

			// Use a nonexistent worker command so any attempt to fork a child would return a startup error instead.
			isolation := isolationWithWorkload(time.Minute, slots, script.InteractiveIndicatorScriptWorkload)
			isolation.WorkerCommand = []string{"/nonexistent/indicator-script-worker"}

			startedAt := time.Now()
			_, err := calculateLastClosePrice(canceledContext, t, isolation)
			elapsed := time.Since(startedAt)

			require.ErrorIs(t, err, strategyscript.ErrIndicatorScriptFailed)
			assert.NotErrorIs(t, err, domains.ErrIndicatorScriptCompartmentsBusy)
			assert.Contains(t, err.Error(), "發動它的請求已經結束")
			assert.Less(t, elapsed, 500*time.Millisecond)
		})
	}
}
