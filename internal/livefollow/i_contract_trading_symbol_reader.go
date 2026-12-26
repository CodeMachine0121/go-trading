package livefollow

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=i_contract_trading_symbol_reader.go -destination=i_contract_trading_symbol_reader_mock.go -package=livefollow -self_package=github.com/CodeMachine0121/go-trading/internal/livefollow -mock_names=IContractTradingSymbolReader=MockContractTradingSymbolReader

// IContractTradingSymbolReader tells the live follow whether a contract is registered and followed.
type IContractTradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the contract.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error)
}
