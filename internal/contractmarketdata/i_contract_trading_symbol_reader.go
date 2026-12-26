package contractmarketdata

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=i_contract_trading_symbol_reader.go -destination=i_contract_trading_symbol_reader_mock.go -package=contractmarketdata -self_package=github.com/CodeMachine0121/go-trading/internal/contractmarketdata -mock_names=IContractTradingSymbolReader=MockContractTradingSymbolReader

// IContractTradingSymbolReader tells the contract market data which contracts are registered and which are followed.
type IContractTradingSymbolReader interface {
	FindAll(executionContext context.Context) ([]tradingsymbol.ContractTradingSymbol, error)
	FindWatched(executionContext context.Context) ([]tradingsymbol.ContractTradingSymbol, error)
	// FindBySymbol returns false when nobody registered the contract.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error)
}
