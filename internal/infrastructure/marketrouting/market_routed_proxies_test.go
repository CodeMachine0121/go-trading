package marketrouting

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/livefollow"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

var (
	routedWindowStart = time.Date(2026, 8, 30, 9, 0, 0, 0, time.UTC)
	routedWindowEnd   = time.Date(2026, 8, 30, 9, 20, 0, 0, time.UTC)
)

func TestMarketRoutedMarketDataProxy_FetchingIsSentToTheSourceThatServesTheWindowsMarket(t *testing.T) {
	taiwanSource := kcandle.NewMockMarketDataProxy(t)
	cryptoSource := kcandle.NewMockMarketDataProxy(t)
	window := market.NewKCandleFetchWindowVo(
		"2330", market.MarketTaiwanStock, routedWindowStart, routedWindowEnd)
	// No expectation on the other source, so asking it fails the test.
	taiwanSource.EXPECT().FetchKCandles(mock.Anything, window).
		Return([]kcandle.MarketKCandleVo{{Symbol: "2330"}}, nil).Once()

	marketKCandles, err := NewMarketRoutedMarketDataProxy(
		map[market.MarketVo]kcandle.IMarketDataProxy{
			market.MarketTaiwanStock: taiwanSource,
			market.MarketCrypto:      cryptoSource,
		}).FetchKCandles(t.Context(), window)

	require.NoError(t, err)
	require.Len(t, marketKCandles, 1)
	assert.Equal(t, "2330", marketKCandles[0].Symbol)
}

func TestMarketRoutedMarketDataProxy_FetchingForAMarketWithNoSourceIsAFailureRatherThanNothing(t *testing.T) {
	marketKCandles, err := NewMarketRoutedMarketDataProxy(
		map[market.MarketVo]kcandle.IMarketDataProxy{}).
		FetchKCandles(t.Context(), market.NewKCandleFetchWindowVo(
			"2330", market.MarketTaiwanStock, routedWindowStart, routedWindowEnd))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "taiwanStock")
	assert.Empty(t, marketKCandles)
}

func TestMarketRoutedLiveMarketDataProxy_FollowingIsSentToTheSourceThatServesTheTargetsMarket(t *testing.T) {
	taiwanSource := livefollow.NewMockLiveMarketDataProxy(t)
	cryptoSource := livefollow.NewMockLiveMarketDataProxy(t)
	target := tradingsymbol.NewLiveFollowChannelVo(market.MarketTaiwanStock, []string{"2330"})
	feed := make(chan livefollow.LiveKCandleVo)
	taiwanSource.EXPECT().FollowKCandles(mock.Anything, target).Return(feed, nil).Once()

	liveKCandles, err := NewMarketRoutedLiveMarketDataProxy(
		map[market.MarketVo]livefollow.ILiveMarketDataProxy{
			market.MarketTaiwanStock: taiwanSource,
			market.MarketCrypto:      cryptoSource,
		}).FollowKCandles(t.Context(), target)

	require.NoError(t, err)
	assert.NotNil(t, liveKCandles)
}

func TestMarketRoutedLiveMarketDataProxy_FollowingAMarketWithNoSourceIsAFailure(t *testing.T) {
	_, err := NewMarketRoutedLiveMarketDataProxy(
		map[market.MarketVo]livefollow.ILiveMarketDataProxy{}).
		FollowKCandles(t.Context(), tradingsymbol.NewLiveFollowChannelVo(market.MarketTaiwanStock, []string{"2330"}))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "taiwanStock")
}

func TestMarketRoutedSymbolLookupProxy_ALookupIsSentToTheSourceThatServesThatMarket(t *testing.T) {
	taiwanSource := tradingsymbol.NewMockSymbolLookupProxy(t)
	cryptoSource := tradingsymbol.NewMockSymbolLookupProxy(t)
	taiwanSource.EXPECT().LookUpSymbol(mock.Anything, market.MarketTaiwanStock, "2330").
		Return(tradingsymbol.SymbolListingVo{IsListed: true, DisplayName: "台積電"}, nil).Once()

	listing, err := NewMarketRoutedSymbolLookupProxy(
		map[market.MarketVo]tradingsymbol.ISymbolLookupProxy{
			market.MarketTaiwanStock: taiwanSource,
			market.MarketCrypto:      cryptoSource,
		}).LookUpSymbol(t.Context(), market.MarketTaiwanStock, "2330")

	require.NoError(t, err)
	assert.True(t, listing.IsListed)
	// Routing never alters what the source answered.
	assert.Equal(t, "台積電", listing.DisplayName)
}

func TestMarketRoutedSymbolLookupProxy_ALookupForAMarketWithNoSourceIsAFailureRatherThanANo(t *testing.T) {
	listing, err := NewMarketRoutedSymbolLookupProxy(
		map[market.MarketVo]tradingsymbol.ISymbolLookupProxy{}).
		LookUpSymbol(t.Context(), market.MarketTaiwanStock, "2330")

	require.Error(t, err)
	assert.False(t, listing.IsListed)
}

func TestMarketRoutedMarketDataProxy_RoutingWorksFromItsOwnCopyOfTheSources(t *testing.T) {
	// The map is copied, so a later change by its owner does not repoint routing.
	taiwanSource := kcandle.NewMockMarketDataProxy(t)
	window := market.NewKCandleFetchWindowVo("2330", market.MarketTaiwanStock, routedWindowStart, routedWindowEnd)
	taiwanSource.EXPECT().FetchKCandles(mock.Anything, window).
		Return([]kcandle.MarketKCandleVo{}, nil).Once()

	sources := map[market.MarketVo]kcandle.IMarketDataProxy{market.MarketTaiwanStock: taiwanSource}
	marketRoutedMarketDataProxy := NewMarketRoutedMarketDataProxy(sources)
	delete(sources, market.MarketTaiwanStock)

	_, err := marketRoutedMarketDataProxy.FetchKCandles(t.Context(), window)

	require.NoError(t, err)
}
