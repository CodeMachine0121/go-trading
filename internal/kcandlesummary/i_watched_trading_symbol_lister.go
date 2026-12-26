package kcandlesummary

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=i_watched_trading_symbol_lister.go -destination=i_watched_trading_symbol_lister_mock.go -package=kcandlesummary -self_package=github.com/CodeMachine0121/go-trading/internal/kcandlesummary -mock_names=IWatchedTradingSymbolLister=MockWatchedTradingSymbolLister

// IWatchedTradingSymbolLister tells the summary round which spot symbols are followed.
type IWatchedTradingSymbolLister interface {
	FindWatched(executionContext context.Context) ([]tradingsymbol.TradingSymbol, error)
}
