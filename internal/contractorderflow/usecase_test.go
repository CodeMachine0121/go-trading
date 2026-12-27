package contractorderflow

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// orderFlowNoon is three hours after the morning, so the morning's trades have long settled.
var orderFlowNoon = orderFlowMorning.Add(3 * time.Hour)

const roomyOrderFlowBudget = 1 << 30

func orderFlowTradeAt(at time.Time, quantity float64) ContractAggregatedTradeVo {
	return ContractAggregatedTradeVo{
		Price: decimal.RequireFromString("100"), Quantity: quantity, TradeCount: 1, TradeTime: at, BuyerIsTaker: true,
	}
}

func contractOrderFlowAt(
	proxy IContractTradeHistoryProxy, now time.Time, memory *ContractOrderFlowMemory,
) *ContractOrderFlowUseCase {
	return NewContractOrderFlowUseCase(proxy, func() time.Time { return now }, memory)
}

// Each case reads the bar of 09:00 on one day, with noon of 13 October as the present.
func TestADayIsReadFromTheSourceItsAgeCallsFor(t *testing.T) {
	errVenue := errors.New("venue refused")

	testCases := []struct {
		name          string
		daysAgo       int
		archiveFound  bool
		archiveError  error
		liveError     error
		expectedCalls []string
		expectedDelta float64
		expectedError string
	}{
		{
			name:          "today is read live, from its start to the last bar's close",
			expectedCalls: []string{"live 2026-10-13T00:00:00Z to 2026-10-13T10:00:00Z"},
			expectedDelta: 2,
		},
		{
			name: "yesterday is read from its archive", daysAgo: 1, archiveFound: true,
			expectedCalls: []string{"archive 2026-10-12T00:00:00Z"},
			expectedDelta: 7,
		},
		{
			name: "yesterday is read live while its archive is not out yet", daysAgo: 1,
			expectedCalls: []string{
				"archive 2026-10-12T00:00:00Z", "live 2026-10-12T00:00:00Z to 2026-10-12T10:00:00Z"},
			expectedDelta: 2,
		},
		{
			name: "an older day without an archive cannot be had", daysAgo: 2,
			expectedCalls: []string{"archive 2026-10-11T00:00:00Z"},
			expectedError: ErrContractOrderFlowUnavailable.Error() + "：BTCUSDT 的 2026-10-11 歷史檔不存在",
		},
		{
			name: "an archive that fails is the venue failing", daysAgo: 1, archiveError: errVenue,
			expectedCalls: []string{"archive 2026-10-12T00:00:00Z"},
			expectedError: ErrContractOrderFlowUnavailable.Error() + "：venue refused",
		},
		{
			name: "a live venue that fails is the venue failing", liveError: errVenue,
			expectedCalls: []string{"live 2026-10-13T00:00:00Z to 2026-10-13T10:00:00Z"},
			expectedError: ErrContractOrderFlowUnavailable.Error() + "：venue refused",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			barOpen := orderFlowMorning.AddDate(0, 0, -testCase.daysAgo)
			calls := []string{}
			proxy := NewMockContractTradeHistoryProxy(t)
			proxy.EXPECT().VisitDailyTrades(mock.Anything, "BTCUSDT", mock.Anything, mock.Anything).RunAndReturn(
				func(_ context.Context, _ string, day time.Time, visit func(ContractAggregatedTradeVo)) (bool, error) {
					calls = append(calls, "archive "+day.Format(time.RFC3339))
					if testCase.archiveFound {
						visit(orderFlowTradeAt(barOpen, 7))
					}

					return testCase.archiveFound, testCase.archiveError
				}).Maybe()
			proxy.EXPECT().VisitTradesBetween(mock.Anything, "BTCUSDT", mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
				func(_ context.Context, _ string, start time.Time, end time.Time, visit func(ContractAggregatedTradeVo)) error {
					calls = append(calls, fmt.Sprintf("live %s to %s", start.Format(time.RFC3339), end.Format(time.RFC3339)))
					visit(orderFlowTradeAt(barOpen, 2))

					return testCase.liveError
				}).Maybe()
			held := orderFlowBarsHolding("1h", barOpen, barOpen)
			reach, reachError := held.reach(orderFlowStep(t, 10))
			require.NoError(t, reachError)

			bars, attachError := contractOrderFlowAt(proxy, orderFlowNoon, NewContractOrderFlowMemory(roomyOrderFlowBudget)).
				AttachFootprints(t.Context(), reach, held.bars, 0)

			assert.Equal(t, testCase.expectedCalls, calls)
			if testCase.expectedError != "" {
				assert.EqualError(t, attachError, testCase.expectedError)
				assert.ErrorIs(t, attachError, ErrContractOrderFlowUnavailable)

				return
			}
			require.NoError(t, attachError)
			require.Len(t, bars, 1)
			assert.InDelta(t, testCase.expectedDelta, bars[0].Footprint.Delta, 0)
		})
	}
}

