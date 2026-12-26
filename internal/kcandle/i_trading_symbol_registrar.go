package kcandle

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=i_trading_symbol_registrar.go -destination=i_trading_symbol_registrar_mock.go -package=kcandle -self_package=github.com/CodeMachine0121/go-trading/internal/kcandle -mock_names=ITradingSymbolRegistrar=MockTradingSymbolRegistrar

// ITradingSymbolRegistrar makes a symbol whose K candle was saved by hand known to the system.
type ITradingSymbolRegistrar interface {
	// RegisterAll leaves symbols that are already registered as they are.
	RegisterAll(executionContext context.Context, tradingSymbols []tradingsymbol.TradingSymbol) error
}
