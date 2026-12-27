package tradingsymbol

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// registrationTime is a fixed stamp so registration times are stated rather than read from the wall clock.
var registrationTime = time.Date(2026, 9, 7, 1, 0, 0, 0, time.UTC)

type tradingSymbolUseCaseUnderTest struct {
	tradingSymbolUseCase    *TradingSymbolUseCase
	tradingSymbolRepository *MockTradingSymbolRepository
	kCandleSymbolLister     *MockKCandleSymbolLister
	symbolLookupProxy       *MockSymbolLookupProxy
}

// closedMarketTime is a Taipei evening: Taiwan is shut, the round-the-clock market is not.
var closedMarketTime = time.Date(2026, 9, 7, 13, 0, 0, 0, time.UTC)

func newTradingSymbolUseCaseUnderTest(t *testing.T) tradingSymbolUseCaseUnderTest {
	return newTradingSymbolUseCaseUnderTestAt(t, registrationTime)
}

func newTradingSymbolUseCaseUnderTestAt(
	t *testing.T, currentTime time.Time,
) tradingSymbolUseCaseUnderTest {
	tradingSymbolRepository := NewMockTradingSymbolRepository(t)
	kCandleSymbolLister := NewMockKCandleSymbolLister(t)
	symbolLookupProxy := NewMockSymbolLookupProxy(t)
	now := func() time.Time { return currentTime }

	return tradingSymbolUseCaseUnderTest{
		tradingSymbolUseCase: NewTradingSymbolUseCase(
			tradingSymbolRepository, kCandleSymbolLister, symbolLookupProxy, now, testMarketCatalog()),
		tradingSymbolRepository: tradingSymbolRepository,
		kCandleSymbolLister:     kCandleSymbolLister,
		symbolLookupProxy:       symbolLookupProxy,
	}
}

// testMarketCatalog holds the round-the-clock market and a Taiwan session that closes.
func testMarketCatalog() market.MarketCatalogDomain {
	return market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{
		market.MarketCrypto: {},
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

func registered(symbols ...string) []TradingSymbol {
	tradingSymbols := make([]TradingSymbol, 0, len(symbols))
	for _, symbol := range symbols {
		tradingSymbols = append(tradingSymbols, TradingSymbol{Symbol: symbol})
	}

	return tradingSymbols
}

// newlyRegistered is how default symbols are written: the crypto market, already watched.
func newlyRegistered(symbols ...string) []TradingSymbol {
	tradingSymbols := make([]TradingSymbol, 0, len(symbols))
	for _, symbol := range symbols {
		tradingSymbols = append(tradingSymbols, TradingSymbol{
			Symbol:       symbol,
			Market:       string(market.MarketCrypto),
			IsWatched:    true,
			RegisteredAt: registrationTime,
		})
	}

	return tradingSymbols
}

func TestListTradingSymbols(t *testing.T) {
	testCases := []struct {
		name              string
		registeredSymbols []string
		expectedSymbols   []string
	}{
		{
			name:              "registered markets appear even with no candles at all",
			registeredSymbols: []string{"BTCUSDT", "ETHUSDT"},
			expectedSymbols:   []string{"BTCUSDT", "ETHUSDT"},
		},
		{
			name:              "registered markets are returned sorted by name",
			registeredSymbols: []string{"SOLUSDT", "BTCUSDT", "ETHUSDT"},
			expectedSymbols:   []string{"BTCUSDT", "ETHUSDT", "SOLUSDT"},
		},
		{
			name:              "nothing registered is an empty list",
			registeredSymbols: []string{},
			expectedSymbols:   []string{},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newTradingSymbolUseCaseUnderTest(t)
			fixture.tradingSymbolRepository.EXPECT().
				FindAll(mock.Anything).Return(registered(testCase.registeredSymbols...), nil).Once()

			tradingSymbolDtos, err := fixture.tradingSymbolUseCase.ListTradingSymbols(t.Context())

			assert.NoError(t, err)
			// These cases pin only which markets appear and their order; per-symbol fields are pinned separately.
			assert.Equal(t, testCase.expectedSymbols, namesOfListed(tradingSymbolDtos))
			assert.NotNil(t, tradingSymbolDtos)
		})
	}

	t.Run("reports a failure reading the registered markets", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)
		storageFailure := errors.New("storage unreachable")
		fixture.tradingSymbolRepository.EXPECT().FindAll(mock.Anything).Return(nil, storageFailure).Once()

		_, err := fixture.tradingSymbolUseCase.ListTradingSymbols(t.Context())

		assert.ErrorIs(t, err, storageFailure)
	})
}

