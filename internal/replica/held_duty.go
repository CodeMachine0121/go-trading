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
func (h *heldDuty) Renew(acquired bool, heldUntil time.Time) JobLeadershipChangeDto {
	h.mutex.Lock()
	defer h.mutex.Unlock()

	wasHeld := h.held
	h.held = acquired
	h.heldUntil = heldUntil

	return JobLeadershipChangeDto{Gained: !wasHeld && acquired, Lost: wasHeld && !acquired}
}

// EndIfRunOut reports the duty as lost only once the last successful renewal has run out by now.
func (h *heldDuty) EndIfRunOut(now time.Time) JobLeadershipChangeDto {
	h.mutex.Lock()
	defer h.mutex.Unlock()

	ranOut := h.held && !now.Before(h.heldUntil)
	if ranOut {
		h.held = false
	}

	return JobLeadershipChangeDto{Lost: ranOut}
}

func (h *heldDuty) IsHeldAt(now time.Time) bool {
	h.mutex.Lock()
	defer h.mutex.Unlock()

	return h.held && now.Before(h.heldUntil)
}

// End lets the duty go and reports whether it was held, run out or not.
func (h *heldDuty) End() bool {
	h.mutex.Lock()
	defer h.mutex.Unlock()

	wasHeld := h.held
	h.held = false

	return wasHeld
}