func TestAnInterruptedDayIsAskedOnlyForTheRestAndThenRemembered(t *testing.T) {
	proxy := NewMockContractTradeHistoryProxy(t)
	dayStart := orderFlowMorning.Truncate(24 * time.Hour)
	halfPast, close := orderFlowMorning.Add(30*time.Minute), orderFlowMorning.Add(time.Hour)
	mock.InOrder(
		proxy.EXPECT().VisitTradesBetween(mock.Anything, "BTCUSDT", dayStart, close, mock.Anything).RunAndReturn(
			func(_ context.Context, _ string, _ time.Time, _ time.Time, visit func(ContractAggregatedTradeVo)) error {
				visit(orderFlowTradeAt(orderFlowMorning, 1))
				visit(orderFlowTradeAt(halfPast, 50))

				return errors.New("cut off")
			}).Once(),
		proxy.EXPECT().VisitTradesBetween(mock.Anything, "BTCUSDT", halfPast, close, mock.Anything).RunAndReturn(
			func(_ context.Context, _ string, _ time.Time, _ time.Time, visit func(ContractAggregatedTradeVo)) error {
				visit(orderFlowTradeAt(halfPast, 3))

				return nil
			}).Once(),
	)
	held := orderFlowBarsHolding("1h", orderFlowMorning, orderFlowMorning)
	reach, reachError := held.reach(orderFlowStep(t, 10))
	require.NoError(t, reachError)
	orderFlow := contractOrderFlowAt(proxy, orderFlowNoon, NewContractOrderFlowMemory(roomyOrderFlowBudget))

	_, interruptedError := orderFlow.AttachFootprints(t.Context(), reach, held.bars, 0)
	resumedBars, resumedError := orderFlow.AttachFootprints(t.Context(), reach, held.bars, 0)
	rememberedBars, rememberedError := orderFlow.AttachFootprints(t.Context(), reach, held.bars, 0)

	require.ErrorIs(t, interruptedError, ErrContractOrderFlowUnavailable)
	require.NoError(t, resumedError)
	require.NoError(t, rememberedError)
	assert.InDelta(t, 4, resumedBars[0].Footprint.Delta, 0)
	assert.Equal(t, resumedBars, rememberedBars)
}

func TestRunsNeedingTheSameDayAtOnceFetchItOnce(t *testing.T) {
	yesterday := orderFlowMorning.AddDate(0, 0, -1)
	proxy := NewMockContractTradeHistoryProxy(t)
	proxy.EXPECT().VisitDailyTrades(mock.Anything, "BTCUSDT", mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, _ string, _ time.Time, visit func(ContractAggregatedTradeVo)) (bool, error) {
			// Long enough for the other runs to arrive and find the day being gathered.
			time.Sleep(20 * time.Millisecond)
			visit(orderFlowTradeAt(yesterday, 7))

			return true, nil
		}).Once()
	held := orderFlowBarsHolding("1h", yesterday, yesterday)
	reach, reachError := held.reach(orderFlowStep(t, 10))
	require.NoError(t, reachError)
	orderFlow := contractOrderFlowAt(proxy, orderFlowNoon, NewContractOrderFlowMemory(roomyOrderFlowBudget))

	var runs sync.WaitGroup
	for range 8 {
		runs.Go(func() {
			bars, attachError := orderFlow.AttachFootprints(t.Context(), reach, held.bars, 0)
			if assert.NoError(t, attachError) {
				assert.InDelta(t, 7, bars[0].Footprint.Delta, 0)
			}
		})
	}
	runs.Wait()
}

