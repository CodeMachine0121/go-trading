package marketdata_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/marketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/livefollow"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

var (
	routedWindowStart = time.Date(2026, 8, 30, 9, 0, 0, 0, time.UTC)
	routedWindowEnd   = time.Date(2026, 8, 30, 9, 20, 0, 0, time.UTC)
)

func TestFetchingIsSentToTheSourceThatServesTheWindowsMarket(t *testing.T) {
	mockController := gomock.NewController(t)
	taiwanSource := kcandle.NewMockMarketDataProxy(mockController)
	cryptoSource := kcandle.NewMockMarketDataProxy(mockController)
	window := market.NewKCandleFetchWindowVo(
		"2330", market.MarketTaiwanStock, routedWindowStart, routedWindowEnd)
	// No expectation on the other source, so asking it fails the test.
	taiwanSource.EXPECT().FetchKCandles(gomock.Any(), window).
		Return([]kcandle.MarketKCandleVo{{Symbol: "2330"}}, nil)

	marketKCandles, fetchError := marketdata.NewMarketRoutedMarketDataProxy(
		map[market.MarketVo]kcandle.IMarketDataProxy{
			market.MarketTaiwanStock: taiwanSource,
			market.MarketCrypto:      cryptoSource,
		}).FetchKCandles(t.Context(), window)

	require.NoError(t, fetchError)
	require.Len(t, marketKCandles, 1)
	assert.Equal(t, "2330", marketKCandles[0].Symbol)
}

func TestFetchingForAMarketWithNoSourceIsAFailureRatherThanNothing(t *testing.T) {
	marketKCandles, fetchError := marketdata.NewMarketRoutedMarketDataProxy(
		map[market.MarketVo]kcandle.IMarketDataProxy{}).
		FetchKCandles(t.Context(), market.NewKCandleFetchWindowVo(
			"2330", market.MarketTaiwanStock, routedWindowStart, routedWindowEnd))

	require.Error(t, fetchError)
	assert.Contains(t, fetchError.Error(), "taiwanStock")
	assert.Empty(t, marketKCandles)
}

func TestFollowingIsSentToTheSourceThatServesTheTargetsMarket(t *testing.T) {
	mockController := gomock.NewController(t)
	taiwanSource := livefollow.NewMockLiveMarketDataProxy(mockController)
	cryptoSource := livefollow.NewMockLiveMarketDataProxy(mockController)
	target := tradingsymbol.NewLiveFollowChannelVo(market.MarketTaiwanStock, []string{"2330"})
	feed := make(chan livefollow.LiveKCandleVo)
	taiwanSource.EXPECT().FollowKCandles(gomock.Any(), target).Return(feed, nil)

	liveKCandles, followError := marketdata.NewMarketRoutedLiveMarketDataProxy(
		map[market.MarketVo]livefollow.ILiveMarketDataProxy{
			market.MarketTaiwanStock: taiwanSource,
			market.MarketCrypto:      cryptoSource,
		}).FollowKCandles(t.Context(), target)

	require.NoError(t, followError)
	assert.NotNil(t, liveKCandles)
}

func TestFollowingAMarketWithNoSourceIsAFailure(t *testing.T) {
	_, followError := marketdata.NewMarketRoutedLiveMarketDataProxy(
		map[market.MarketVo]livefollow.ILiveMarketDataProxy{}).
		FollowKCandles(t.Context(), tradingsymbol.NewLiveFollowChannelVo(market.MarketTaiwanStock, []string{"2330"}))

	require.Error(t, followError)
	assert.Contains(t, followError.Error(), "taiwanStock")
}

func TestALookupIsSentToTheSourceThatServesThatMarket(t *testing.T) {
	mockController := gomock.NewController(t)
	taiwanSource := tradingsymbol.NewMockSymbolLookupProxy(mockController)
	cryptoSource := tradingsymbol.NewMockSymbolLookupProxy(mockController)
	taiwanSource.EXPECT().LookUpSymbol(gomock.Any(), market.MarketTaiwanStock, "2330").
		Return(tradingsymbol.SymbolListingVo{IsListed: true, DisplayName: "台積電"}, nil)

	listing, lookupError := marketdata.NewMarketRoutedSymbolLookupProxy(
		map[market.MarketVo]tradingsymbol.ISymbolLookupProxy{
			market.MarketTaiwanStock: taiwanSource,
			market.MarketCrypto:      cryptoSource,
		}).LookUpSymbol(t.Context(), market.MarketTaiwanStock, "2330")

	require.NoError(t, lookupError)
	assert.True(t, listing.IsListed)
	// Routing never alters what the source answered.
	assert.Equal(t, "台積電", listing.DisplayName)
}

func TestALookupForAMarketWithNoSourceIsAFailureRatherThanANo(t *testing.T) {
	listing, lookupError := marketdata.NewMarketRoutedSymbolLookupProxy(
		map[market.MarketVo]tradingsymbol.ISymbolLookupProxy{}).
		LookUpSymbol(t.Context(), market.MarketTaiwanStock, "2330")

	require.Error(t, lookupError)
	assert.False(t, listing.IsListed)
}

func TestRoutingWorksFromItsOwnCopyOfTheSources(t *testing.T) {
	// The map is copied, so a later change by its owner does not repoint routing.
	mockController := gomock.NewController(t)
	taiwanSource := kcandle.NewMockMarketDataProxy(mockController)
	window := market.NewKCandleFetchWindowVo("2330", market.MarketTaiwanStock, routedWindowStart, routedWindowEnd)
	taiwanSource.EXPECT().FetchKCandles(gomock.Any(), window).
		Return([]kcandle.MarketKCandleVo{}, nil)

	sources := map[market.MarketVo]kcandle.IMarketDataProxy{market.MarketTaiwanStock: taiwanSource}
	marketRoutedMarketDataProxy := marketdata.NewMarketRoutedMarketDataProxy(sources)
	delete(sources, market.MarketTaiwanStock)

	_, fetchError := marketRoutedMarketDataProxy.FetchKCandles(t.Context(), window)

	require.NoError(t, fetchError)
}
