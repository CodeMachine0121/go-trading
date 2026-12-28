package yaegi

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
)

// IndicatorScriptCompartmentSlots caps compartments running at once service-wide while reserving slots for interactive calculations so bots and background batches cannot starve them.
type IndicatorScriptCompartmentSlots struct {
	mutex                sync.Mutex
	capacity             int
	reservedInteractive  int
	nonInteractiveCap    int
	activeInteractive    int
	activeNonInteractive int
	interactiveWaiters   []chan struct{}
	strategyBotWaiters   []chan struct{}
	backgroundWaiters    []chan struct{}
}

func NewIndicatorScriptCompartmentSlots(capacity int, reservedInteractiveSlots int) *IndicatorScriptCompartmentSlots {
	clampedCapacity := max(capacity, 1)
	clampedReserved := min(max(reservedInteractiveSlots, 0), clampedCapacity-1)
	return &IndicatorScriptCompartmentSlots{
		capacity:            clampedCapacity,
		reservedInteractive: clampedReserved,
		nonInteractiveCap:   clampedCapacity - clampedReserved,
	}
}

// take waits for a slot no longer than the caller's own context allows.
func (i *IndicatorScriptCompartmentSlots) take(
	executionContext context.Context, workload IndicatorScriptWorkload,
) error {
	normalizedWorkload := workload.normalized()

	i.mutex.Lock()
	totalActive := i.activeInteractive + i.activeNonInteractive
	switch normalizedWorkload {
	case InteractiveIndicatorScriptWorkload:
		if totalActive < i.capacity && len(i.interactiveWaiters) == 0 {
			i.activeInteractive++
			i.mutex.Unlock()
			return nil
		}
	case StrategyBotIndicatorScriptWorkload:
		if totalActive < i.capacity &&
			i.activeNonInteractive < i.nonInteractiveCap &&
			len(i.strategyBotWaiters) == 0 {
			i.activeNonInteractive++
			i.mutex.Unlock()
			return nil
		}
	case BackgroundBatchIndicatorScriptWorkload:
		if totalActive < i.capacity &&
			i.activeNonInteractive < i.nonInteractiveCap &&
			len(i.strategyBotWaiters) == 0 &&
			len(i.backgroundWaiters) == 0 {
			i.activeNonInteractive++
			i.mutex.Unlock()
			return nil
		}
	}

	granted := make(chan struct{})
	waiters := &i.interactiveWaiters
	switch normalizedWorkload {
	case StrategyBotIndicatorScriptWorkload:
		waiters = &i.strategyBotWaiters
	case BackgroundBatchIndicatorScriptWorkload:
		waiters = &i.backgroundWaiters
	}
	*waiters = append(*waiters, granted)
	i.mutex.Unlock()

	select {
	case <-granted:
		return nil
	case <-executionContext.Done():
	}

	i.mutex.Lock()
	waitingIndex := slices.Index(*waiters, granted)
	if waitingIndex >= 0 {
		*waiters = slices.Delete(*waiters, waitingIndex, waitingIndex+1)
	}
	i.mutex.Unlock()
	// Granted in the same instant the caller left, so the slot is passed on rather than lost.
	if waitingIndex < 0 {
		i.release(normalizedWorkload)
	}

	return fmt.Errorf("%w: 算式隔間目前全數忙碌中，請稍後再試", indicator.ErrIndicatorScriptCompartmentsBusy)
}

func (i *IndicatorScriptCompartmentSlots) release(workload IndicatorScriptWorkload) {
	i.mutex.Lock()
	defer i.mutex.Unlock()

	if workload.normalized() == InteractiveIndicatorScriptWorkload {
		i.activeInteractive--
	} else {
		i.activeNonInteractive--
	}

	if i.activeInteractive < i.reservedInteractive && len(i.interactiveWaiters) > 0 {
		close(i.interactiveWaiters[0])
		i.interactiveWaiters = i.interactiveWaiters[1:]
		i.activeInteractive++
		return
	}

	if i.activeNonInteractive < i.nonInteractiveCap {
		if len(i.strategyBotWaiters) > 0 {
			close(i.strategyBotWaiters[0])
			i.strategyBotWaiters = i.strategyBotWaiters[1:]
			i.activeNonInteractive++
			return
		}
		if len(i.interactiveWaiters) > 0 {
			close(i.interactiveWaiters[0])
			i.interactiveWaiters = i.interactiveWaiters[1:]
			i.activeInteractive++
			return
		}
		if len(i.backgroundWaiters) > 0 {
			close(i.backgroundWaiters[0])
			i.backgroundWaiters = i.backgroundWaiters[1:]
			i.activeNonInteractive++
			return
		}
		return
	}

	if len(i.interactiveWaiters) > 0 {
		close(i.interactiveWaiters[0])
		i.interactiveWaiters = i.interactiveWaiters[1:]
		i.activeInteractive++
	}
}
