package strategyscript

import (
	"context"
	"time"
)

//go:generate go tool mockgen -source=i_published_strategy_script_repository.go -destination=i_published_strategy_script_repository_mock.go -package=strategyscript -self_package=github.com/CodeMachine0121/go-trading/internal/strategyscript -mock_names=IPublishedStrategyScriptRepository=MockPublishedStrategyScriptRepository

// IPublishedStrategyScriptRepository records marketplace publications; publish and withdraw are idempotent end states.
type IPublishedStrategyScriptRepository interface {
	// Publish keeps the original publication moment when the script is already published.
	Publish(executionContext context.Context, strategyScriptID uint, publishedAt time.Time) error
	// Withdraw leaves adopted copies alone; withdrawing an unpublished script is a no-op.
	Withdraw(executionContext context.Context, strategyScriptID uint) error
	// FindOne returns ErrStrategyScriptNotPublished when the script is not on the marketplace.
	FindOne(executionContext context.Context, strategyScriptID uint) (PublishedStrategyScript, error)
}
