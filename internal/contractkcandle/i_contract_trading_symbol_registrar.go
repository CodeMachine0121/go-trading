package contractkcandle

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=i_contract_trading_symbol_registrar.go -destination=i_contract_trading_symbol_registrar_mock.go -package=contractkcandle -self_package=github.com/CodeMachine0121/go-trading/internal/contractkcandle -mock_names=IContractTradingSymbolRegistrar=MockContractTradingSymbolRegistrar

// IContractTradingSymbolRegistrar makes a contract whose K candle was saved by hand known to the system.
type IContractTradingSymbolRegistrar interface {
	// RegisterAll leaves contracts that are already registered as they are.
	RegisterAll(executionContext context.Context, contractTradingSymbols []tradingsymbol.ContractTradingSymbol) error
}
