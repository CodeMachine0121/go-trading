package job

import (
	"context"
	"sync"
	"time"
)

// repeatingRound runs one round on start and then every interval, on a goroutine of its own; two rounds never overlap.
type repeatingRound struct {
	// openWith runs the first round and hands back the ticker of the ones after it.
	openWith func(firstRound func()) *time.Ticker
	runRound func(executionContext context.Context)
	done     chan struct{}
	// finished closes when the job's goroutine has returned, in-flight round included.
	finished chan struct{}
	stopOnce func()
}

// newRepeatingRound counts the first interval from the end of the first round, so a long catch-up is never followed at
// once by a scheduled round.
func newRepeatingRound(
	interval time.Duration, runRound func(executionContext context.Context),
) *repeatingRound {
	done := make(chan struct{})

	return &repeatingRound{
		openWith: func(firstRound func()) *time.Ticker {
			firstRound()

			return time.NewTicker(interval)
		},
		runRound: runRound,
		done:     done,
		finished: make(chan struct{}),
		stopOnce: sync.OnceFunc(func() { close(done) }),
	}
}

// newRepeatingRoundFromStart counts the first interval from the start instead, so a first round that outlasts it is followed
// by the next one at once.
func newRepeatingRoundFromStart(
	interval time.Duration, runRound func(executionContext context.Context),
) *repeatingRound {
	round := newRepeatingRound(interval, runRound)
	round.openWith = func(firstRound func()) *time.Ticker {
		ticker := time.NewTicker(interval)
		firstRound()

		return ticker
	}

	return round
}

// newRepeatingRoundOnDuty runs a round only while this replica is on duty; the interval goes on either way.
func newRepeatingRoundOnDuty(
	jobLeadershipUseCase IJobLeadershipReader, interval time.Duration, runRound func(executionContext context.Context),
) *repeatingRound {
	return newRepeatingRound(interval, func(executionContext context.Context) {
		if !jobLeadershipUseCase.IsLeader() {
			return
		}

		runRound(executionContext)
	})
}

func (repeatingRound *repeatingRound) Start(executionContext context.Context) {
	go func() {
		defer close(repeatingRound.finished)

		ticker := repeatingRound.openWith(func() { repeatingRound.runRound(executionContext) })
		defer ticker.Stop()

		for {
			select {
			case <-repeatingRound.done:
			case <-executionContext.Done():
			case <-ticker.C:
			}

			// Asked again, because select picks randomly when a tick is already pending.
			select {
			case <-repeatingRound.done:
				return
			case <-executionContext.Done():
				return
			default:
			}

			repeatingRound.runRound(executionContext)
		}
	}()
}

// Stop lets a running round finish and is idempotent.
func (repeatingRound *repeatingRound) Stop() {
	repeatingRound.stopOnce()
}

// Finished closes once the job has stopped and its in-flight round has ended.
func (repeatingRound *repeatingRound) Finished() <-chan struct{} {
	return repeatingRound.finished
}
