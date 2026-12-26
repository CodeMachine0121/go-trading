package testsupport

import (
	"sync"
	"time"
)

// MovingClock lets a test move the work under test into another moment while it runs.
type MovingClock struct {
	mutex       sync.Mutex
	currentTime time.Time
}

// NewMovingClock stands at currentTime until it is moved.
func NewMovingClock(currentTime time.Time) *MovingClock {
	return &MovingClock{currentTime: currentTime}
}

func (clock *MovingClock) Now() time.Time {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()

	return clock.currentTime
}

func (clock *MovingClock) MoveTo(currentTime time.Time) {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	clock.currentTime = currentTime
}
