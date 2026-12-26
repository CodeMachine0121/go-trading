package _interface

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=i_trading_symbol_reader.go -destination=mocks/mock_i_trading_symbol_reader.go -package=mocks

// ITradingSymbolReader tells the K candles which market a symbol trades on and which symbols are followed.
type ITradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the symbol.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error)
	FindWatched(executionContext context.Context) ([]tradingsymbol.TradingSymbol, error)
}
