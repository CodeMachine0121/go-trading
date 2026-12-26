package _interface

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=i_watched_contract_trading_symbol_lister.go -destination=mocks/mock_i_watched_contract_trading_symbol_lister.go -package=mocks

// IWatchedContractTradingSymbolLister tells the summary round which contracts are followed.
type IWatchedContractTradingSymbolLister interface {
	FindWatched(executionContext context.Context) ([]tradingsymbol.ContractTradingSymbol, error)
}
