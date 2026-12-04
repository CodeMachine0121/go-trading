package script

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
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
func (slots *IndicatorScriptCompartmentSlots) take(
	executionContext context.Context, workload IndicatorScriptWorkload,
) error {
	normalizedWorkload := workload.normalized()

	slots.mutex.Lock()
	totalActive := slots.activeInteractive + slots.activeNonInteractive
	switch normalizedWorkload {
	case InteractiveIndicatorScriptWorkload:
		if totalActive < slots.capacity && len(slots.interactiveWaiters) == 0 {
			slots.activeInteractive++
			slots.mutex.Unlock()
			return nil
		}
	case StrategyBotIndicatorScriptWorkload:
		if totalActive < slots.capacity &&
			slots.activeNonInteractive < slots.nonInteractiveCap &&
			len(slots.strategyBotWaiters) == 0 {
			slots.activeNonInteractive++
			slots.mutex.Unlock()
			return nil
		}
	case BackgroundBatchIndicatorScriptWorkload:
		if totalActive < slots.capacity &&
			slots.activeNonInteractive < slots.nonInteractiveCap &&
			len(slots.strategyBotWaiters) == 0 &&
			len(slots.backgroundWaiters) == 0 {
			slots.activeNonInteractive++
			slots.mutex.Unlock()
			return nil
		}
	}

	granted := make(chan struct{})
	waiters := &slots.interactiveWaiters
	switch normalizedWorkload {
	case StrategyBotIndicatorScriptWorkload:
		waiters = &slots.strategyBotWaiters
	case BackgroundBatchIndicatorScriptWorkload:
		waiters = &slots.backgroundWaiters
	}
	*waiters = append(*waiters, granted)
	slots.mutex.Unlock()

	select {
	case <-granted:
		return nil
	case <-executionContext.Done():
	}

	slots.mutex.Lock()
	waitingIndex := slices.Index(*waiters, granted)
	if waitingIndex >= 0 {
		*waiters = slices.Delete(*waiters, waitingIndex, waitingIndex+1)
	}
	slots.mutex.Unlock()
	// Granted in the same instant the caller left, so the slot is passed on rather than lost.
	if waitingIndex < 0 {
		slots.release(normalizedWorkload)
	}

	return fmt.Errorf("%w: 算式隔間目前全數忙碌中，請稍後再試", domains.ErrIndicatorScriptCompartmentsBusy)
}

func (slots *IndicatorScriptCompartmentSlots) release(workload IndicatorScriptWorkload) {
	slots.mutex.Lock()
	defer slots.mutex.Unlock()

	if workload.normalized() == InteractiveIndicatorScriptWorkload {
		slots.activeInteractive--
	} else {
		slots.activeNonInteractive--
	}

	if slots.activeInteractive < slots.reservedInteractive && len(slots.interactiveWaiters) > 0 {
		close(slots.interactiveWaiters[0])
		slots.interactiveWaiters = slots.interactiveWaiters[1:]
		slots.activeInteractive++
		return
	}

	if slots.activeNonInteractive < slots.nonInteractiveCap {
		if len(slots.strategyBotWaiters) > 0 {
			close(slots.strategyBotWaiters[0])
			slots.strategyBotWaiters = slots.strategyBotWaiters[1:]
			slots.activeNonInteractive++
			return
		}
		if len(slots.interactiveWaiters) > 0 {
			close(slots.interactiveWaiters[0])
			slots.interactiveWaiters = slots.interactiveWaiters[1:]
			slots.activeInteractive++
			return
		}
		if len(slots.backgroundWaiters) > 0 {
			close(slots.backgroundWaiters[0])
			slots.backgroundWaiters = slots.backgroundWaiters[1:]
			slots.activeNonInteractive++
			return
		}
		return
	}

	if len(slots.interactiveWaiters) > 0 {
		close(slots.interactiveWaiters[0])
		slots.interactiveWaiters = slots.interactiveWaiters[1:]
		slots.activeInteractive++
	}
}
