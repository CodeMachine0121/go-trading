package replica

import (
	"sync"
	"time"
)

// heldDuty is what this replica remembers of being on duty; every read and change of it happens under its own lock.
type heldDuty struct {
	mutex     sync.Mutex
	held      bool
	heldUntil time.Time
}

// Renew records what the store answered and reports whether that changed the duty.
func (duty *heldDuty) Renew(acquired bool, heldUntil time.Time) JobLeadershipChangeDto {
	duty.mutex.Lock()
	defer duty.mutex.Unlock()

	wasHeld := duty.held
	duty.held = acquired
	duty.heldUntil = heldUntil

	return JobLeadershipChangeDto{Gained: !wasHeld && acquired, Lost: wasHeld && !acquired}
}

// EndIfRunOut reports the duty as lost only once the last successful renewal has run out by now.
func (duty *heldDuty) EndIfRunOut(now time.Time) JobLeadershipChangeDto {
	duty.mutex.Lock()
	defer duty.mutex.Unlock()

	ranOut := duty.held && !now.Before(duty.heldUntil)
	if ranOut {
		duty.held = false
	}

	return JobLeadershipChangeDto{Lost: ranOut}
}

func (duty *heldDuty) IsHeldAt(now time.Time) bool {
	duty.mutex.Lock()
	defer duty.mutex.Unlock()

	return duty.held && now.Before(duty.heldUntil)
}

// End lets the duty go and reports whether it was held, run out or not.
func (duty *heldDuty) End() bool {
	duty.mutex.Lock()
	defer duty.mutex.Unlock()

	wasHeld := duty.held
	duty.held = false

	return wasHeld
}
