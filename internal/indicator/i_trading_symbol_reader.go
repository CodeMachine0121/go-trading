package indicator

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=i_trading_symbol_reader.go -destination=i_trading_symbol_reader_mock.go -package=indicator -self_package=github.com/CodeMachine0121/go-trading/internal/indicator -mock_names=ITradingSymbolReader=MockTradingSymbolReader

// ITradingSymbolReader tells the indicator calculation which market a spot symbol trades on.
type ITradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the symbol.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error)
}
