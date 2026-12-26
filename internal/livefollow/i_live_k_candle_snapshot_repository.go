package livefollow

import (
	"context"
	"time"
)

//go:generate go tool mockgen -source=i_live_k_candle_snapshot_repository.go -destination=i_live_k_candle_snapshot_repository_mock.go -package=livefollow -self_package=github.com/CodeMachine0121/go-trading/internal/livefollow -mock_names=ILiveKCandleSnapshotRepository=MockLiveKCandleSnapshotRepository

// ILiveKCandleSnapshotRepository holds the latest the replica on duty saw of each rostered symbol's minute, read by the rest.
type ILiveKCandleSnapshotRepository interface {
	// Save replaces that symbol's snapshot of that minute.
	Save(executionContext context.Context, snapshot LiveKCandleSnapshot) error

	// FindObservedAfter returns the symbols' snapshots seen after since, oldest minute first, then oldest sighting.
	FindObservedAfter(
		executionContext context.Context, symbols []string, since time.Time,
	) ([]LiveKCandleSnapshot, error)

	// DeleteObservedBefore drops snapshots nobody can still need.
	DeleteObservedBefore(executionContext context.Context, cutoff time.Time) error
}
