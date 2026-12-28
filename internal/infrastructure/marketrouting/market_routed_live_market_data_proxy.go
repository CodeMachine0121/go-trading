package marketrouting

import (
	"context"
	"fmt"
	"maps"

	"github.com/CodeMachine0121/go-trading/internal/livefollow"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// MarketRoutedLiveMarketDataProxy routes each live feed to the source serving its market.
type MarketRoutedLiveMarketDataProxy struct {
	liveMarketDataProxies map[market.MarketVo]livefollow.ILiveMarketDataProxy
}

func NewMarketRoutedLiveMarketDataProxy(
	liveMarketDataProxies map[market.MarketVo]livefollow.ILiveMarketDataProxy,
) *MarketRoutedLiveMarketDataProxy {
	return &MarketRoutedLiveMarketDataProxy{liveMarketDataProxies: maps.Clone(liveMarketDataProxies)}
}

func (p *MarketRoutedLiveMarketDataProxy) FollowKCandles(
	executionContext context.Context, channel tradingsymbol.LiveFollowChannelVo,
) (<-chan livefollow.LiveKCandleVo, error) {
	liveMarketDataProxy, isServed := p.
		liveMarketDataProxies[channel.Market]
	if !isServed {
		return nil, fmt.Errorf("no live market data source is wired up for %s", channel.Market)
	}

	return liveMarketDataProxy.FollowKCandles(executionContext, channel)
}
