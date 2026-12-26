package _interface

import "context"

//go:generate go tool mockgen -source=i_k_candle_symbol_lister.go -destination=mocks/mock_i_k_candle_symbol_lister.go -package=mocks

// IKCandleSymbolLister names the symbols the system holds spot K candles of.
type IKCandleSymbolLister interface {
	// FindDistinctSymbols returns each symbol with stored candles once, ordered by name.
	FindDistinctSymbols(executionContext context.Context) ([]string, error)
}
