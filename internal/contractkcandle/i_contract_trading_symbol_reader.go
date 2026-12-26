package contractkcandle

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=i_contract_trading_symbol_reader.go -destination=i_contract_trading_symbol_reader_mock.go -package=contractkcandle -self_package=github.com/CodeMachine0121/go-trading/internal/contractkcandle -mock_names=IContractTradingSymbolReader=MockContractTradingSymbolReader

// IContractTradingSymbolReader tells the contract K candles which contracts are followed and whether one is registered.
type IContractTradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the contract.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error)
	FindWatched(executionContext context.Context) ([]tradingsymbol.ContractTradingSymbol, error)
}