func TestRegisterHeldTradingSymbols(t *testing.T) {
	t.Run("backfills unregistered symbols holding candles as unwatched", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)
		fixture.tradingSymbolRepository.EXPECT().
			FindAll(mock.Anything).Return(registered("BTCUSDT"), nil).Once()
		fixture.kCandleSymbolLister.EXPECT().
			FindDistinctSymbols(mock.Anything).Return([]string{"BTCUSDT", "XRPUSDT", "ADAUSDT"}, nil).Once()
		fixture.tradingSymbolRepository.EXPECT().
			RegisterAll(mock.Anything, []TradingSymbol{
				{Symbol: "XRPUSDT", IsWatched: false},
				{Symbol: "ADAUSDT", IsWatched: false},
			}).Return(nil).Once()

		registeredNames, err := fixture.tradingSymbolUseCase.RegisterHeldTradingSymbols(t.Context())

		assert.NoError(t, err)
		assert.Equal(t, []string{"ADAUSDT", "XRPUSDT"}, registeredNames)
	})

	t.Run("is idempotent and skips writing when every held symbol is already registered", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)
		fixture.tradingSymbolRepository.EXPECT().
			FindAll(mock.Anything).Return(registered("BTCUSDT", "ETHUSDT"), nil).Once()
		fixture.kCandleSymbolLister.EXPECT().
			FindDistinctSymbols(mock.Anything).Return([]string{"BTCUSDT", "ETHUSDT"}, nil).Once()

		registeredNames, err := fixture.tradingSymbolUseCase.RegisterHeldTradingSymbols(t.Context())

		assert.NoError(t, err)
		assert.Empty(t, registeredNames)
	})

	t.Run("reports storage failures from reading or writing", func(t *testing.T) {
		storageFailure := errors.New("storage unreachable")

		fixture := newTradingSymbolUseCaseUnderTest(t)
		fixture.tradingSymbolRepository.EXPECT().FindAll(mock.Anything).Return(nil, storageFailure).Once()
		_, err := fixture.tradingSymbolUseCase.RegisterHeldTradingSymbols(t.Context())
		assert.ErrorIs(t, err, storageFailure)

		fixture = newTradingSymbolUseCaseUnderTest(t)
		fixture.tradingSymbolRepository.EXPECT().FindAll(mock.Anything).Return(registered(), nil).Once()
		fixture.kCandleSymbolLister.EXPECT().FindDistinctSymbols(mock.Anything).Return(nil, storageFailure).Once()
		_, err = fixture.tradingSymbolUseCase.RegisterHeldTradingSymbols(t.Context())
		assert.ErrorIs(t, err, storageFailure)

		fixture = newTradingSymbolUseCaseUnderTest(t)
		fixture.tradingSymbolRepository.EXPECT().FindAll(mock.Anything).Return(registered(), nil).Once()
		fixture.kCandleSymbolLister.EXPECT().FindDistinctSymbols(mock.Anything).Return([]string{"XRPUSDT"}, nil).Once()
		fixture.tradingSymbolRepository.EXPECT().RegisterAll(mock.Anything, mock.Anything).Return(storageFailure).Once()
		_, err = fixture.tradingSymbolUseCase.RegisterHeldTradingSymbols(t.Context())
		assert.ErrorIs(t, err, storageFailure)
	})
}

