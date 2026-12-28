package strategyscript

import (
	"context"
	"time"
)

// IPublishedStrategyScriptRepository records marketplace publications; publish and withdraw are idempotent end states.
type IPublishedStrategyScriptRepository interface {
	// Publish keeps the original publication moment when the script is already published.
	Publish(executionContext context.Context, strategyScriptID uint, publishedAt time.Time) error
	// Withdraw leaves adopted copies alone; withdrawing an unpublished script is a no-op.
	Withdraw(executionContext context.Context, strategyScriptID uint) error
	// FindByStrategyScript returns ErrStrategyScriptNotPublished when the script is not on the marketplace.
	FindByStrategyScript(executionContext context.Context, strategyScriptID uint) (PublishedStrategyScript, error)
}

// IStrategyScriptRepository enforces name uniqueness and existence at write time so concurrent callers cannot race.
type IStrategyScriptRepository interface {
	// Save returns ErrStrategyScriptNameConflict when another script holds the name.
	Save(executionContext context.Context, strategyScript StrategyScript) (StrategyScript, error)
	// Update keeps identifier and creation time; returns ErrStrategyScriptNotFound or ErrStrategyScriptNameConflict (renaming to its own name is fine).
	Update(executionContext context.Context, strategyScript StrategyScript) (StrategyScript, error)
	// FindByID returns ErrStrategyScriptNotFound when absent.
	FindByID(executionContext context.Context, id uint) (StrategyScript, error)
	// ListByOwner is ordered by name.
	ListByOwner(executionContext context.Context, ownerID uint) ([]StrategyScript, error)
	// ListPublished returns published scripts newest publication first, with owner and publication moment.
	ListPublished(executionContext context.Context) ([]PublishedStrategyScript, error)
	// UpdateUsage writes only the usage; returns ErrStrategyScriptNotFound when absent.
	UpdateUsage(executionContext context.Context, id uint, usage string) (StrategyScript, error)
	// Delete also removes its publication; marketplace copies of it are separate scripts and stay. Returns ErrStrategyScriptNotFound when absent.
	Delete(executionContext context.Context, id uint) error
}

// IStrategyBotReferenceReader tells which strategy bots run a strategy script, so a rewrite of it can be refused or announced.
type IStrategyBotReferenceReader interface {
	// ReadReferencesToStrategyScript counts every bot that runs the script and names the owner's running ones, which the owner can stop.
	ReadReferencesToStrategyScript(
		executionContext context.Context, ownerID uint, strategyScriptID uint,
	) (StrategyScriptReferencesDto, error)
}

// ITradingStrategyNameReader names the trading strategies that compute with a strategy script.
type ITradingStrategyNameReader interface {
	ReadNamesUsingStrategyScript(executionContext context.Context, strategyScriptID uint) ([]string, error)
}

// ISymbolScreeningProfileNameReader names the screening profiles that screen with a strategy script.
type ISymbolScreeningProfileNameReader interface {
	ReadNamesUsingStrategyScript(executionContext context.Context, strategyScriptID uint) ([]string, error)
}
