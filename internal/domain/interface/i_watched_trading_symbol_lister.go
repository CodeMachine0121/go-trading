package _interface

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=i_watched_trading_symbol_lister.go -destination=mocks/mock_i_watched_trading_symbol_lister.go -package=mocks

// IWatchedTradingSymbolLister tells the summary round which spot symbols are followed.
type IWatchedTradingSymbolLister interface {
	FindWatched(executionContext context.Context) ([]tradingsymbol.TradingSymbol, error)
}
