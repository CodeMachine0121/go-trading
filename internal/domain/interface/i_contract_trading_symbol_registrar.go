package _interface

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=i_contract_trading_symbol_registrar.go -destination=mocks/mock_i_contract_trading_symbol_registrar.go -package=mocks

// IContractTradingSymbolRegistrar makes a contract whose K candle was saved by hand known to the system.
type IContractTradingSymbolRegistrar interface {
	// RegisterAll leaves contracts that are already registered as they are.
	RegisterAll(executionContext context.Context, contractTradingSymbols []tradingsymbol.ContractTradingSymbol) error
}
