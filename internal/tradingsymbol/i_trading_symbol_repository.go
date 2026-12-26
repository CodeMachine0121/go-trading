package tradingsymbol

import (
	"context"
)

//go:generate go tool mockgen -source=i_trading_symbol_repository.go -destination=i_trading_symbol_repository_mock.go -package=tradingsymbol -self_package=github.com/CodeMachine0121/go-trading/internal/tradingsymbol -mock_names=ITradingSymbolRepository=MockTradingSymbolRepository

// ITradingSymbolRepository stores and retrieves the markets the system knows about.
type ITradingSymbolRepository interface {
	// FindAll is ordered by name.
	FindAll(executionContext context.Context) ([]TradingSymbol, error)
	// FindWatched is ordered by registration time (how follow-limited markets allocate places), ties broken by name.
	FindWatched(executionContext context.Context) ([]TradingSymbol, error)
	FindBySymbol(executionContext context.Context, symbol string) (TradingSymbol, bool, error)
	// Save replaces any symbol with the same name, making re-adding a no-op.
	Save(executionContext context.Context, tradingSymbol TradingSymbol) error
	// RegisterAll ignores already-registered symbols so concurrent migrations do not fail.
	RegisterAll(executionContext context.Context, tradingSymbols []TradingSymbol) error
}
