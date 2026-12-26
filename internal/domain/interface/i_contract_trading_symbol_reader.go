package _interface

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=i_contract_trading_symbol_reader.go -destination=mocks/mock_i_contract_trading_symbol_reader.go -package=mocks

// IContractTradingSymbolReader tells the live follow whether a contract is registered and followed.
type IContractTradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the contract.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error)
}
