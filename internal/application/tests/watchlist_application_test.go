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
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

type watchlistApplicationUnderTest struct {
	watchlistApplication    *application.WatchlistApplication
	tradingSymbolRepository *mocks.MockITradingSymbolRepository
	kCandleRepository       *mocks.MockIKCandleRepository
	symbolLookupProxy       *mocks.MockISymbolLookupProxy
	marketDataProxy         *mocks.MockIMarketDataProxy
}

// newWatchlistApplicationUnderTest wires the real domain service, mocking only storage.
func newWatchlistApplicationUnderTest(t *testing.T) watchlistApplicationUnderTest {
	controller := gomock.NewController(t)
	tradingSymbolRepository := mocks.NewMockITradingSymbolRepository(controller)
	kCandleRepository := mocks.NewMockIKCandleRepository(controller)

	symbolLookupProxy := mocks.NewMockISymbolLookupProxy(controller)
	marketDataProxy := mocks.NewMockIMarketDataProxy(controller)

	return watchlistApplicationUnderTest{
		watchlistApplication: application.NewWatchlistApplication(
			service.NewTradingSymbolService(
				tradingSymbolRepository, kCandleRepository,
				symbolLookupProxy, tradingSymbolNow,
				tradingSymbolMarketCatalog()), service.NewKCandleIngestionService(
				kCandleRepository, mocks.NewMockIKCandleHistorySyncRunRepository(controller), tradingSymbolRepository,
				marketDataProxy, watchlistClockProxy(controller),
				tradingSymbolMarketCatalog(), 5, time.Hour, 2, "replica-under-test")),
		tradingSymbolRepository: tradingSymbolRepository,
		kCandleRepository:       kCandleRepository,
		symbolLookupProxy:       symbolLookupProxy,
		marketDataProxy:         marketDataProxy,
	}
}

// watchlistClockProxy stamps registrations with a moment the test states.
func watchlistClockProxy(controller *gomock.Controller) *mocks.MockIClockProxy {
	clockProxy := mocks.NewMockIClockProxy(controller)
	clockProxy.EXPECT().Now().Return(tradingSymbolNow()).AnyTimes()

	return clockProxy
}

func TestWatchlistApplicationAddToWatchlist(t *testing.T) {
	t.Run("catches the symbol up on the spot, without waiting for a round", func(t *testing.T) {
		// Adding also catches the symbol up, or the chart stays empty until the next round (or next
		// start-up after the close).
		fixture := newWatchlistApplicationUnderTest(t)
		fixture.symbolLookupProxy.EXPECT().
			LookUpSymbol(gomock.Any(), market.MarketCrypto, "BTCUSDT").Return(vo.SymbolListingVo{IsListed: true}, nil)
		fixture.tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
			Return(entities.TradingSymbol{}, false, nil)
		fixture.tradingSymbolRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
		fixture.tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(
			entities.TradingSymbol{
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
			t.Context(), dto.WatchlistEntryDto{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)})

		assert.NoError(t, addError)
		assert.Len(t, caughtUp, 1, "加進觀察清單之後應該立刻去補那一檔，而不是等下一輪")
	})

	t.Run("a catch-up that fails does not undo the add", func(t *testing.T) {
		// The symbol stays on the watchlist and the ordinary rounds will catch it up, so this is
		// not reported as a failure.
		fixture := newWatchlistApplicationUnderTest(t)
		fixture.symbolLookupProxy.EXPECT().
			LookUpSymbol(gomock.Any(), market.MarketCrypto, "BTCUSDT").Return(vo.SymbolListingVo{IsListed: true}, nil)
		fixture.tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
			Return(entities.TradingSymbol{}, false, nil)
		fixture.tradingSymbolRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
		fixture.tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").
			Return(entities.TradingSymbol{}, false, errors.New("storage unreachable"))

		addError := fixture.watchlistApplication.AddToWatchlist(
			t.Context(), dto.WatchlistEntryDto{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)})

		assert.NoError(t, addError)
	})

	t.Run("nothing is caught up when the add itself was refused", func(t *testing.T) {
		fixture := newWatchlistApplicationUnderTest(t)
		fixture.symbolLookupProxy.EXPECT().
			LookUpSymbol(gomock.Any(), market.MarketTaiwanStock, "9999").Return(vo.SymbolListingVo{}, nil)

		addError := fixture.watchlistApplication.AddToWatchlist(
			t.Context(), dto.WatchlistEntryDto{Symbol: "9999", Market: string(market.MarketTaiwanStock)})

		assert.ErrorIs(t, addError, domains.ErrTradingSymbolNotInMarket)
	})
}
