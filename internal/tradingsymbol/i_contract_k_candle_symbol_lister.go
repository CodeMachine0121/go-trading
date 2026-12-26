package tradingsymbol

import "context"

//go:generate go tool mockgen -source=i_contract_k_candle_symbol_lister.go -destination=i_contract_k_candle_symbol_lister_mock.go -package=tradingsymbol -self_package=github.com/CodeMachine0121/go-trading/internal/tradingsymbol -mock_names=IContractKCandleSymbolLister=MockContractKCandleSymbolLister

// IContractKCandleSymbolLister names the symbols the system holds contract K candles of.
type IContractKCandleSymbolLister interface {
	// FindDistinctSymbols returns each symbol with stored candles once, ordered by name.
	FindDistinctSymbols(executionContext context.Context) ([]string, error)
}
