package tradingsymbol

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

//go:generate go tool mockgen -source=i_symbol_lookup_proxy.go -destination=i_symbol_lookup_proxy_mock.go -package=tradingsymbol -self_package=github.com/CodeMachine0121/go-trading/internal/tradingsymbol -mock_names=ISymbolLookupProxy=MockSymbolLookupProxy

// ISymbolLookupProxy validates a symbol against the market so typos are refused up front, returning the venue's listing (including its display name).
// An unknown symbol is an unlisted result, not an error; an error means the market could not be reached.
type ISymbolLookupProxy interface {
	LookUpSymbol(
		executionContext context.Context, market market.MarketVo, symbol string,
	) (SymbolListingVo, error)
}
