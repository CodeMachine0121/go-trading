package _interface

import "context"

//go:generate go tool mockgen -source=i_contract_k_candle_symbol_lister.go -destination=mocks/mock_i_contract_k_candle_symbol_lister.go -package=mocks

// IContractKCandleSymbolLister names the symbols the system holds contract K candles of.
type IContractKCandleSymbolLister interface {
	// FindDistinctSymbols returns each symbol with stored candles once, ordered by name.
	FindDistinctSymbols(executionContext context.Context) ([]string, error)
}
