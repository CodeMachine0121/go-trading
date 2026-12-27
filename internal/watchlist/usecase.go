package watchlist

import (
	"context"
	"log"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type WatchlistUseCase struct {
	tradingSymbolUseCase    *tradingsymbol.TradingSymbolUseCase
	kCandleIngestionUseCase *kcandle.KCandleIngestionUseCase
}

func NewWatchlistUseCase(
	tradingSymbolUseCase *tradingsymbol.TradingSymbolUseCase,
	kCandleIngestionUseCase *kcandle.KCandleIngestionUseCase,
) *WatchlistUseCase {
	return &WatchlistUseCase{
		tradingSymbolUseCase:    tradingSymbolUseCase,
		kCandleIngestionUseCase: kCandleIngestionUseCase,
	}
}

// AddToWatchlist also backfills the symbol immediately, because scheduled rounds only collect newly
// closed candles and a symbol added after market close would otherwise stay empty until restart; a
// failed backfill is only logged since the add itself succeeded.
func (watchlistUseCase *WatchlistUseCase) AddToWatchlist(
	executionContext context.Context, entryDto tradingsymbol.WatchlistEntryDto,
) error {
	if addError := watchlistUseCase.tradingSymbolUseCase.AddToWatchlist(
		executionContext, entryDto); addError != nil {
		return addError
	}

	if _, catchUpError := watchlistUseCase.kCandleIngestionUseCase.CatchUpSymbol(
		executionContext, entryDto.Symbol); catchUpError != nil {
		log.Printf("watchlist: %s was added but could not be caught up: %v",
			entryDto.Symbol, catchUpError)
	}

	return nil
}

// RemoveFromWatchlist stops ingestion but keeps the candles already stored.
func (watchlistUseCase *WatchlistUseCase) RemoveFromWatchlist(
	executionContext context.Context, symbol string,
) error {
	return watchlistUseCase.tradingSymbolUseCase.RemoveFromWatchlist(executionContext, symbol)
}
