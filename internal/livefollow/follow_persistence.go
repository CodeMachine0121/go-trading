package livefollow

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

const (
	// closedKCandleQueueSize is how many closed candles may wait on a slow database before new ones are dropped to the scheduled round.
	closedKCandleQueueSize = 256
	// persistenceWriteTimeout bounds one write, so a hung database cannot hold the worker forever.
	persistenceWriteTimeout = 5 * time.Second
	// liveKCandleSnapshotTrimSpacing keeps trimming to once a minute however many minutes close together.
	liveKCandleSnapshotTrimSpacing = time.Minute
)

// kCandleFollowPersistence stores what the live follow saw on its own goroutine, so a slow database delays storage, never a chart.
// It is execution machinery beside KCandleFollowUseCase, not a domain model; the scheduled ingestion round stays the authoritative store.
type kCandleFollowPersistence struct {
	kCandles                      IKCandleSaver
	liveKCandleSnapshotRepository ILiveKCandleSnapshotRepository

	// closedKCandles is never closed, so a late enqueue can never panic.
	closedKCandles chan kcandle.KCandle
	wake           chan struct{}
	stopping       chan struct{}
	done           chan struct{}
	workContext    context.Context
	cancelWork     context.CancelFunc
	stopOnce       sync.Once

	pendingSnapshots *pendingSnapshots
	// lastTrimmedAt is read and written only by the worker goroutine.
	lastTrimmedAt time.Time
}

func newKCandleFollowPersistence(
	kCandles IKCandleSaver,
	liveKCandleSnapshotRepository ILiveKCandleSnapshotRepository,
) *kCandleFollowPersistence {
	workContext, cancelWork := context.WithCancel(context.Background())
	persistence := &kCandleFollowPersistence{
		kCandles:                      kCandles,
		liveKCandleSnapshotRepository: liveKCandleSnapshotRepository,
		closedKCandles:                make(chan kcandle.KCandle, closedKCandleQueueSize),
		wake:                          make(chan struct{}, 1),
		stopping:                      make(chan struct{}),
		done:                          make(chan struct{}),
		workContext:                   workContext,
		cancelWork:                    cancelWork,
		pendingSnapshots:              newPendingSnapshots(),
	}
	go persistence.run()

	return persistence
}

// enqueueClosedCandle queues a closed candle for storing, dropping it with a log line when the queue is full or the worker has stopped.
func (k *kCandleFollowPersistence) enqueueClosedCandle(kCandle kcandle.KCandle) {
	select {
	case <-k.stopping:
		return
	default:
	}

	select {
	case k.closedKCandles <- kCandle:
	default:
		log.Printf("live k candle follow: %s at %s not stored live, the queue is full; the scheduled round will store it",
			kCandle.Symbol, kCandle.OpenTime.UTC())
	}
}

// enqueueSnapshot queues a sighting for the replicas off duty, at most one per minute.
func (k *kCandleFollowPersistence) enqueueSnapshot(snapshot LiveKCandleSnapshot) {
	select {
	case <-k.stopping:
		return
	default:
	}

	k.pendingSnapshots.put(snapshot)

	select {
	case k.wake <- struct{}{}:
	default:
	}
}

// stop has the worker store everything already queued, waits for it at most grace, then abandons any write still running.
func (k *kCandleFollowPersistence) stop(grace time.Duration) {
	k.stopOnce.Do(func() { close(k.stopping) })

	select {
	case <-k.done:
	case <-time.After(grace):
		log.Printf("live k candle follow: still storing after %s at shutdown; the rest is left to the scheduled round", grace)
	}

	k.cancelWork()
}

func (k *kCandleFollowPersistence) run() {
	defer close(k.done)

	for {
		select {
		case kCandle := <-k.closedKCandles:
			k.saveClosedCandle(kCandle)

		case <-k.wake:
			k.saveSnapshots()

		case <-k.stopping:
		drain:
			for {
				select {
				case kCandle := <-k.closedKCandles:
					k.saveClosedCandle(kCandle)
				default:
					break drain
				}
			}
			k.saveSnapshots()

			return
		}
	}
}

// saveClosedCandle exists to scope the write's timeout with defer; both the normal path and the shutdown drain store through it.
func (k *kCandleFollowPersistence) saveClosedCandle(kCandle kcandle.KCandle) {
	writeContext, cancelWrite := context.WithTimeout(k.workContext, persistenceWriteTimeout)
	defer cancelWrite()

	if _, saveError := k.kCandles.Save(writeContext, kCandle); saveError != nil {
		log.Printf("live k candle follow: %s at %s not stored: %v",
			kCandle.Symbol, kCandle.OpenTime.UTC(), saveError)
	}
}

// saveSnapshots takes every pending sighting and writes them in arrival order, trimming old ones at most once a minute as minutes close.
func (k *kCandleFollowPersistence) saveSnapshots() {
	for _, snapshot := range k.pendingSnapshots.takeAll() {
		writeContext, cancelWrite := context.WithTimeout(k.workContext, persistenceWriteTimeout)
		saveError := k.liveKCandleSnapshotRepository.Save(writeContext, snapshot)
		cancelWrite()
		if saveError != nil {
			log.Printf("live k candle follow: %s could not be passed on to the other replicas: %v",
				snapshot.Symbol, saveError)
		}

		// Trimmed as minutes close, so the table holds only what a relay could still be reading; ObservedAt keeps the spacing off the wall clock.
		isTrimDue := k.lastTrimmedAt.IsZero() ||
			snapshot.ObservedAt.Sub(k.lastTrimmedAt) >= liveKCandleSnapshotTrimSpacing
		if !snapshot.Closed || !isTrimDue {
			continue
		}
		// Moved on even when the trim fails, so a broken table is not hammered once per closing minute.
		k.lastTrimmedAt = snapshot.ObservedAt

		trimContext, cancelTrim := context.WithTimeout(k.workContext, persistenceWriteTimeout)
		trimError := k.liveKCandleSnapshotRepository.DeleteObservedBefore(
			trimContext, snapshot.ObservedAt.Add(-liveKCandleSnapshotRetention))
		cancelTrim()
		if trimError != nil {
			log.Printf("live k candle follow: old snapshots could not be dropped: %v", trimError)
		}
	}
}
