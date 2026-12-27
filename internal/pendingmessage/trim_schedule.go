package pendingmessage

import (
	"sync"
	"time"
)

// pendingMessageTrimInterval spaces out dropping old settled messages, which every replica does and which would otherwise contend with deleting a bot on every tick.
const pendingMessageTrimInterval = time.Minute

// trimSchedule remembers when this replica last dropped old settled messages, together with the lock that guards it.
type trimSchedule struct {
	mutex         sync.Mutex
	lastTrimmedAt time.Time
}

// takeTurn reports whether a trim is due and, when it is, counts it as done in the same hold, so two concurrent looks never both trim.
func (schedule *trimSchedule) takeTurn(now time.Time) bool {
	schedule.mutex.Lock()
	defer schedule.mutex.Unlock()

	if !schedule.lastTrimmedAt.IsZero() && now.Sub(schedule.lastTrimmedAt) < pendingMessageTrimInterval {
		return false
	}
	schedule.lastTrimmedAt = now

	return true
}
