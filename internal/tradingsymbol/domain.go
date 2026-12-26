package tradingsymbol

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// ErrWatchlistEntryValidation covers a blank code or unrecognised market; the wrapped
// message names which.
var ErrWatchlistEntryValidation = errors.New("watchlist entry validation failed")

// ErrTradingSymbolNotInMarket is the only one of these the caller can fix by retyping the code.
var ErrTradingSymbolNotInMarket = errors.New("trading symbol not found in market")

// ErrMarketDataSourceUnavailable means the request is fine and worth retrying later.
var ErrMarketDataSourceUnavailable = errors.New("market data source unavailable")

// ErrTradingSymbolNamed is about what was typed (blank or invalid characters), unlike
// ErrTradingSymbolNotRegistered, which is about the system's records.
var ErrTradingSymbolNamed = errors.New("trading symbol not named")

var ErrTradingSymbolNotRegistered = errors.New("trading symbol not registered")

// WatchlistEntryDomain checks only what needs no round trip to the market; whether the
// market knows the code is checked afterwards.
type WatchlistEntryDomain struct {
	symbol string
	market market.MarketVo
}

// NewWatchlistEntryDomain refuses unknown markets on new requests, even though stored rows
// naming none are tolerated.
func NewWatchlistEntryDomain(
	entryDto WatchlistEntryDto, marketCatalogDomain market.MarketCatalogDomain,
) (WatchlistEntryDomain, error) {
	tradingSymbolDomain, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(entryDto.Symbol))
	if symbolError != nil {
		return WatchlistEntryDomain{}, fmt.Errorf("%w: %w", ErrWatchlistEntryValidation, symbolError)
	}

	if !marketCatalogDomain.IsRecognised(entryDto.Market) {
		return WatchlistEntryDomain{}, fmt.Errorf(
			"%w: 市場只能是 %s 其中之一",
			ErrWatchlistEntryValidation,
			strings.Join(marketCatalogDomain.RecognisedMarkets(), "、"))
	}

	return WatchlistEntryDomain{
		symbol: tradingSymbolDomain.Value(),
		market: marketCatalogDomain.MarketOf(entryDto.Market).Value(),
	}, nil
}

// Symbol is the trimmed code.
func (watchlistEntryDomain WatchlistEntryDomain) Symbol() string {
	return watchlistEntryDomain.symbol
}

func (watchlistEntryDomain WatchlistEntryDomain) Market() market.MarketVo {
	return watchlistEntryDomain.market
}

// ToEntity keeps any earlier registration time so a re-added market keeps its place in the
// follow queue; the display name comes from the venue and stays empty if it gave none.
func (watchlistEntryDomain WatchlistEntryDomain) ToEntity(
	listing SymbolListingVo, previouslyRegisteredAt time.Time, currentTime time.Time,
) TradingSymbol {
	registeredAt := previouslyRegisteredAt.UTC()
	if registeredAt.IsZero() {
		registeredAt = currentTime.UTC()
	}

	return TradingSymbol{
		Symbol:       watchlistEntryDomain.symbol,
		Market:       string(watchlistEntryDomain.market),
		DisplayName:  strings.TrimSpace(listing.DisplayName),
		IsWatched:    true,
		RegisteredAt: registeredAt,
	}
}
