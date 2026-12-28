package kcandlesummary

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// IWatchedTradingSymbolLister tells the summary round which spot symbols are followed.
type IWatchedTradingSymbolLister interface {
	ListWatched(executionContext context.Context) ([]tradingsymbol.TradingSymbol, error)
}

// IWatchedContractTradingSymbolLister tells the summary round which contracts are followed.
type IWatchedContractTradingSymbolLister interface {
	ListWatched(executionContext context.Context) ([]tradingsymbol.ContractTradingSymbol, error)
}
