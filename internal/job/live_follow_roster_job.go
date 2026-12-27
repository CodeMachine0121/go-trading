package job

import (
	"context"
	"log"
	"time"
)

// LiveFollowRosterInterval matches the K candle length so a newly opened market waits at most one candle to be followed.
const LiveFollowRosterInterval = 5 * time.Minute

// LiveFollowRosterJob is separate from ingestion so a slow ingestion round cannot delay following a newly opened market.
// Only the replica on duty follows the roster from the source, since a market caps how many symbols can be followed at once; the others relay what it saw.
type LiveFollowRosterJob struct {
	*repeatingRound
}

// NewLiveFollowRosterJob looks at the duty every dutyCheckInterval, or every interval when that is shorter. It switches at
// once when the duty changes, so the places are let go before the next replica takes them, and otherwise refreshes every
// interval; it logs only failures.
func NewLiveFollowRosterJob(
	kCandleFollowUseCase ILiveFollowRefresher,
	jobLeadershipUseCase IJobLeadershipReader,
	interval time.Duration,
	dutyCheckInterval time.Duration,
) *LiveFollowRosterJob {
	// Touched only by the job's own goroutine.
	followingRoster, followingAsRelay, lastRefreshedAt := false, false, time.Time{}

	return &LiveFollowRosterJob{repeatingRound: newRepeatingRound(min(interval, dutyCheckInterval),
		func(executionContext context.Context) {
			asRelay := !jobLeadershipUseCase.IsLeader()
			if followingRoster && followingAsRelay == asRelay && time.Since(lastRefreshedAt) < interval {
				return
			}
			followingRoster, followingAsRelay, lastRefreshedAt = true, asRelay, time.Now()

			if asRelay {
				if relayError := kCandleFollowUseCase.RefreshRelayedFollows(executionContext); relayError != nil {
					log.Printf("live follow roster could not be relayed: %v", relayError)
				}

				return
			}

			if refreshError := kCandleFollowUseCase.RefreshFixedFollows(executionContext); refreshError != nil {
				log.Printf("live follow roster did not run: %v", refreshError)
			}
		})}
}
