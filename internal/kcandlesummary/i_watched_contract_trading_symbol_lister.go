package kcandlesummary

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=i_watched_contract_trading_symbol_lister.go -destination=i_watched_contract_trading_symbol_lister_mock.go -package=kcandlesummary -self_package=github.com/CodeMachine0121/go-trading/internal/kcandlesummary -mock_names=IWatchedContractTradingSymbolLister=MockWatchedContractTradingSymbolLister

// IWatchedContractTradingSymbolLister tells the summary round which contracts are followed.
type IWatchedContractTradingSymbolLister interface {
	FindWatched(executionContext context.Context) ([]tradingsymbol.ContractTradingSymbol, error)
}
