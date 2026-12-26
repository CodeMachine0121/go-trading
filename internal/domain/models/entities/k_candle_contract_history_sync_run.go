package entities

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// KCandleContractHistorySyncRun has its own table, so its IDs are unrelated to spot run IDs.
type KCandleContractHistorySyncRun struct {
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

func (kCandleContractHistorySyncRun KCandleContractHistorySyncRun) TableName() string {
	return "KCandleContractHistorySyncRuns"
}

// ToDto reuses the spot run's progress shape and adds position statistic progress beside it.
func (kCandleContractHistorySyncRun KCandleContractHistorySyncRun) ToDto() dto.KCandleContractHistorySyncRunDto {
	return dto.KCandleContractHistorySyncRunDto{KCandleHistorySyncRunDto: kcandle.KCandleHistorySyncRunDto{
		ID:                 kCandleContractHistorySyncRun.ID,
		Symbol:             kCandleContractHistorySyncRun.Symbol,
		LookbackDays:       kCandleContractHistorySyncRun.LookbackDays,
		Status:             string(kcandle.NewKCandleHistorySyncRunStatusVo(kCandleContractHistorySyncRun.Status)),
		TotalChunks:        kCandleContractHistorySyncRun.TotalChunks,
		CompletedChunks:    kCandleContractHistorySyncRun.CompletedChunks,
		StoredCount:        kCandleContractHistorySyncRun.StoredCount,
		SkippedCount:       kCandleContractHistorySyncRun.SkippedCount,
		FetchFailureReason: kCandleContractHistorySyncRun.FetchFailureReason,
		FailureReason:      kCandleContractHistorySyncRun.FailureReason,
		StartedAt:          kCandleContractHistorySyncRun.StartedAt.UTC(),
		FinishedAt:         kCandleContractHistorySyncRun.FinishedAt,
	}, PositionStatistic: contractmarketdata.ContractPositionStatisticSyncProgressDto{
		TotalDays:          kCandleContractHistorySyncRun.PositionStatisticTotalDays,
		CompletedDays:      kCandleContractHistorySyncRun.PositionStatisticCompletedDays,
		StoredCount:        kCandleContractHistorySyncRun.PositionStatisticStoredCount,
		SkippedCount:       kCandleContractHistorySyncRun.PositionStatisticSkippedCount,
		FetchFailureReason: kCandleContractHistorySyncRun.PositionStatisticFetchFailureReason,
	}}
}
