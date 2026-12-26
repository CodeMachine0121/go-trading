package persistence

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
)

type BacktestRunResultRepository struct {
	database ambientTransactionDatabase
}

func NewBacktestRunResultRepository(database *gorm.DB) *BacktestRunResultRepository {
	return &BacktestRunResultRepository{database: ambientTransactionDatabase{root: database}}
}

func (backtestRunResultRepository *BacktestRunResultRepository) Save(
	executionContext context.Context, result backtest.BacktestRunResult,
) error {
	saved := backtestRunResultRepository.database.within(executionContext).
		Clauses(clause.OnConflict{UpdateAll: true}).
		Create(&result)
	if saved.Error != nil {
		return fmt.Errorf("save backtest run result: %w", saved.Error)
	}

	return nil
}

func (backtestRunResultRepository *BacktestRunResultRepository) FindOne(
	executionContext context.Context, backtestRunID uint,
) (backtest.BacktestRunResult, bool, error) {
	result := backtest.BacktestRunResult{}
	found := backtestRunResultRepository.database.within(executionContext).
		Where(clause.Eq{Column: "backtest_run_id", Value: backtestRunID}).
		First(&result)
	if errors.Is(found.Error, gorm.ErrRecordNotFound) {
		return backtest.BacktestRunResult{}, false, nil
	}
	if found.Error != nil {
		return backtest.BacktestRunResult{}, false, fmt.Errorf("find backtest run result: %w", found.Error)
	}

	return result, true, nil
}
