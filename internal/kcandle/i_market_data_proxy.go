package kcandle

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

//go:generate go tool mockgen -source=i_market_data_proxy.go -destination=i_market_data_proxy_mock.go -package=kcandle -self_package=github.com/CodeMachine0121/go-trading/internal/kcandle -mock_names=IMarketDataProxy=MockMarketDataProxy

// IMarketDataProxy fetches K candles for one window, hiding the source's address, symbol spelling, wire format, paging and timeouts.
type IMarketDataProxy interface {
	FetchKCandles(
		executionContext context.Context, window market.KCandleFetchWindowVo,
	) ([]MarketKCandleVo, error)
}