func TestRegisterDefaultTradingSymbols(t *testing.T) {
	t.Run("registers both defaults on a database that has none", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)
		fixture.tradingSymbolRepository.EXPECT().FindAll(mock.Anything).Return(registered(), nil).Once()
		fixture.tradingSymbolRepository.EXPECT().
			RegisterAll(mock.Anything, newlyRegistered("BTCUSDT", "ETHUSDT")).Return(nil).Once()

		registeredNames, err := fixture.tradingSymbolUseCase.RegisterDefaultTradingSymbols(t.Context())

		assert.NoError(t, err)
		assert.Equal(t, []string{"BTCUSDT", "ETHUSDT"}, registeredNames)
	})

	t.Run("registers nothing and says so when both are already there", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)
		fixture.tradingSymbolRepository.EXPECT().
			FindAll(mock.Anything).Return(registered("BTCUSDT", "ETHUSDT"), nil).Once()
		fixture.tradingSymbolRepository.EXPECT().RegisterAll(mock.Anything, newlyRegistered()).Return(nil).Once()

		registeredNames, err := fixture.tradingSymbolUseCase.RegisterDefaultTradingSymbols(t.Context())

		assert.NoError(t, err)
		assert.Empty(t, registeredNames)
	})

	t.Run("registers only the one that is missing", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)
		fixture.tradingSymbolRepository.EXPECT().FindAll(mock.Anything).Return(registered("BTCUSDT"), nil).Once()
		fixture.tradingSymbolRepository.EXPECT().RegisterAll(mock.Anything, newlyRegistered("ETHUSDT")).Return(nil).Once()

		registeredNames, err := fixture.tradingSymbolUseCase.RegisterDefaultTradingSymbols(t.Context())

		assert.NoError(t, err)
		assert.Equal(t, []string{"ETHUSDT"}, registeredNames)
	})

	t.Run("leaves markets nobody asked about alone", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)
		fixture.tradingSymbolRepository.EXPECT().
			FindAll(mock.Anything).Return(registered("BTCUSDT", "ETHUSDT", "XRPUSDT"), nil).Once()
		fixture.tradingSymbolRepository.EXPECT().RegisterAll(mock.Anything, newlyRegistered()).Return(nil).Once()

		registeredNames, err := fixture.tradingSymbolUseCase.RegisterDefaultTradingSymbols(t.Context())

		assert.NoError(t, err)
		assert.Empty(t, registeredNames)
	})

	t.Run("never writes when it cannot read what is already registered", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)
		storageFailure := errors.New("storage unreachable")
		fixture.tradingSymbolRepository.EXPECT().FindAll(mock.Anything).Return(nil, storageFailure).Once()

		_, err := fixture.tradingSymbolUseCase.RegisterDefaultTradingSymbols(t.Context())

		assert.ErrorIs(t, err, storageFailure)
	})

	t.Run("reports a failure while registering", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)
		storageFailure := errors.New("storage unreachable")
		fixture.tradingSymbolRepository.EXPECT().FindAll(mock.Anything).Return(registered(), nil).Once()
		fixture.tradingSymbolRepository.EXPECT().RegisterAll(mock.Anything, mock.Anything).Return(storageFailure).Once()

		_, err := fixture.tradingSymbolUseCase.RegisterDefaultTradingSymbols(t.Context())

		assert.ErrorIs(t, err, storageFailure)
	})
}

