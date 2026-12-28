package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

type PublishedStrategyScriptRepository struct {
	database *gorm.DB
}

func NewPublishedStrategyScriptRepository(database *gorm.DB) *PublishedStrategyScriptRepository {
	return &PublishedStrategyScriptRepository{database: database}
}

// Publish inserts with ON CONFLICT DO NOTHING, so concurrent publishes yield one row and the original publish time is preserved.
func (r *PublishedStrategyScriptRepository) Publish(
	executionContext context.Context, strategyScriptID uint, publishedAt time.Time,
) error {
	publication := strategyscript.PublishedStrategyScript{StrategyScriptID: strategyScriptID, PublishedAt: publishedAt.UTC()}

	result := r.database.WithContext(executionContext).
		Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "strategy_id"}}, DoNothing: true}).
		Create(&publication)
	if result.Error != nil {
		return fmt.Errorf("publish strategy script: %w", result.Error)
	}

	return nil
}

// Withdraw deletes the listing; copies already adopted are their adopters' own and stay. Withdrawing an unpublished script is not an error.
func (r *PublishedStrategyScriptRepository) Withdraw(
	executionContext context.Context, strategyScriptID uint,
) error {
	result := r.database.WithContext(executionContext).
		Where(clause.Eq{Column: "strategy_id", Value: strategyScriptID}).
		Delete(&strategyscript.PublishedStrategyScript{})
	if result.Error != nil {
		return fmt.Errorf("withdraw strategy script: %w", result.Error)
	}

	return nil
}

func (r *PublishedStrategyScriptRepository) FindByStrategyScript(
	executionContext context.Context, strategyScriptID uint,
) (strategyscript.PublishedStrategyScript, error) {
	publication := strategyscript.PublishedStrategyScript{}

	result := r.database.WithContext(executionContext).
		Where(clause.Eq{Column: "strategy_id", Value: strategyScriptID}).
		First(&publication)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished
	}
	if result.Error != nil {
		return strategyscript.PublishedStrategyScript{}, fmt.Errorf("find published strategy script: %w", result.Error)
	}

	return publication, nil
}
