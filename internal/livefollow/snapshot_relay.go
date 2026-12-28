package livefollow

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// kCandleSnapshotRelay is the live line of a replica off duty: it reads the snapshots the replica on duty writes, so a market with limited places is followed from the source only once.
// Each minute's snapshot is passed on in order, so a closing candle is never lost to the next one; a snapshot is passed once, and only while recent,
// so when the replica on duty goes silent the line goes silent too and the feed tells viewers it stalled, instead of replaying an old candle as live.
type kCandleSnapshotRelay struct {
	liveKCandleSnapshotRepository ILiveKCandleSnapshotRepository
	now                           func() time.Time
	interval                      time.Duration
	// freshFor is how recent a snapshot must be to count as live; older ones are what an outage left behind.
	freshFor time.Duration
	cursor   *kCandleSnapshotCursor
}

func newKCandleSnapshotRelay(
	liveKCandleSnapshotRepository ILiveKCandleSnapshotRepository,
	now func() time.Time,
	interval time.Duration,
	freshFor time.Duration,
) kCandleSnapshotRelay {
	return kCandleSnapshotRelay{
		liveKCandleSnapshotRepository: liveKCandleSnapshotRepository,
		now:                           now,
		interval:                      interval,
		freshFor:                      freshFor,
		cursor:                        newKCandleSnapshotCursor(),
	}
}

func (kCandleSnapshotRelay kCandleSnapshotRelay) FollowKCandles(
	executionContext context.Context, channel tradingsymbol.LiveFollowChannelVo,
) (<-chan LiveKCandleVo, error) {
	liveKCandles := make(chan LiveKCandleVo, len(channel.Symbols))

	go func() {
		defer close(liveKCandles)

		ticker := time.NewTicker(kCandleSnapshotRelay.interval)
		defer ticker.Stop()

		for {
			since := kCandleSnapshotRelay.cursor.of(
				channel.Key, kCandleSnapshotRelay.now().Add(-kCandleSnapshotRelay.freshFor))
			snapshots, findError := kCandleSnapshotRelay.liveKCandleSnapshotRepository.ListObservedAfter(
				executionContext, channel.Symbols, since)
			// A read that fails ends the line, so the feed reconnects with its usual back-off.
			if findError != nil {
				return
			}

			for _, snapshot := range snapshots {
				kCandleSnapshotRelay.cursor.advance(channel.Key, snapshot.ObservedAt)

				select {
				case liveKCandles <- snapshot.ToLiveKCandleVo():
				case <-executionContext.Done():
					return
				}
			}

			select {
			case <-executionContext.Done():
				return
			case <-ticker.C:
			}
		}
	}()

	return liveKCandles, nil
}
