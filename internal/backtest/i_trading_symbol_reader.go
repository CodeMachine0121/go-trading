package backtest

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=i_trading_symbol_reader.go -destination=i_trading_symbol_reader_mock.go -package=backtest -self_package=github.com/CodeMachine0121/go-trading/internal/backtest -mock_names=ITradingSymbolReader=MockTradingSymbolReader

// ITradingSymbolReader tells a spot replay which market its symbol trades on.
type ITradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the symbol.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error)
}
