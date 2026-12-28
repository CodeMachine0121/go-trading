package requestadmission

import (
	"sync"
)

// LiveStreamOccupancy counts open live streams per requester and in total.
type LiveStreamOccupancy struct {
	mutex               sync.Mutex
	capacity            LiveStreamCapacityVo
	occupiedByRequester map[string]int
	occupiedTotal       int
}

// NewLiveStreamOccupancy raises a zero or negative capacity to one.
func NewLiveStreamOccupancy(capacity LiveStreamCapacityVo) *LiveStreamOccupancy {
	return &LiveStreamOccupancy{
		capacity: LiveStreamCapacityVo{
			PerRequester: max(1, capacity.PerRequester),
			Total:        max(1, capacity.Total),
		},
		occupiedByRequester: make(map[string]int),
	}
}

// Occupy takes a place, or refuses without taking one when either cap is already reached.
func (l *LiveStreamOccupancy) Occupy(requesterKey string) error {
	l.mutex.Lock()
	defer l.mutex.Unlock()

	if l.occupiedTotal >= l.capacity.Total ||
		l.occupiedByRequester[requesterKey] >= l.capacity.PerRequester {
		return ErrLiveStreamCapacityReached
	}

	l.occupiedByRequester[requesterKey]++
	l.occupiedTotal++

	return nil
}

// Vacate ignores a requester holding nothing, so a doubled release cannot free someone else's place.
func (l *LiveStreamOccupancy) Vacate(requesterKey string) {
	l.mutex.Lock()
	defer l.mutex.Unlock()

	if l.occupiedByRequester[requesterKey] <= 0 {
		return
	}

	l.occupiedByRequester[requesterKey]--
	if l.occupiedByRequester[requesterKey] == 0 {
		delete(l.occupiedByRequester, requesterKey)
	}
	l.occupiedTotal--
}
