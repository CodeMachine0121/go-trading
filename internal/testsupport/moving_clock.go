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

func (m *MovingClock) Now() time.Time {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	return m.currentTime
}

func (m *MovingClock) MoveTo(currentTime time.Time) {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	m.currentTime = currentTime
}