func TestAddToWatchlist(t *testing.T) {
	t.Run("checks with the market, then starts watching", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)
		fixture.symbolLookupProxy.EXPECT().
			LookUpSymbol(mock.Anything, market.MarketTaiwanStock, "2330").Return(SymbolListingVo{IsListed: true}, nil).Once()
		fixture.tradingSymbolRepository.EXPECT().
			FindBySymbol(mock.Anything, "2330").Return(TradingSymbol{}, false, nil).Once()
		fixture.tradingSymbolRepository.EXPECT().Save(mock.Anything, TradingSymbol{
			Symbol:       "2330",
			Market:       "taiwanStock",
			IsWatched:    true,
			RegisteredAt: registrationTime,
		}).Return(nil).Once()

		addError := fixture.tradingSymbolUseCase.AddToWatchlist(
			t.Context(), WatchlistEntryDto{Symbol: "2330", Market: "taiwanStock"})

		assert.NoError(t, addError)
	})

	t.Run("stores what the venue calls it, alongside the code", func(t *testing.T) {
		// Bare four-digit codes are unreadable at a glance.
		fixture := newTradingSymbolUseCaseUnderTest(t)
		fixture.symbolLookupProxy.EXPECT().
			LookUpSymbol(mock.Anything, market.MarketTaiwanStock, "2330").
			Return(SymbolListingVo{IsListed: true, DisplayName: "台積電"}, nil).Once()
		fixture.tradingSymbolRepository.EXPECT().
			FindBySymbol(mock.Anything, "2330").Return(TradingSymbol{}, false, nil).Once()
		fixture.tradingSymbolRepository.EXPECT().Save(mock.Anything, TradingSymbol{
			Symbol:       "2330",
			Market:       "taiwanStock",
			DisplayName:  "台積電",
			IsWatched:    true,
			RegisteredAt: registrationTime,
		}).Return(nil).Once()

		addError := fixture.tradingSymbolUseCase.AddToWatchlist(
			t.Context(), WatchlistEntryDto{Symbol: "2330", Market: "taiwanStock"})

		assert.NoError(t, addError)
	})

	t.Run("writes the venue's name every time, so adding back is how a rename lands", func(t *testing.T) {
		// Adding back is the one moment the venue is asked again, so its current name wins.
		fixture := newTradingSymbolUseCaseUnderTest(t)
		fixture.symbolLookupProxy.EXPECT().
			LookUpSymbol(mock.Anything, market.MarketTaiwanStock, "2330").
			Return(SymbolListingVo{IsListed: true, DisplayName: "台積電控股"}, nil).Once()
		fixture.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "2330").Return(
			TradingSymbol{
				Symbol: "2330", Market: "taiwanStock", DisplayName: "台積電",
				RegisteredAt: registrationTime,
			}, true, nil).Once()
		fixture.tradingSymbolRepository.EXPECT().Save(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, saved TradingSymbol) error {
				assert.Equal(t, "台積電控股", saved.DisplayName)

				return nil
			}).Once()

		addError := fixture.tradingSymbolUseCase.AddToWatchlist(
			t.Context(), WatchlistEntryDto{Symbol: "2330", Market: "taiwanStock"})

		assert.NoError(t, addError)
	})

	t.Run("a market that names nothing leaves the name empty rather than repeating the code", func(t *testing.T) {
		// A crypto pair is already its own name, so copying the code would show it twice.
		fixture := newTradingSymbolUseCaseUnderTest(t)
		fixture.symbolLookupProxy.EXPECT().
			LookUpSymbol(mock.Anything, market.MarketCrypto, "BTCUSDT").
			Return(SymbolListingVo{IsListed: true}, nil).Once()
		fixture.tradingSymbolRepository.EXPECT().
			FindBySymbol(mock.Anything, "BTCUSDT").Return(TradingSymbol{}, false, nil).Once()
		fixture.tradingSymbolRepository.EXPECT().Save(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, saved TradingSymbol) error {
				assert.Empty(t, saved.DisplayName)

				return nil
			}).Once()

		addError := fixture.tradingSymbolUseCase.AddToWatchlist(
			t.Context(), WatchlistEntryDto{Symbol: "BTCUSDT", Market: "crypto"})

		assert.NoError(t, addError)
	})

	t.Run("refuses a code the market has never heard of, and writes nothing", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)
		fixture.symbolLookupProxy.EXPECT().
			LookUpSymbol(mock.Anything, market.MarketTaiwanStock, "9999").Return(SymbolListingVo{}, nil).Once()

		addError := fixture.tradingSymbolUseCase.AddToWatchlist(
			t.Context(), WatchlistEntryDto{Symbol: "9999", Market: "taiwanStock"})

		assert.ErrorIs(t, addError, ErrTradingSymbolNotInMarket)
	})

	t.Run("refuses when the market cannot be asked, and writes nothing", func(t *testing.T) {
		// Distinct from the case above: the request is fine, so the advice is to retry rather than fix the input.
		fixture := newTradingSymbolUseCaseUnderTest(t)
		fixture.symbolLookupProxy.EXPECT().
			LookUpSymbol(mock.Anything, market.MarketTaiwanStock, "2330").
			Return(SymbolListingVo{}, errors.New("market source unreachable")).Once()

		addError := fixture.tradingSymbolUseCase.AddToWatchlist(
			t.Context(), WatchlistEntryDto{Symbol: "2330", Market: "taiwanStock"})

		assert.ErrorIs(t, addError, ErrMarketDataSourceUnavailable)
		assert.NotErrorIs(t, addError, ErrTradingSymbolNotInMarket)
	})

	t.Run("refuses a blank code without asking any market", func(t *testing.T) {
		// No lookup expectation is set, so reaching it would fail the test.
		fixture := newTradingSymbolUseCaseUnderTest(t)

		addError := fixture.tradingSymbolUseCase.AddToWatchlist(
			t.Context(), WatchlistEntryDto{Symbol: "   ", Market: "taiwanStock"})

		assert.ErrorIs(t, addError, ErrWatchlistEntryValidation)
	})

	t.Run("refuses a market nobody offers without asking any market", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)

		addError := fixture.tradingSymbolUseCase.AddToWatchlist(
			t.Context(), WatchlistEntryDto{Symbol: "AAPL", Market: "nasdaq"})

		assert.ErrorIs(t, addError, ErrWatchlistEntryValidation)
	})

	t.Run("adding one already watched leaves one entry", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)
		alreadyRegisteredAt := time.Date(2026, 9, 1, 1, 0, 0, 0, time.UTC)
		fixture.symbolLookupProxy.EXPECT().
			LookUpSymbol(mock.Anything, market.MarketTaiwanStock, "2330").Return(SymbolListingVo{IsListed: true}, nil).Once()
		fixture.tradingSymbolRepository.EXPECT().
			FindBySymbol(mock.Anything, "2330").
			Return(TradingSymbol{
				Symbol: "2330", Market: "taiwanStock",
				IsWatched: true, RegisteredAt: alreadyRegisteredAt,
			}, true, nil).Once()
		// Saved once, under the same name, so there is one entry rather than two.
		fixture.tradingSymbolRepository.EXPECT().Save(mock.Anything, TradingSymbol{
			Symbol:       "2330",
			Market:       "taiwanStock",
			IsWatched:    true,
			RegisteredAt: alreadyRegisteredAt,
		}).Return(nil).Once()

		addError := fixture.tradingSymbolUseCase.AddToWatchlist(
			t.Context(), WatchlistEntryDto{Symbol: "2330", Market: "taiwanStock"})

		assert.NoError(t, addError)
	})

	t.Run("adding back one that was removed keeps its place in the queue", func(t *testing.T) {
		// Registration order decides live-follow places, so briefly unwatching must not send a symbol to the back of the queue.
		fixture := newTradingSymbolUseCaseUnderTest(t)
		originallyRegisteredAt := time.Date(2026, 8, 1, 1, 0, 0, 0, time.UTC)
		fixture.symbolLookupProxy.EXPECT().
			LookUpSymbol(mock.Anything, market.MarketTaiwanStock, "2330").Return(SymbolListingVo{IsListed: true}, nil).Once()
		fixture.tradingSymbolRepository.EXPECT().
			FindBySymbol(mock.Anything, "2330").
			Return(TradingSymbol{
				Symbol: "2330", Market: "taiwanStock",
				IsWatched: false, RegisteredAt: originallyRegisteredAt,
			}, true, nil).Once()
		fixture.tradingSymbolRepository.EXPECT().Save(mock.Anything, TradingSymbol{
			Symbol:       "2330",
			Market:       "taiwanStock",
			IsWatched:    true,
			RegisteredAt: originallyRegisteredAt,
		}).Return(nil).Once()

		addError := fixture.tradingSymbolUseCase.AddToWatchlist(
			t.Context(), WatchlistEntryDto{Symbol: "2330", Market: "taiwanStock"})

		assert.NoError(t, addError)
	})

	t.Run("reports a failure reading what is already registered", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)
		storageFailure := errors.New("storage unreachable")
		fixture.symbolLookupProxy.EXPECT().
			LookUpSymbol(mock.Anything, market.MarketTaiwanStock, "2330").Return(SymbolListingVo{IsListed: true}, nil).Once()
		fixture.tradingSymbolRepository.EXPECT().
			FindBySymbol(mock.Anything, "2330").Return(TradingSymbol{}, false, storageFailure).Once()

		addError := fixture.tradingSymbolUseCase.AddToWatchlist(
			t.Context(), WatchlistEntryDto{Symbol: "2330", Market: "taiwanStock"})

		assert.ErrorIs(t, addError, storageFailure)
	})
}

