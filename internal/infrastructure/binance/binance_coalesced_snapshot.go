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
func (b *binanceCoalescedSnapshot[Snapshot]) recall() (Snapshot, bool) {
	var nothing Snapshot
	if b.keptFor <= 0 || b.now == nil {
		return nothing, false
	}

	b.mutex.RLock()
	defer b.mutex.RUnlock()

	if b.snapshot == nil || !b.now().Before(b.expiresAt) {
		return nothing, false
	}

	return *b.snapshot, true
}

// read serves an unexpired snapshot or joins the fetch under way; a caller that goes away leaves the fetch to the others.
func (b *binanceCoalescedSnapshot[Snapshot]) read(
	executionContext context.Context, fetch func(context.Context) (Snapshot, error),
) (Snapshot, error) {
	if cached, isFresh := b.recall(); isFresh {
		return cached, nil
	}

	resultChannel := b.flight.DoChan("snapshot", func() (any, error) {
		if cached, isFresh := b.recall(); isFresh {
			return cached, nil
		}

		fetchContext := context.WithoutCancel(executionContext)
		if b.fetchTimeout > 0 {
			boundedContext, stopFetching := context.WithTimeout(fetchContext, b.fetchTimeout)
			defer stopFetching()
			fetchContext = boundedContext
		}

		fetched, fetchError := fetch(fetchContext)
		if fetchError != nil {
			return nil, fetchError
		}

		if b.keptFor > 0 && b.now != nil {
			expiresAt := b.now().Add(b.keptFor)
			b.mutex.Lock()
			defer b.mutex.Unlock()
			b.snapshot, b.expiresAt = &fetched, expiresAt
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
