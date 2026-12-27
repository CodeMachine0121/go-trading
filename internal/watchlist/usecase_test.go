package watchlist

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type watchlistApplicationUnderTest struct {
	watchlistUseCase        *WatchlistUseCase
	tradingSymbolRepository *tradingsymbol.MockTradingSymbolRepository
	kCandleRepository       *kcandle.MockKCandleRepository
	symbolLookupProxy       *tradingsymbol.MockSymbolLookupProxy
	marketDataProxy         *kcandle.MockMarketDataProxy
}

// newWatchlistUseCaseUnderTest wires the real use cases, mocking only storage.
func newWatchlistUseCaseUnderTest(t *testing.T) watchlistApplicationUnderTest {
	controller := gomock.NewController(t)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	kCandleRepository := kcandle.NewMockKCandleRepository(controller)

	symbolLookupProxy := tradingsymbol.NewMockSymbolLookupProxy(t)
	marketDataProxy := kcandle.NewMockMarketDataProxy(controller)

	return watchlistApplicationUnderTest{
		watchlistUseCase: NewWatchlistUseCase(
			tradingsymbol.NewTradingSymbolUseCase(
				tradingSymbolRepository, kCandleRepository,
				symbolLookupProxy, watchlistNow,
				watchlistMarketCatalog()), kcandle.NewKCandleIngestionUseCase(
				kCandleRepository, kcandle.NewMockKCandleHistorySyncRunRepository(controller), tradingSymbolRepository,
				marketDataProxy, watchlistNow, testsupport.NeverSleeps(t),
				watchlistMarketCatalog(), 5, time.Hour, 2, "replica-under-test")),
		tradingSymbolRepository: tradingSymbolRepository,
		kCandleRepository:       kCandleRepository,
		symbolLookupProxy:       symbolLookupProxy,
		marketDataProxy:         marketDataProxy,
	}
}

// watchlistNow is a fixed moment, so registration times are stated rather than read from the wall clock.
func watchlistNow() time.Time {
	return time.Date(2026, 9, 7, 1, 0, 0, 0, time.UTC)
}

func watchlistMarketCatalog() market.MarketCatalogDomain {
	return market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
		market.MarketCrypto: {},
		// A closing market is included because it is the one that needs a catch-up on joining the
		// watchlist.
		market.MarketTaiwanStock: {
			TradingSession: market.TradingSessionVo{
				Location:   time.FixedZone("Asia/Taipei", 8*60*60),
				DailyStart: 9 * time.Hour,
				DailyEnd:   13*time.Hour + 30*time.Minute,
				Weekdays: []time.Weekday{
					time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday,
				},
			},
			FollowsFixedRoster:         true,
			SimultaneousChannelCeiling: 1,
			SymbolsPerLiveChannel:      5,
		},
	})
}

func TestWatchlistUseCaseAddToWatchlist(t *testing.T) {
	t.Run("catches the symbol up on the spot, without waiting for a round", func(t *testing.T) {
		// Adding also catches the symbol up, or the chart stays empty until the next round (or next
		// start-up after the close).
		fixture := newWatchlistUseCaseUnderTest(t)
		fixture.symbolLookupProxy.EXPECT().
			LookUpSymbol(mock.Anything, market.MarketCrypto, "BTCUSDT").Return(tradingsymbol.SymbolListingVo{IsListed: true}, nil).Once()
		fixture.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").
			Return(tradingsymbol.TradingSymbol{}, false, nil).Once()
		fixture.tradingSymbolRepository.EXPECT().Save(mock.Anything, mock.Anything).Return(nil).Once()
		fixture.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").Return(
			tradingsymbol.TradingSymbol{
				Symbol: "BTCUSDT", Market: string(market.MarketCrypto), IsWatched: true,
			}, true, nil).Once()
		fixture.kCandleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
			Return([]kcandle.KCandle{}, nil)
		caughtUp := make(chan struct{}, 1)
		fixture.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, _ market.KCandleFetchWindowVo) ([]kcandle.MarketKCandleVo, error) {
				caughtUp <- struct{}{}

				return []kcandle.MarketKCandleVo{}, nil
			})

		addError := fixture.watchlistUseCase.AddToWatchlist(
			t.Context(), tradingsymbol.WatchlistEntryDto{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)})

		assert.NoError(t, addError)
		assert.Len(t, caughtUp, 1, "加進觀察清單之後應該立刻去補那一檔，而不是等下一輪")
	})

	t.Run("a catch-up that fails does not undo the add", func(t *testing.T) {
		// The symbol stays on the watchlist and the ordinary rounds will catch it up, so this is
		// not reported as a failure.
		fixture := newWatchlistUseCaseUnderTest(t)
		fixture.symbolLookupProxy.EXPECT().
			LookUpSymbol(mock.Anything, market.MarketCrypto, "BTCUSDT").Return(tradingsymbol.SymbolListingVo{IsListed: true}, nil).Once()
		fixture.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").
			Return(tradingsymbol.TradingSymbol{}, false, nil).Once()
		fixture.tradingSymbolRepository.EXPECT().Save(mock.Anything, mock.Anything).Return(nil).Once()
		fixture.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "BTCUSDT").
			Return(tradingsymbol.TradingSymbol{}, false, errors.New("storage unreachable")).Once()

		addError := fixture.watchlistUseCase.AddToWatchlist(
			t.Context(), tradingsymbol.WatchlistEntryDto{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)})

		assert.NoError(t, addError)
	})

	t.Run("nothing is caught up when the add itself was refused", func(t *testing.T) {
		fixture := newWatchlistUseCaseUnderTest(t)
		fixture.symbolLookupProxy.EXPECT().
			LookUpSymbol(mock.Anything, market.MarketTaiwanStock, "9999").Return(tradingsymbol.SymbolListingVo{}, nil).Once()

		addError := fixture.watchlistUseCase.AddToWatchlist(
			t.Context(), tradingsymbol.WatchlistEntryDto{Symbol: "9999", Market: string(market.MarketTaiwanStock)})

		assert.ErrorIs(t, addError, tradingsymbol.ErrTradingSymbolNotInMarket)
	})
}
