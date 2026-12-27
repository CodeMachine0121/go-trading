package indicator

import (
	"slices"
	"time"
)

// timelineDomain is a set of dated records in time order, asked which of them was the latest at a moment.
type timelineDomain[T any] struct {
	earliestFirst []T
	momentOf      func(record T) time.Time
}

// newTimelineDomain takes the records in any order and leaves them as they are.
func newTimelineDomain[T any](records []T, momentOf func(record T) time.Time) timelineDomain[T] {
	earliestFirst := slices.Clone(records)
	slices.SortFunc(earliestFirst, func(former, latter T) int {
		return momentOf(former).Compare(momentOf(latter))
	})

	return timelineDomain[T]{earliestFirst: earliestFirst, momentOf: momentOf}
}

// latestBefore leaves out a record of the moment itself, and reports false when none is earlier.
func (timeline timelineDomain[T]) latestBefore(moment time.Time) (T, bool) {
	earlierCount, _ := slices.BinarySearchFunc(timeline.earliestFirst, moment, func(record T, moment time.Time) int {
		return timeline.momentOf(record).Compare(moment)
	})
	if earlierCount == 0 {
		var none T
		return none, false
	}

	return timeline.earliestFirst[earlierCount-1], true
}
