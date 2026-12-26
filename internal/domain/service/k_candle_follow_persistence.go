package service

import (
	"context"
	"log"
	"slices"
	"sync"
	"time"

	_interface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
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

// pendingSnapshotKey names one symbol's minute; openTime is in UTC so two sightings of one minute always match.
type pendingSnapshotKey struct {
	symbol   string
	openTime time.Time
}

// kCandleFollowPersistence stores what the live follow saw on its own goroutine, so a slow database delays storage, never a chart.
// It is execution machinery beside KCandleFollowService, not a domain model; the scheduled ingestion round stays the authoritative store.
type kCandleFollowPersistence struct {
	kCandleRepository             kcandle.IKCandleRepository
	liveKCandleSnapshotRepository _interface.ILiveKCandleSnapshotRepository

	// closedKCandles is never closed, so a late enqueue can never panic.
	closedKCandles chan kcandle.KCandle
	wake           chan struct{}
	stopping       chan struct{}
	done           chan struct{}
	workContext    context.Context
	cancelWork     context.CancelFunc
	stopOnce       sync.Once

	mutex sync.Mutex
	// pendingSnapshots holds only the latest sighting of each minute: relays show the latest anyway.
	// pendingOrder lists them by when they were seen, so writes keep ObservedAt in order.
	pendingSnapshots map[pendingSnapshotKey]entities.LiveKCandleSnapshot
	pendingOrder     []pendingSnapshotKey
	// lastTrimmedAt is read and written only by the worker goroutine.
	lastTrimmedAt time.Time
}

func newKCandleFollowPersistence(
	kCandleRepository kcandle.IKCandleRepository,
	liveKCandleSnapshotRepository _interface.ILiveKCandleSnapshotRepository,
) *kCandleFollowPersistence {
	workContext, cancelWork := context.WithCancel(context.Background())
	persistence := &kCandleFollowPersistence{
		kCandleRepository:             kCandleRepository,
		liveKCandleSnapshotRepository: liveKCandleSnapshotRepository,
		closedKCandles:                make(chan kcandle.KCandle, closedKCandleQueueSize),
		wake:                          make(chan struct{}, 1),
		stopping:                      make(chan struct{}),
		done:                          make(chan struct{}),
		workContext:                   workContext,
		cancelWork:                    cancelWork,
		pendingSnapshots:              make(map[pendingSnapshotKey]entities.LiveKCandleSnapshot),
	}
	go persistence.run()

	return persistence
}

// enqueueClosedCandle queues a closed candle for storing, dropping it with a log line when the queue is full or the worker has stopped.
func (persistence *kCandleFollowPersistence) enqueueClosedCandle(kCandle kcandle.KCandle) {
	select {
	case <-persistence.stopping:
		return
	default:
	}

	select {
	case persistence.closedKCandles <- kCandle:
	default:
		log.Printf("live k candle follow: %s at %s not stored live, the queue is full; the scheduled round will store it",
			kCandle.Symbol, kCandle.OpenTime.UTC())
	}
}

// enqueueSnapshot queues a sighting for the replicas off duty, replacing a pending sighting of the same minute unless that one already closed it.
func (persistence *kCandleFollowPersistence) enqueueSnapshot(snapshot entities.LiveKCandleSnapshot) {
	select {
	case <-persistence.stopping:
		return
	default:
	}

	key := pendingSnapshotKey{symbol: snapshot.Symbol, openTime: snapshot.OpenTime.UTC()}

	persistence.mutex.Lock()
	pending, isPending := persistence.pendingSnapshots[key]
	// A relay must still see the minute close, so a forming sighting arriving late never replaces the closing one.
	if !isPending || !pending.Closed || snapshot.Closed {
		persistence.pendingSnapshots[key] = snapshot
		// The replacement takes the newest place in line: a relay reads past the newest sighting it has passed on,
		// so writing it in its old place would hide every sighting queued in between, closes included.
		if isPending {
			persistence.pendingOrder = slices.DeleteFunc(persistence.pendingOrder,
				func(queued pendingSnapshotKey) bool { return queued == key })
		}
		persistence.pendingOrder = append(persistence.pendingOrder, key)
	}
	persistence.mutex.Unlock()

	select {
	case persistence.wake <- struct{}{}:
	default:
	}
}

// stop has the worker store everything already queued, waits for it at most grace, then abandons any write still running.
func (persistence *kCandleFollowPersistence) stop(grace time.Duration) {
	persistence.stopOnce.Do(func() { close(persistence.stopping) })

	select {
	case <-persistence.done:
	case <-time.After(grace):
		log.Printf("live k candle follow: still storing after %s at shutdown; the rest is left to the scheduled round", grace)
	}

	persistence.cancelWork()
}

func (persistence *kCandleFollowPersistence) run() {
	defer close(persistence.done)

	for {
		select {
		case kCandle := <-persistence.closedKCandles:
			persistence.saveClosedCandle(kCandle)

		case <-persistence.wake:
			persistence.saveSnapshots()

		case <-persistence.stopping:
		drain:
			for {
				select {
				case kCandle := <-persistence.closedKCandles:
					persistence.saveClosedCandle(kCandle)
				default:
					break drain
				}
			}
			persistence.saveSnapshots()

			return
		}
	}
}

// saveClosedCandle exists to scope the write's timeout with defer; both the normal path and the shutdown drain store through it.
func (persistence *kCandleFollowPersistence) saveClosedCandle(kCandle kcandle.KCandle) {
	writeContext, cancelWrite := context.WithTimeout(persistence.workContext, persistenceWriteTimeout)
	defer cancelWrite()

	if _, saveError := persistence.kCandleRepository.Save(writeContext, kCandle); saveError != nil {
		log.Printf("live k candle follow: %s at %s not stored: %v",
			kCandle.Symbol, kCandle.OpenTime.UTC(), saveError)
	}
}

// saveSnapshots takes every pending sighting and writes them in arrival order outside the lock, trimming old ones at most once a minute as minutes close.
func (persistence *kCandleFollowPersistence) saveSnapshots() {
	persistence.mutex.Lock()
	pendingSnapshots, pendingOrder := persistence.pendingSnapshots, persistence.pendingOrder
	persistence.pendingSnapshots = make(map[pendingSnapshotKey]entities.LiveKCandleSnapshot)
	persistence.pendingOrder = nil
	persistence.mutex.Unlock()

	for _, key := range pendingOrder {
		snapshot := pendingSnapshots[key]

		writeContext, cancelWrite := context.WithTimeout(persistence.workContext, persistenceWriteTimeout)
		saveError := persistence.liveKCandleSnapshotRepository.Save(writeContext, snapshot)
		cancelWrite()
		if saveError != nil {
			log.Printf("live k candle follow: %s could not be passed on to the other replicas: %v",
				snapshot.Symbol, saveError)
		}

		// Trimmed as minutes close, so the table holds only what a relay could still be reading; ObservedAt keeps the spacing off the wall clock.
		isTrimDue := persistence.lastTrimmedAt.IsZero() ||
			snapshot.ObservedAt.Sub(persistence.lastTrimmedAt) >= liveKCandleSnapshotTrimSpacing
		if !snapshot.Closed || !isTrimDue {
			continue
		}
		// Moved on even when the trim fails, so a broken table is not hammered once per closing minute.
		persistence.lastTrimmedAt = snapshot.ObservedAt

		trimContext, cancelTrim := context.WithTimeout(persistence.workContext, persistenceWriteTimeout)
		trimError := persistence.liveKCandleSnapshotRepository.DeleteObservedBefore(
			trimContext, snapshot.ObservedAt.Add(-liveKCandleSnapshotRetention))
		cancelTrim()
		if trimError != nil {
			log.Printf("live k candle follow: old snapshots could not be dropped: %v", trimError)
		}
	}
}
