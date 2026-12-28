package tradingstrategy

import "context"

// ITradingStrategyRepository stores strategies whole; sources and condition nodes never live on their own, so rules are never half-rewritten.
type ITradingStrategyRepository interface {
	// Save creates when the identifier is zero and replaces the whole strategy otherwise.
	Save(
		executionContext context.Context, tradingStrategy TradingStrategy,
	) (TradingStrategy, error)

	// FindByID returns sources and both trees; ownership checks are the domain's job.
	FindByID(executionContext context.Context, id uint) (TradingStrategy, error)

	ListByOwner(
		executionContext context.Context, ownerID uint,
	) ([]TradingStrategy, error)

	// ListNamesByStrategyScript names, in name order, the trading strategies with a signal source naming the script.
	ListNamesByStrategyScript(executionContext context.Context, strategyScriptID uint) ([]string, error)

	// Delete removes sources and condition nodes by cascade.
	Delete(executionContext context.Context, id uint) error

	// ListSummariesByOwnerAndIDs reads only the identifier, owner, name and market kind of the owner's strategies among ids, without sources or trees; an empty list reads nothing.
	ListSummariesByOwnerAndIDs(
		executionContext context.Context, ownerID uint, ids []uint,
	) ([]TradingStrategy, error)
}

// IStrategyBotReferenceReader tells which strategy bots still follow a trading strategy.
type IStrategyBotReferenceReader interface {
	// ReadReferencesTo counts every bot following the trading strategy and names the running ones.
	ReadReferencesTo(executionContext context.Context, tradingStrategyID uint) (TradingStrategyReferencesDto, error)
}
