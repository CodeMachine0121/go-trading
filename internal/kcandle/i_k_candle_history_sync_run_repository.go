package kcandle

import (
	"context"
	"time"
)

//go:generate go tool mockgen -source=i_k_candle_history_sync_run_repository.go -destination=i_k_candle_history_sync_run_repository_mock.go -package=kcandle -self_package=github.com/CodeMachine0121/go-trading/internal/kcandle -mock_names=IKCandleHistorySyncRunRepository=MockKCandleHistorySyncRunRepository

// IKCandleHistorySyncRunRepository persists runs before fetching and updates them as they go, since syncs outlive the request that started them.
type IKCandleHistorySyncRunRepository interface {
	Save(
		executionContext context.Context, syncRun KCandleHistorySyncRun,
	) (KCandleHistorySyncRun, error)
	FindOne(
		executionContext context.Context, id uint,
	) (KCandleHistorySyncRun, bool, error)
	// CountRunning is the source of truth for the concurrency limit, since runs live only as rows.
	CountRunning(executionContext context.Context) (int, error)
	// FailRunningOutside marks running runs failed whose replica is not among liveReplicaNames, since that replica is gone and so is the fetching.
	FailRunningOutside(
		executionContext context.Context, liveReplicaNames []string, reason string, finishedAt time.Time,
	) (int, error)
}