func TestRemoveFromWatchlist(t *testing.T) {
	t.Run("stops watching without removing anything else", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)
		registeredAt := time.Date(2026, 8, 1, 1, 0, 0, 0, time.UTC)
		fixture.tradingSymbolRepository.EXPECT().
			FindBySymbol(mock.Anything, "2330").
			Return(TradingSymbol{
				Symbol: "2330", Market: "taiwanStock",
				IsWatched: true, RegisteredAt: registeredAt,
			}, true, nil).Once()
		// Still registered with the same queue place; only watching stops and no candles are touched.
		fixture.tradingSymbolRepository.EXPECT().Save(mock.Anything, TradingSymbol{
			Symbol:       "2330",
			Market:       "taiwanStock",
			IsWatched:    false,
			RegisteredAt: registeredAt,
		}).Return(nil).Once()

		removeError := fixture.tradingSymbolUseCase.RemoveFromWatchlist(t.Context(), "2330")

		assert.NoError(t, removeError)
	})

	t.Run("removing one nobody registered is not a failure", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)
		fixture.tradingSymbolRepository.EXPECT().
			FindBySymbol(mock.Anything, "2330").Return(TradingSymbol{}, false, nil).Once()

		removeError := fixture.tradingSymbolUseCase.RemoveFromWatchlist(t.Context(), "2330")

		assert.NoError(t, removeError)
	})

	t.Run("removing one that was not being watched writes nothing", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)
		fixture.tradingSymbolRepository.EXPECT().
			FindBySymbol(mock.Anything, "2330").
			Return(TradingSymbol{Symbol: "2330", IsWatched: false}, true, nil).Once()

		removeError := fixture.tradingSymbolUseCase.RemoveFromWatchlist(t.Context(), "2330")

		assert.NoError(t, removeError)
	})

	t.Run("refuses a blank code", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)

		removeError := fixture.tradingSymbolUseCase.RemoveFromWatchlist(t.Context(), "   ")

		assert.ErrorIs(t, removeError, ErrWatchlistEntryValidation)
	})

	t.Run("reports a failure reading what is registered", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)
		storageFailure := errors.New("storage unreachable")
		fixture.tradingSymbolRepository.EXPECT().
			FindBySymbol(mock.Anything, "2330").Return(TradingSymbol{}, false, storageFailure).Once()

		removeError := fixture.tradingSymbolUseCase.RemoveFromWatchlist(t.Context(), "2330")

		assert.ErrorIs(t, removeError, storageFailure)
	})
}

