package kcandle

import (
	"context"
	"sync"
	"time"
)

type kCandleSummaryFlightKey struct {
	symbol   string
	dayStart int64
}

type kCandleSummaryFlightCall[T any] struct {
	done       chan struct{}
	value      T
	err        error
	waiters    int
	cancelWork context.CancelFunc
}

// KCandleSummaryFlight coalesces concurrent missing-day summarization work for the same symbol and UTC day so overlapping requests read and write once.
type KCandleSummaryFlight[T any] struct {
	mutex    sync.Mutex
	inFlight map[kCandleSummaryFlightKey]*kCandleSummaryFlightCall[T]
}

func NewKCandleSummaryFlight[T any]() *KCandleSummaryFlight[T] {
	return &KCandleSummaryFlight[T]{
		inFlight: make(map[kCandleSummaryFlightKey]*kCandleSummaryFlightCall[T]),
	}
}

// Do runs work once per in-flight (symbol, day) key; canceling one caller never interrupts siblings, and canceling the last waiter immediately cancels the underlying work and evicts the key.
func (k *KCandleSummaryFlight[T]) Do(
	executionContext context.Context,
	symbol string,
	day time.Time,
	work func(context.Context) (T, error),
) (T, error) {
	if contextError := executionContext.Err(); contextError != nil {
		var zero T
		return zero, contextError
	}

	key := kCandleSummaryFlightKey{symbol: symbol, dayStart: day.UTC().Unix()}

	k.mutex.Lock()
	call, exists := k.inFlight[key]
	if exists {
		call.waiters++
		k.mutex.Unlock()
	} else {
		workContext, cancelWork := context.WithCancel(context.WithoutCancel(executionContext))
		call = &kCandleSummaryFlightCall[T]{
			done:       make(chan struct{}),
			waiters:    1,
			cancelWork: cancelWork,
		}
		k.inFlight[key] = call
		k.mutex.Unlock()

		go func() {
			defer cancelWork()
			value, workError := work(workContext)

			k.mutex.Lock()
			call.value = value
			call.err = workError
			if k.inFlight[key] == call {
				delete(k.inFlight, key)
			}
			close(call.done)
			k.mutex.Unlock()
		}()
	}

	select {
	case <-call.done:
		return call.value, call.err
	case <-executionContext.Done():
		k.mutex.Lock()
		call.waiters--
		if call.waiters == 0 {
			if k.inFlight[key] == call {
				delete(k.inFlight, key)
			}
			call.cancelWork()
		}
		k.mutex.Unlock()

		var zero T
		return zero, executionContext.Err()
	}
}
