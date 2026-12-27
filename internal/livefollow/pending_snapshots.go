package livefollow

import (
	"slices"
	"sync"
	"time"
)

// pendingSnapshotKey names one symbol's minute; openTime is in UTC so two sightings of one minute always match.
type pendingSnapshotKey struct {
	symbol   string
	openTime time.Time
}

// pendingSnapshots are the sightings waiting to be written: only the latest of each minute, since relays show the
// latest anyway.
type pendingSnapshots struct {
	mutex     sync.Mutex
	snapshots map[pendingSnapshotKey]LiveKCandleSnapshot
	// order lists the minutes by when they were last seen, so writes keep ObservedAt in order.
	order []pendingSnapshotKey
}

func newPendingSnapshots() *pendingSnapshots {
	return &pendingSnapshots{snapshots: make(map[pendingSnapshotKey]LiveKCandleSnapshot)}
}

// put replaces a pending sighting of the same minute unless that one already closed it.
func (pending *pendingSnapshots) put(snapshot LiveKCandleSnapshot) {
	key := pendingSnapshotKey{symbol: snapshot.Symbol, openTime: snapshot.OpenTime.UTC()}

	pending.mutex.Lock()
	defer pending.mutex.Unlock()

	waiting, isWaiting := pending.snapshots[key]
	// A relay must still see the minute close, so a forming sighting arriving late never replaces the closing one.
	if isWaiting && waiting.Closed && !snapshot.Closed {
		return
	}

	pending.snapshots[key] = snapshot
	// The replacement takes the newest place in line: a relay reads past the newest sighting it has passed on,
	// so writing it in its old place would hide every sighting queued in between, closes included.
	if isWaiting {
		pending.order = slices.DeleteFunc(pending.order,
			func(queued pendingSnapshotKey) bool { return queued == key })
	}
	pending.order = append(pending.order, key)
}

// takeAll empties the queue and returns what was waiting, in the order to write it.
func (pending *pendingSnapshots) takeAll() []LiveKCandleSnapshot {
	pending.mutex.Lock()
	defer pending.mutex.Unlock()

	taken := make([]LiveKCandleSnapshot, 0, len(pending.order))
	for _, key := range pending.order {
		taken = append(taken, pending.snapshots[key])
	}
	clear(pending.snapshots)
	pending.order = nil

	return taken
}
