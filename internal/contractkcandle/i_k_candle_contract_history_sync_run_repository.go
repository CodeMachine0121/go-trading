package contractkcandle

import (
	"context"
	"time"
)

//go:generate go tool mockgen -source=i_k_candle_contract_history_sync_run_repository.go -destination=i_k_candle_contract_history_sync_run_repository_mock.go -package=contractkcandle -self_package=github.com/CodeMachine0121/go-trading/internal/contractkcandle -mock_names=IKCandleContractHistorySyncRunRepository=MockKCandleContractHistorySyncRunRepository

// IKCandleContractHistorySyncRunRepository persists runs before the first fetch, since the row is the only record of work in progress.
type IKCandleContractHistorySyncRunRepository interface {
	Save(
		executionContext context.Context, syncRun KCandleContractHistorySyncRun,
	) (KCandleContractHistorySyncRun, error)
	FindOne(
		executionContext context.Context, id uint,
	) (KCandleContractHistorySyncRun, bool, error)
	CountRunning(executionContext context.Context) (int, error)
	// FailRunningOutside closes running runs whose replica is not among liveReplicaNames, since that replica is gone and so is the fetching.
	FailRunningOutside(
		executionContext context.Context, liveReplicaNames []string, reason string, finishedAt time.Time,
	) (int, error)
}
