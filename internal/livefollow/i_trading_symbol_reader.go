package livefollow

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=i_trading_symbol_reader.go -destination=i_trading_symbol_reader_mock.go -package=livefollow -self_package=github.com/CodeMachine0121/go-trading/internal/livefollow -mock_names=ITradingSymbolReader=MockTradingSymbolReader

// ITradingSymbolReader tells the live follow which market a spot symbol trades on and which symbols are followed.
type ITradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the symbol.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error)
	// FindWatched is ordered by registration time, which is how a market that limits the follows gives its places away.
	FindWatched(executionContext context.Context) ([]tradingsymbol.TradingSymbol, error)
}
