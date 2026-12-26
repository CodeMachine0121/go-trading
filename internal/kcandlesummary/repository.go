package kcandlesummary

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=kcandlesummary -self_package=github.com/CodeMachine0121/go-trading/internal/kcandlesummary -mock_names=IWatchedTradingSymbolLister=MockWatchedTradingSymbolLister,IWatchedContractTradingSymbolLister=MockWatchedContractTradingSymbolLister

// IWatchedTradingSymbolLister tells the summary round which spot symbols are followed.
type IWatchedTradingSymbolLister interface {
	FindWatched(executionContext context.Context) ([]tradingsymbol.TradingSymbol, error)
}

// IWatchedContractTradingSymbolLister tells the summary round which contracts are followed.
type IWatchedContractTradingSymbolLister interface {
	FindWatched(executionContext context.Context) ([]tradingsymbol.ContractTradingSymbol, error)
}
