package marketrouting

import (
	"context"
	"fmt"
	"maps"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// MarketRoutedSymbolLookupProxy asks the source of the market in question whether a symbol exists.
type MarketRoutedSymbolLookupProxy struct {
	symbolLookupProxies map[market.MarketVo]tradingsymbol.ISymbolLookupProxy
}

func NewMarketRoutedSymbolLookupProxy(
	symbolLookupProxies map[market.MarketVo]tradingsymbol.ISymbolLookupProxy,
) *MarketRoutedSymbolLookupProxy {
	return &MarketRoutedSymbolLookupProxy{symbolLookupProxies: maps.Clone(symbolLookupProxies)}
}

// LookUpSymbol fails for an unwired market rather than reporting "no such symbol", since the two mean very different
// things to the caller.
func (p *MarketRoutedSymbolLookupProxy) LookUpSymbol(
	ctx context.Context, market market.MarketVo, symbol string,
) (tradingsymbol.SymbolListingVo, error) {
	symbolLookupProxy, isServed := p.symbolLookupProxies[market]
	if !isServed {
		return tradingsymbol.SymbolListingVo{}, fmt.Errorf(
			"no market data source is wired up for %s", market)
	}

	return symbolLookupProxy.LookUpSymbol(ctx, market, symbol)
}
