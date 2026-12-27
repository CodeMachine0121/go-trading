package binance

import (
	"context"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// binanceCoalescedSnapshot keeps the latest whole answer to one question for a while, and lets everyone who asks at once share a single fetch; errors are never kept. A snapshot is handed to many readers, so nobody may change it.
type binanceCoalescedSnapshot[Snapshot any] struct {
	// keptFor of zero or less, or no clock, keeps nothing.
	keptFor time.Duration
	now     func() time.Time
	// fetchTimeout bounds a fetch, which outlives whoever began it; zero leaves it unbounded.
	fetchTimeout time.Duration

	flight    singleflight.Group
	mutex     sync.RWMutex
	snapshot  *Snapshot
	expiresAt time.Time
}

// recall scopes the read lock, so nobody holds it across network I/O.
func (coalescedSnapshot *binanceCoalescedSnapshot[Snapshot]) recall() (Snapshot, bool) {
	var nothing Snapshot
	if coalescedSnapshot.keptFor <= 0 || coalescedSnapshot.now == nil {
		return nothing, false
	}

	coalescedSnapshot.mutex.RLock()
	defer coalescedSnapshot.mutex.RUnlock()

	if coalescedSnapshot.snapshot == nil || !coalescedSnapshot.now().Before(coalescedSnapshot.expiresAt) {
		return nothing, false
	}

	return *coalescedSnapshot.snapshot, true
}

// read serves an unexpired snapshot or joins the fetch under way; a caller that goes away leaves the fetch to the others.
func (coalescedSnapshot *binanceCoalescedSnapshot[Snapshot]) read(
	executionContext context.Context, fetch func(context.Context) (Snapshot, error),
) (Snapshot, error) {
	if cached, isFresh := coalescedSnapshot.recall(); isFresh {
		return cached, nil
	}

	resultChannel := coalescedSnapshot.flight.DoChan("snapshot", func() (any, error) {
		if cached, isFresh := coalescedSnapshot.recall(); isFresh {
			return cached, nil
		}

		fetchContext := context.WithoutCancel(executionContext)
		if coalescedSnapshot.fetchTimeout > 0 {
			boundedContext, stopFetching := context.WithTimeout(fetchContext, coalescedSnapshot.fetchTimeout)
			defer stopFetching()
			fetchContext = boundedContext
		}

		fetched, fetchError := fetch(fetchContext)
		if fetchError != nil {
			return nil, fetchError
		}

		if coalescedSnapshot.keptFor > 0 && coalescedSnapshot.now != nil {
			expiresAt := coalescedSnapshot.now().Add(coalescedSnapshot.keptFor)
			coalescedSnapshot.mutex.Lock()
			defer coalescedSnapshot.mutex.Unlock()
			coalescedSnapshot.snapshot, coalescedSnapshot.expiresAt = &fetched, expiresAt
		}

		return fetched, nil
	})

	var nothing Snapshot
	select {
	case <-executionContext.Done():
		return nothing, executionContext.Err()
	case result := <-resultChannel:
		if result.Err != nil {
			return nothing, result.Err
		}

		return result.Val.(Snapshot), nil
	}
}
