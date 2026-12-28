package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

type ContractKCandleHistorySyncRunRepository struct {
	database *gorm.DB
}

func NewContractKCandleHistorySyncRunRepository(
	database *gorm.DB,
) *ContractKCandleHistorySyncRunRepository {
	return &ContractKCandleHistorySyncRunRepository{database: database}
}

// Save writes the whole row; a run has a single writer goroutine, so nothing else can be overwritten.
func (contractKCandleHistorySyncRunRepository *ContractKCandleHistorySyncRunRepository) Save(
	executionContext context.Context, syncRun contractkcandle.ContractKCandleHistorySyncRun,
) (contractkcandle.ContractKCandleHistorySyncRun, error) {
	// Counts are named explicitly so zero values are written rather than skipped.
	saved := contractKCandleHistorySyncRunRepository.database.WithContext(executionContext).
		Select("*").Omit("ID").Save(&syncRun)
	if violatesUniqueIndex(saved.Error, ContractKCandleHistorySyncOneRunningPerSymbolIndex) {
		return contractkcandle.ContractKCandleHistorySyncRun{}, kcandle.KCandleHistorySyncInProgress(syncRun.Symbol)
	}
	if saved.Error != nil {
		return contractkcandle.ContractKCandleHistorySyncRun{}, fmt.Errorf("save contract k candle history sync run: %w", saved.Error)
	}

	return syncRun, nil
}

func (contractKCandleHistorySyncRunRepository *ContractKCandleHistorySyncRunRepository) FindByID(
	executionContext context.Context, id uint,
) (contractkcandle.ContractKCandleHistorySyncRun, bool, error) {
	syncRun := contractkcandle.ContractKCandleHistorySyncRun{}

	found := contractKCandleHistorySyncRunRepository.database.WithContext(executionContext).
		Where(clause.Eq{Column: "id", Value: id}).
		First(&syncRun)
	if errors.Is(found.Error, gorm.ErrRecordNotFound) {
		return contractkcandle.ContractKCandleHistorySyncRun{}, false, nil
	}
	if found.Error != nil {
		return contractkcandle.ContractKCandleHistorySyncRun{}, false,
			fmt.Errorf("find contract k candle history sync run: %w", found.Error)
	}

	return syncRun, true, nil
}

func (contractKCandleHistorySyncRunRepository *ContractKCandleHistorySyncRunRepository) CountRunning(
	executionContext context.Context,
) (int, error) {
	runningCount := int64(0)
	counted := contractKCandleHistorySyncRunRepository.database.WithContext(executionContext).
		Model(&contractkcandle.ContractKCandleHistorySyncRun{}).
		Where(clause.Eq{Column: "status", Value: string(kcandle.KCandleHistorySyncRunning)}).
		Count(&runningCount)
	if counted.Error != nil {
		return 0, fmt.Errorf("count running contract k candle history sync runs: %w", counted.Error)
	}

	return int(runningCount), nil
}

// FailRunningOutside fails, in one statement, every running run left by a replica no longer alive.
func (contractKCandleHistorySyncRunRepository *ContractKCandleHistorySyncRunRepository) FailRunningOutside(
	executionContext context.Context, liveReplicaNames []string, reason string, finishedAt time.Time,
) (int, error) {
	// A replica still alive is still writing its own; GORM's IN clause takes its values loosely typed.
	liveReplicaValues := make([]any, 0, len(liveReplicaNames))
	for _, liveReplicaName := range liveReplicaNames {
		liveReplicaValues = append(liveReplicaValues, liveReplicaName)
	}

	// The finish time is set too, so a swept run does not look still in flight.
	swept := contractKCandleHistorySyncRunRepository.database.WithContext(executionContext).
		Model(&contractkcandle.ContractKCandleHistorySyncRun{}).
		Where(clause.Eq{Column: "status", Value: string(kcandle.KCandleHistorySyncRunning)}).
		Where(clause.Not(clause.IN{Column: "replica_name", Values: liveReplicaValues})).
		Select("status", "failure_reason", "finished_at").
		Updates(contractkcandle.ContractKCandleHistorySyncRun{
			Status:        string(kcandle.KCandleHistorySyncFailed),
			FailureReason: reason,
			FinishedAt:    &finishedAt,
		})
	if swept.Error != nil {
		return 0, fmt.Errorf("fail running contract k candle history sync runs: %w", swept.Error)
	}

	return int(swept.RowsAffected), nil
}
