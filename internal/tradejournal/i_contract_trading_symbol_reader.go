package tradejournal

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=i_contract_trading_symbol_reader.go -destination=i_contract_trading_symbol_reader_mock.go -package=tradejournal -self_package=github.com/CodeMachine0121/go-trading/internal/tradejournal -mock_names=IContractTradingSymbolReader=MockContractTradingSymbolReader

// IContractTradingSymbolReader tells the contract journal how the contracts it names are registered.
type IContractTradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the contract.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error)
	// FindBySymbols reads several contracts in one call; unregistered symbols are simply absent and an empty list reads nothing.
	FindBySymbols(executionContext context.Context, symbols []string) ([]tradingsymbol.ContractTradingSymbol, error)
}