// namesOfListed is which markets a listing named, in the order it named them.
func namesOfListed(tradingSymbolDtos []TradingSymbolDto) []string {
	names := make([]string, 0, len(tradingSymbolDtos))
	for _, tradingSymbolDto := range tradingSymbolDtos {
		names = append(names, tradingSymbolDto.Symbol)
	}

	return names
}

func TestEveryListedSymbolSaysWhichMarketItBelongsTo(t *testing.T) {
	fixture := newTradingSymbolUseCaseUnderTest(t)
	fixture.tradingSymbolRepository.EXPECT().FindAll(mock.Anything).Return([]TradingSymbol{
		{Symbol: "2330", Market: "taiwanStock", IsWatched: true, RegisteredAt: registrationTime},
		{Symbol: "BTCUSDT", Market: "crypto", IsWatched: true, RegisteredAt: registrationTime},
		// Registered before markets were ever recorded, so it names none.
		{Symbol: "XRPUSDT"},
	}, nil).Once()

	tradingSymbolDtos, err := fixture.tradingSymbolUseCase.ListTradingSymbols(t.Context())

	assert.NoError(t, err)
	assert.Equal(t, "taiwanStock", listed(t, tradingSymbolDtos, "2330").Market)
	assert.Equal(t, "crypto", listed(t, tradingSymbolDtos, "BTCUSDT").Market)
	// Reading an old row as the original market keeps it behaving as before.
	assert.Equal(t, "crypto", listed(t, tradingSymbolDtos, "XRPUSDT").Market)
}

func TestEveryListedSymbolSaysWhetherItsMarketIsTradingRightNow(t *testing.T) {
	// The console cannot tell a holiday from an outage, so the use case says whether the market is trading.
	fixture := newTradingSymbolUseCaseUnderTest(t)
	fixture.tradingSymbolRepository.EXPECT().FindAll(mock.Anything).Return([]TradingSymbol{
		{Symbol: "2330", Market: "taiwanStock"},
		{Symbol: "BTCUSDT", Market: "crypto"},
	}, nil).Once()

	tradingSymbolDtos, err := fixture.tradingSymbolUseCase.ListTradingSymbols(t.Context())

	assert.NoError(t, err)
	// registrationTime is 01:00 universal, which is 09:00 in Taipei on a Monday.
	assert.True(t, listed(t, tradingSymbolDtos, "2330").IsWithinTradingSession)
	assert.True(t, listed(t, tradingSymbolDtos, "BTCUSDT").IsWithinTradingSession)
}

func TestAListingCarriesWhatEachVenueCallsItsSymbols(t *testing.T) {
	// The code keys everything, so both travel: the console shows the pair and sends back only the code.
	fixture := newTradingSymbolUseCaseUnderTest(t)
	fixture.tradingSymbolRepository.EXPECT().FindAll(mock.Anything).Return([]TradingSymbol{
		{Symbol: "2330", Market: string(market.MarketTaiwanStock), DisplayName: "台積電"},
		{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)},
	}, nil).Once()

	tradingSymbolDtos, err := fixture.tradingSymbolUseCase.ListTradingSymbols(t.Context())

	assert.NoError(t, err)
	assert.Equal(t, "台積電", listed(t, tradingSymbolDtos, "2330").DisplayName)
	// A venue that names nothing leaves it empty rather than repeating the code.
	assert.Empty(t, listed(t, tradingSymbolDtos, "BTCUSDT").DisplayName)
}

func TestAListingSaysWhichMarketsKeepHoursAndThereforeShut(t *testing.T) {
	// "Trading now" and "keeps hours" coincide during a session, but only the latter tells a closed market from a quiet one.
	fixture := newTradingSymbolUseCaseUnderTest(t)
	fixture.tradingSymbolRepository.EXPECT().FindAll(mock.Anything).Return([]TradingSymbol{
		{Symbol: "2330", Market: string(market.MarketTaiwanStock)},
		{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)},
	}, nil).Once()

	tradingSymbolDtos, err := fixture.tradingSymbolUseCase.ListTradingSymbols(t.Context())

	assert.NoError(t, err)
	assert.True(t, listed(t, tradingSymbolDtos, "2330").HasTradingSession)
	assert.False(t, listed(t, tradingSymbolDtos, "BTCUSDT").HasTradingSession)
}