func TestRunningOutOfTimeIsToldApartByWhoseTimeItWas(t *testing.T) {
	testCases := []struct {
		name          string
		cancelsCaller bool
		now           time.Time
		allowance     time.Duration
		expectedText  string
		expectedError error
	}{
		{name: "the allowance ran out while the venue was answering", now: orderFlowNoon, allowance: 10 * time.Millisecond,
			expectedText:  ErrContractOrderFlowNotReady.Error() + "：10ms 內沒能備齊",
			expectedError: ErrContractOrderFlowNotReady},
		{name: "the allowance ran out before the last trades settled", now: orderFlowMorning.Add(time.Hour),
			allowance: 10 * time.Millisecond, expectedText: ErrContractOrderFlowNotReady.Error() + "：10ms 內沒能備齊",
			expectedError: ErrContractOrderFlowNotReady},
		{name: "the caller left", cancelsCaller: true, now: orderFlowNoon, allowance: time.Hour,
			expectedText: context.Canceled.Error(), expectedError: context.Canceled},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			callerContext, leave := context.WithCancel(t.Context())
			defer leave()
			proxy := NewMockContractTradeHistoryProxy(t)
			timesAsked := atomic.Int32{}
			proxy.EXPECT().VisitTradesBetween(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
				func(executionContext context.Context, _ string, _ time.Time, _ time.Time, _ func(ContractAggregatedTradeVo)) error {
					timesAsked.Add(1)
					if testCase.cancelsCaller {
						leave()
					}
					<-executionContext.Done()

					return executionContext.Err()
				}).Maybe()
			held := orderFlowBarsHolding("1h", orderFlowMorning, orderFlowMorning)
			reach, reachError := held.reach(orderFlowStep(t, 10))
			require.NoError(t, reachError)

			_, attachError := contractOrderFlowAt(proxy, testCase.now, NewContractOrderFlowMemory(roomyOrderFlowBudget)).
				AttachFootprints(callerContext, reach, held.bars, testCase.allowance)

			require.EqualError(t, attachError, testCase.expectedText)
			assert.ErrorIs(t, attachError, testCase.expectedError)
			// The allowance may run out before the venue is asked at all.
			assert.LessOrEqual(t, timesAsked.Load(), int32(1))
		})
	}
}

func TestARunNeedingNoOrderFlowKeepsItsBarsAsTheyAre(t *testing.T) {
	held := orderFlowBarsHolding("1h", orderFlowMorning, orderFlowMorning)

	bars, attachError := contractOrderFlowAt(NewMockContractTradeHistoryProxy(t), orderFlowNoon,
		NewContractOrderFlowMemory(roomyOrderFlowBudget)).
		AttachFootprints(t.Context(), OrderFlowReachDomain{}, held.bars, 0)

	require.NoError(t, attachError)
	assert.Equal(t, held.bars, bars)
}

func TestTheLeastRecentlyUsedDayIsForgottenFirst(t *testing.T) {
	priceStep := orderFlowStep(t, 10)
	firstDay := orderFlowMorning.Truncate(24 * time.Hour)
	dayAt := func(offset int) ContractOrderFlowDayDomain {
		return NewContractOrderFlowDayDomain(priceStep, firstDay.AddDate(0, 0, offset))
	}
	memory := NewContractOrderFlowMemory(2 * dayAt(0).EstimatedBytes())
	remembers := func(offset int) bool {
		_, isRemembered := memory.Recall("BTCUSDT", firstDay.AddDate(0, 0, offset), priceStep)

		return isRemembered
	}

	memory.Keep("BTCUSDT", dayAt(0))
	memory.Keep("BTCUSDT", dayAt(1))
	memory.Keep("BTCUSDT", dayAt(1))
	require.True(t, remembers(0))
	memory.Keep("BTCUSDT", dayAt(2))

	assert.True(t, remembers(0))
	assert.False(t, remembers(1))
	assert.True(t, remembers(2))

	tooSmall := NewContractOrderFlowMemory(dayAt(0).EstimatedBytes() - 1)
	tooSmall.Keep("BTCUSDT", dayAt(0))
	_, isRemembered := tooSmall.Recall("BTCUSDT", firstDay, priceStep)
	assert.False(t, isRemembered)
}
