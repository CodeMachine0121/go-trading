package livefollow

import (
	"sync"
	"time"
)

// kCandleSnapshotCursor remembers, per line, the newest sighting already passed on, across reconnects; the lines of one
// relay read and move it from their own goroutines.
type kCandleSnapshotCursor struct {
	mutex       sync.Mutex
	passedUntil map[string]time.Time
}

func newKCandleSnapshotCursor() *kCandleSnapshotCursor {
	return &kCandleSnapshotCursor{passedUntil: make(map[string]time.Time)}
}

// of is the newest sighting already passed on for this line, or freshSince when that is later.
func (cursor *kCandleSnapshotCursor) of(channelKey string, freshSince time.Time) time.Time {
	cursor.mutex.Lock()
	defer cursor.mutex.Unlock()

	if passedUntil := cursor.passedUntil[channelKey]; passedUntil.After(freshSince) {
		return passedUntil
	}

	return freshSince
}

// advance records a sighting as passed on; it never moves back.
func (cursor *kCandleSnapshotCursor) advance(channelKey string, observedAt time.Time) {
	cursor.mutex.Lock()
	defer cursor.mutex.Unlock()

	if observedAt.After(cursor.passedUntil[channelKey]) {
		cursor.passedUntil[channelKey] = observedAt
	}
}