func TestALimitedMarketOnlyPromisesLiveUpdatesToSymbolsHoldingAPlace(t *testing.T) {
	// Five places, six watched symbols returned in alphabetical order (as FindAll returns):
	// places must be handed out in (RegisteredAt ASC, Symbol ASC) order without calling FindWatched.
	fixture := newTradingSymbolUseCaseUnderTest(t)
	fixture.tradingSymbolRepository.EXPECT().FindAll(mock.Anything).Return([]TradingSymbol{
		{Symbol: "1301", Market: "taiwanStock", IsWatched: true, RegisteredAt: registrationTime.Add(5 * time.Hour)},
		{Symbol: "2317", Market: "taiwanStock", IsWatched: true, RegisteredAt: registrationTime.Add(3 * time.Hour)},
		{Symbol: "2330", Market: "taiwanStock", IsWatched: true, RegisteredAt: registrationTime},
		{Symbol: "2412", Market: "taiwanStock", IsWatched: true, RegisteredAt: registrationTime.Add(3 * time.Hour)},
		{Symbol: "2454", Market: "taiwanStock", IsWatched: true, RegisteredAt: registrationTime.Add(1 * time.Hour)},
		{Symbol: "2603", Market: "taiwanStock", IsWatched: true, RegisteredAt: registrationTime.Add(2 * time.Hour)},
		// Unwatched symbol registered earliest must not take a watched place.
		{Symbol: "0050", Market: "taiwanStock", IsWatched: false, RegisteredAt: registrationTime.Add(-time.Hour)},
	}, nil).Once()

	tradingSymbolDtos, err := fixture.tradingSymbolUseCase.ListTradingSymbols(t.Context())

	assert.NoError(t, err)
	for _, holdingAPlace := range []string{"2330", "2454", "2603", "2317", "2412"} {
		assert.True(t, listed(t, tradingSymbolDtos, holdingAPlace).HasLiveUpdates, holdingAPlace)
	}
	assert.False(t, listed(t, tradingSymbolDtos, "1301").HasLiveUpdates)
	assert.False(t, listed(t, tradingSymbolDtos, "0050").HasLiveUpdates)
}

func TestALimitedMarketBreaksRegistrationTimeTiesBySymbolNameWithoutFindWatched(t *testing.T) {
	// Six watched symbols sharing the same registration time: first five by Symbol ASC hold live places.
	fixture := newTradingSymbolUseCaseUnderTest(t)
	fixture.tradingSymbolRepository.EXPECT().FindAll(mock.Anything).Return([]TradingSymbol{
		{Symbol: "2603", Market: "taiwanStock", IsWatched: true, RegisteredAt: registrationTime},
		{Symbol: "2454", Market: "taiwanStock", IsWatched: true, RegisteredAt: registrationTime},
		{Symbol: "2412", Market: "taiwanStock", IsWatched: true, RegisteredAt: registrationTime},
		{Symbol: "2330", Market: "taiwanStock", IsWatched: true, RegisteredAt: registrationTime},
		{Symbol: "2317", Market: "taiwanStock", IsWatched: true, RegisteredAt: registrationTime},
		{Symbol: "1301", Market: "taiwanStock", IsWatched: true, RegisteredAt: registrationTime},
	}, nil).Once()

	tradingSymbolDtos, err := fixture.tradingSymbolUseCase.ListTradingSymbols(t.Context())

	assert.NoError(t, err)
	for _, holdingAPlace := range []string{"1301", "2317", "2330", "2412", "2454"} {
		assert.True(t, listed(t, tradingSymbolDtos, holdingAPlace).HasLiveUpdates, holdingAPlace)
	}
	assert.False(t, listed(t, tradingSymbolDtos, "2603").HasLiveUpdates)
}

func TestAMarketWithNoCeilingAlwaysPromisesLiveUpdates(t *testing.T) {
	// Looking is all it takes to start a follow, so there is nothing to warn about.
	fixture := newTradingSymbolUseCaseUnderTest(t)
	fixture.tradingSymbolRepository.EXPECT().FindAll(mock.Anything).Return([]TradingSymbol{
		{Symbol: "BTCUSDT", Market: "crypto"},
	}, nil).Once()

	tradingSymbolDtos, err := fixture.tradingSymbolUseCase.ListTradingSymbols(t.Context())

	assert.NoError(t, err)
	assert.True(t, listed(t, tradingSymbolDtos, "BTCUSDT").HasLiveUpdates)
}

