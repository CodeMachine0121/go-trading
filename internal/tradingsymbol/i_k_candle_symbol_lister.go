package tradingsymbol

import "context"

//go:generate go tool mockgen -source=i_k_candle_symbol_lister.go -destination=i_k_candle_symbol_lister_mock.go -package=tradingsymbol -self_package=github.com/CodeMachine0121/go-trading/internal/tradingsymbol -mock_names=IKCandleSymbolLister=MockKCandleSymbolLister

// IKCandleSymbolLister names the symbols the system holds spot K candles of.
type IKCandleSymbolLister interface {
	// FindDistinctSymbols returns each symbol with stored candles once, ordered by name.
	FindDistinctSymbols(executionContext context.Context) ([]string, error)
}
