package watchlist

import (
	"context"
	"log"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// WatchlistUseCase decides which spot symbols are kept up to date, and catches a newly added one up at once.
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
func (u *WatchlistUseCase) AddToWatchlist(
	ctx context.Context, entryDto tradingsymbol.WatchlistEntryDto,
) error {
	if err := u.tradingSymbolUseCase.AddToWatchlist(
		ctx, entryDto); err != nil {
		return err
	}

	if _, err := u.kCandleIngestionUseCase.CatchUpSymbol(
		ctx, entryDto.Symbol); err != nil {
		log.Printf("watchlist: %s was added but could not be caught up: %v",
			entryDto.Symbol, err)
	}

	return nil
}

// RemoveFromWatchlist stops ingestion but keeps the candles already stored.
func (u *WatchlistUseCase) RemoveFromWatchlist(
	ctx context.Context, symbol string,
) error {
	return u.tradingSymbolUseCase.RemoveFromWatchlist(ctx, symbol)
}