func TestASymbolTakenOffTheWatchlistIsStillListed(t *testing.T) {
	// Its candles remain queryable, so it must stay pickable.
	fixture := newTradingSymbolUseCaseUnderTest(t)
	fixture.tradingSymbolRepository.EXPECT().FindAll(mock.Anything).Return([]TradingSymbol{
		{Symbol: "2330", Market: "taiwanStock", IsWatched: false, RegisteredAt: registrationTime},
	}, nil).Once()

	tradingSymbolDtos, err := fixture.tradingSymbolUseCase.ListTradingSymbols(t.Context())

	assert.NoError(t, err)
	assert.Equal(t, []string{"2330"}, namesOfListed(tradingSymbolDtos))
	assert.False(t, listed(t, tradingSymbolDtos, "2330").IsWatched)
	assert.False(t, listed(t, tradingSymbolDtos, "2330").HasLiveUpdates)
}

// listed picks one symbol from a listing, failing rather than panicking when it is absent.
func listed(
	t *testing.T, tradingSymbolDtos []TradingSymbolDto, symbol string,
) TradingSymbolDto {
	t.Helper()

	for _, tradingSymbolDto := range tradingSymbolDtos {
		if tradingSymbolDto.Symbol == symbol {
			return tradingSymbolDto
		}
	}

	t.Fatalf("%s was not listed at all", symbol)

	return TradingSymbolDto{}
}

func TestAClosedMarketSaysSoOnEveryOneOfItsSymbols(t *testing.T) {
	// Only the server knows the market's days off; the console would call a holiday an outage.
	fixture := newTradingSymbolUseCaseUnderTestAt(t, closedMarketTime)
	fixture.tradingSymbolRepository.EXPECT().FindAll(mock.Anything).Return([]TradingSymbol{
		{Symbol: "2330", Market: "taiwanStock", IsWatched: true, RegisteredAt: registrationTime},
		{Symbol: "BTCUSDT", Market: "crypto", IsWatched: true, RegisteredAt: registrationTime},
	}, nil).Once()

	tradingSymbolDtos, err := fixture.tradingSymbolUseCase.ListTradingSymbols(t.Context())

	assert.NoError(t, err)
	assert.False(t, listed(t, tradingSymbolDtos, "2330").IsWithinTradingSession)
	// A market shut for the evening also has no live places to give.
	assert.False(t, listed(t, tradingSymbolDtos, "2330").HasLiveUpdates)
	// The round-the-clock market is untouched by any of it.
	assert.True(t, listed(t, tradingSymbolDtos, "BTCUSDT").IsWithinTradingSession)
	assert.True(t, listed(t, tradingSymbolDtos, "BTCUSDT").HasLiveUpdates)
}

func TestTradingSymbolUseCaseListTradingSymbols(t *testing.T) {
	t.Run("hands back the registered markets sorted by name", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)
		fixture.tradingSymbolRepository.EXPECT().
			FindAll(mock.Anything).Return([]TradingSymbol{{Symbol: "ETHUSDT"}, {Symbol: "BTCUSDT"}}, nil).Once()

		tradingSymbolDtos, err := fixture.tradingSymbolUseCase.ListTradingSymbols(t.Context())

		assert.NoError(t, err)
		assert.Equal(t,
			[]TradingSymbolDto{
				{Symbol: "BTCUSDT", Market: "crypto", HasLiveUpdates: true, IsWithinTradingSession: true},
				{Symbol: "ETHUSDT", Market: "crypto", HasLiveUpdates: true, IsWithinTradingSession: true},
			},
			tradingSymbolDtos)
	})
}

func TestTradingSymbolUseCaseRegisterDefaults(t *testing.T) {
	t.Run("reports which markets this run newly registered", func(t *testing.T) {
		fixture := newTradingSymbolUseCaseUnderTest(t)
		fixture.tradingSymbolRepository.EXPECT().FindAll(mock.Anything).Return([]TradingSymbol{}, nil).Once()
		fixture.tradingSymbolRepository.EXPECT().RegisterAll(mock.Anything, mock.Anything).Return(nil).Once()

		registeredNames, err := fixture.tradingSymbolUseCase.RegisterDefaultTradingSymbols(t.Context())

		assert.NoError(t, err)
		assert.Equal(t, []string{"BTCUSDT", "ETHUSDT"}, registeredNames)
	})
}
