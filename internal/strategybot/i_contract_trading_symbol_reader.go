package strategybot

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=i_contract_trading_symbol_reader.go -destination=i_contract_trading_symbol_reader_mock.go -package=strategybot -self_package=github.com/CodeMachine0121/go-trading/internal/strategybot -mock_names=IContractTradingSymbolReader=MockContractTradingSymbolReader

// IContractTradingSymbolReader tells a contract bot what the venue allows for its contracts.
type IContractTradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the contract.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error)
}
