package watchlist

import (
	"context"
	"log"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type WatchlistApplication struct {
	tradingSymbolUseCase    *tradingsymbol.TradingSymbolUseCase
	kCandleIngestionUseCase *kcandle.KCandleIngestionUseCase
}

func NewWatchlistApplication(
	tradingSymbolUseCase *tradingsymbol.TradingSymbolUseCase,
	kCandleIngestionUseCase *kcandle.KCandleIngestionUseCase,
) *WatchlistApplication {
	return &WatchlistApplication{
		tradingSymbolUseCase:    tradingSymbolUseCase,
		kCandleIngestionUseCase: kCandleIngestionUseCase,
	}
}

// AddToWatchlist also backfills the symbol immediately, because scheduled rounds only collect newly
// closed candles and a symbol added after market close would otherwise stay empty until restart; a
// failed backfill is only logged since the add itself succeeded.
func (watchlistApplication *WatchlistApplication) AddToWatchlist(
	executionContext context.Context, entryDto tradingsymbol.WatchlistEntryDto,
) error {
	if addError := watchlistApplication.tradingSymbolUseCase.AddToWatchlist(
		executionContext, entryDto); addError != nil {
		return addError
	}

	if _, catchUpError := watchlistApplication.kCandleIngestionUseCase.CatchUpSymbol(
		executionContext, entryDto.Symbol); catchUpError != nil {
		log.Printf("watchlist: %s was added but could not be caught up: %v",
			entryDto.Symbol, catchUpError)
	}

	return nil
}

// RemoveFromWatchlist stops ingestion but keeps the candles already stored.
func (watchlistApplication *WatchlistApplication) RemoveFromWatchlist(
	executionContext context.Context, symbol string,
) error {
	return watchlistApplication.tradingSymbolUseCase.RemoveFromWatchlist(executionContext, symbol)
}
