package strategyscript

import (
	"context"
)

//go:generate go tool mockgen -source=i_strategy_script_repository.go -destination=i_strategy_script_repository_mock.go -package=strategyscript -self_package=github.com/CodeMachine0121/go-trading/internal/strategyscript -mock_names=IStrategyScriptRepository=MockStrategyScriptRepository

// IStrategyScriptRepository enforces name uniqueness and existence at write time so concurrent callers cannot race.
type IStrategyScriptRepository interface {
	// Save returns ErrStrategyScriptNameConflict when another script holds the name.
	Save(executionContext context.Context, strategyScript StrategyScript) (StrategyScript, error)
	// Update keeps identifier and creation time; returns ErrStrategyScriptNotFound or ErrStrategyScriptNameConflict (renaming to its own name is fine).
	Update(executionContext context.Context, strategyScript StrategyScript) (StrategyScript, error)
	// FindOne returns ErrStrategyScriptNotFound when absent.
	FindOne(executionContext context.Context, id uint) (StrategyScript, error)
	// FindAllOwnedBy is ordered by name.
	FindAllOwnedBy(executionContext context.Context, ownerID uint) ([]StrategyScript, error)
	// FindAllPublished returns published scripts newest publication first, with owner and publication moment.
	FindAllPublished(executionContext context.Context) ([]PublishedStrategyScript, error)
	// UpdateUsage writes only the usage; returns ErrStrategyScriptNotFound when absent.
	UpdateUsage(executionContext context.Context, id uint, usage string) (StrategyScript, error)
	// Delete also removes its publication; marketplace copies of it are separate scripts and stay. Returns ErrStrategyScriptNotFound when absent.
	Delete(executionContext context.Context, id uint) error
}
