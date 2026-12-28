package contractkcandle

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// ContractKCandleHistorySyncRun has its own table, so its IDs are unrelated to spot run IDs.
type ContractKCandleHistorySyncRun struct {
	ID           uint   `gorm:"column:id;primaryKey"`
	Symbol       string `gorm:"column:symbol;type:text;not null;index:idx_k_candle_contract_history_sync_runs_symbol"`
	LookbackDays int    `gorm:"column:lookback_days;not null"`
	Status       string `gorm:"column:status;type:text;not null;index:idx_k_candle_contract_history_sync_runs_status"`
	// ReplicaName is the replica running the sync, so only that replica vanishing marks it interrupted.
	ReplicaName string `gorm:"column:replica_name;size:255;not null;default:''"`

	TotalChunks     int `gorm:"column:total_chunks;not null"`
	CompletedChunks int `gorm:"column:completed_chunks;not null"`
	StoredCount     int `gorm:"column:stored_count;not null"`
	SkippedCount    int `gorm:"column:skipped_count;not null"`

	// FetchFailureReason is the source refusing and FailureReason is this system breaking;
	// they are never merged.
	FetchFailureReason string     `gorm:"column:fetch_failure_reason;type:text;not null;default:''"`
	FailureReason      string     `gorm:"column:failure_reason;type:text;not null;default:''"`
	StartedAt          time.Time  `gorm:"column:started_at;not null"`
	FinishedAt         *time.Time `gorm:"column:finished_at"`

	// Position statistic progress is counted apart from candles and defaults to zero for
	// older rows.
	PositionStatisticTotalDays          int    `gorm:"column:position_statistic_total_days;not null;default:0"`
	PositionStatisticCompletedDays      int    `gorm:"column:position_statistic_completed_days;not null;default:0"`
	PositionStatisticStoredCount        int    `gorm:"column:position_statistic_stored_count;not null;default:0"`
	PositionStatisticSkippedCount       int    `gorm:"column:position_statistic_skipped_count;not null;default:0"`
	PositionStatisticFetchFailureReason string `gorm:"column:position_statistic_fetch_failure_reason;type:text;not null;default:''"`
}

func (c ContractKCandleHistorySyncRun) TableName() string {
	return "KCandleContractHistorySyncRuns"
}

// ToDto reuses the spot run's progress shape and adds position statistic progress beside it.
func (c ContractKCandleHistorySyncRun) ToDto() ContractKCandleHistorySyncRunDto {
	return ContractKCandleHistorySyncRunDto{KCandleHistorySyncRunDto: kcandle.KCandleHistorySyncRunDto{
		ID:                 c.ID,
		Symbol:             c.Symbol,
		LookbackDays:       c.LookbackDays,
		Status:             string(kcandle.NewKCandleHistorySyncRunStatusVo(c.Status)),
		TotalChunks:        c.TotalChunks,
		CompletedChunks:    c.CompletedChunks,
		StoredCount:        c.StoredCount,
		SkippedCount:       c.SkippedCount,
		FetchFailureReason: c.FetchFailureReason,
		FailureReason:      c.FailureReason,
		StartedAt:          c.StartedAt.UTC(),
		FinishedAt:         c.FinishedAt,
	}, PositionStatistic: contractmarketdata.ContractPositionStatisticSyncProgressDto{
		TotalDays:          c.PositionStatisticTotalDays,
		CompletedDays:      c.PositionStatisticCompletedDays,
		StoredCount:        c.PositionStatisticStoredCount,
		SkippedCount:       c.PositionStatisticSkippedCount,
		FetchFailureReason: c.PositionStatisticFetchFailureReason,
	}}
}
