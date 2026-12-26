package kcandle

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=i_trading_symbol_reader.go -destination=i_trading_symbol_reader_mock.go -package=kcandle -self_package=github.com/CodeMachine0121/go-trading/internal/kcandle -mock_names=ITradingSymbolReader=MockTradingSymbolReader

// ITradingSymbolReader tells the K candles which market a symbol trades on and which symbols are followed.
type ITradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the symbol.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error)
	FindWatched(executionContext context.Context) ([]tradingsymbol.TradingSymbol, error)
}
