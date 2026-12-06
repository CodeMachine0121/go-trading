package service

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

// do runs work once per in-flight (symbol, day) key; canceling one caller never interrupts siblings, and canceling the last waiter immediately cancels the underlying work and evicts the key.
func (flight *KCandleSummaryFlight[T]) do(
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

	flight.mutex.Lock()
	call, exists := flight.inFlight[key]
	if exists {
		call.waiters++
		flight.mutex.Unlock()
	} else {
		workContext, cancelWork := context.WithCancel(context.WithoutCancel(executionContext))
		call = &kCandleSummaryFlightCall[T]{
			done:       make(chan struct{}),
			waiters:    1,
			cancelWork: cancelWork,
		}
		flight.inFlight[key] = call
		flight.mutex.Unlock()

		go func() {
			defer cancelWork()
			value, workError := work(workContext)

			flight.mutex.Lock()
			call.value = value
			call.err = workError
			if flight.inFlight[key] == call {
				delete(flight.inFlight, key)
			}
			close(call.done)
			flight.mutex.Unlock()
		}()
	}

	select {
	case <-call.done:
		return call.value, call.err
	case <-executionContext.Done():
		flight.mutex.Lock()
		call.waiters--
		if call.waiters == 0 {
			if flight.inFlight[key] == call {
				delete(flight.inFlight, key)
			}
			call.cancelWork()
		}
		flight.mutex.Unlock()

		var zero T
		return zero, executionContext.Err()
	}
}
