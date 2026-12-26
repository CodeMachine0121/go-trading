package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type watchlistApplicationUnderTest struct {
	watchlistApplication    *application.WatchlistApplication
	tradingSymbolRepository *tradingsymbol.MockTradingSymbolRepository
	kCandleRepository       *mocks.MockIKCandleRepository
	symbolLookupProxy       *tradingsymbol.MockSymbolLookupProxy
	marketDataProxy         *mocks.MockIMarketDataProxy
}

// newWatchlistApplicationUnderTest wires the real domain service, mocking only storage.
func newWatchlistApplicationUnderTest(t *testing.T) watchlistApplicationUnderTest {
	controller := gomock.NewController(t)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(controller)
	kCandleRepository := mocks.NewMockIKCandleRepository(controller)

	symbolLookupProxy := tradingsymbol.NewMockSymbolLookupProxy(controller)
	marketDataProxy := mocks.NewMockIMarketDataProxy(controller)

	return watchlistApplicationUnderTest{
		watchlistApplication: application.NewWatchlistApplication(
			tradingsymbol.NewTradingSymbolService(
				tradingSymbolRepository, kCandleRepository,
				symbolLookupProxy, watchlistNow,
				watchlistMarketCatalog()), service.NewKCandleIngestionService(
				kCandleRepository, mocks.NewMockIKCandleHistorySyncRunRepository(controller), tradingSymbolRepository,
				marketDataProxy, watchlistClockProxy(controller),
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

// watchlistClockProxy stamps registrations with a moment the test states.
func watchlistClockProxy(controller *gomock.Controller) *mocks.MockIClockProxy {
	clockProxy := mocks.NewMockIClockProxy(controller)
	clockProxy.EXPECT().Now().Return(watchlistNow()).AnyTimes()

	return clockProxy
}

func TestWatchlistApplicationAddToWatchlist(t *testing.T) {
	t.Run("catches the symbol up on the spot, without waiting for a round", func(t *testing.T) {
		// Adding also catches the symbol up, or the chart stays empty until the next round (or next
		// start-up after the close).
		fixture := newWatchlistApplicationUnderTest(t)
		fixture.symbolLookupProxy.EXPECT().
			LookUpSymbol(gomock.Any(), market.MarketCrypto, "BTCUSDT").Return(tradingsymbol.SymbolListingVo{IsListed: true}, nil)
		fixture.tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
			Return(tradingsymbol.TradingSymbol{}, false, nil)
		fixture.tradingSymbolRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
		fixture.tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(
			tradingsymbol.TradingSymbol{
				Symbol: "BTCUSDT", Market: string(market.MarketCrypto), IsWatched: true,
			}, true, nil)
		fixture.kCandleRepository.EXPECT().FindLatest(gomock.Any(), "BTCUSDT", 1).
			Return([]entities.KCandle{}, nil)
		caughtUp := make(chan struct{}, 1)
		fixture.marketDataProxy.EXPECT().FetchKCandles(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, _ market.KCandleFetchWindowVo) ([]vo.MarketKCandleVo, error) {
				caughtUp <- struct{}{}

				return []vo.MarketKCandleVo{}, nil
			})

		addError := fixture.watchlistApplication.AddToWatchlist(
			t.Context(), tradingsymbol.WatchlistEntryDto{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)})

		assert.NoError(t, addError)
		assert.Len(t, caughtUp, 1, "加進觀察清單之後應該立刻去補那一檔，而不是等下一輪")
	})

	t.Run("a catch-up that fails does not undo the add", func(t *testing.T) {
		// The symbol stays on the watchlist and the ordinary rounds will catch it up, so this is
		// not reported as a failure.
		fixture := newWatchlistApplicationUnderTest(t)
		fixture.symbolLookupProxy.EXPECT().
			LookUpSymbol(gomock.Any(), market.MarketCrypto, "BTCUSDT").Return(tradingsymbol.SymbolListingVo{IsListed: true}, nil)
		fixture.tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
			Return(tradingsymbol.TradingSymbol{}, false, nil)
		fixture.tradingSymbolRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
		fixture.tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
			Return(tradingsymbol.TradingSymbol{}, false, errors.New("storage unreachable"))

		addError := fixture.watchlistApplication.AddToWatchlist(
			t.Context(), tradingsymbol.WatchlistEntryDto{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)})

		assert.NoError(t, addError)
	})

	t.Run("nothing is caught up when the add itself was refused", func(t *testing.T) {
		fixture := newWatchlistApplicationUnderTest(t)
		fixture.symbolLookupProxy.EXPECT().
			LookUpSymbol(gomock.Any(), market.MarketTaiwanStock, "9999").Return(tradingsymbol.SymbolListingVo{}, nil)

		addError := fixture.watchlistApplication.AddToWatchlist(
			t.Context(), tradingsymbol.WatchlistEntryDto{Symbol: "9999", Market: string(market.MarketTaiwanStock)})

		assert.ErrorIs(t, addError, tradingsymbol.ErrTradingSymbolNotInMarket)
	})
}
