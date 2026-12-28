package livefollow

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// ILiveKCandleSnapshotRepository holds the latest the replica on duty saw of each rostered symbol's minute, read by the
// rest.
type ILiveKCandleSnapshotRepository interface {
	// Save replaces that symbol's snapshot of that minute.
	Save(ctx context.Context, snapshot LiveKCandleSnapshot) error

	// ListObservedAfter returns the symbols' snapshots seen after since, oldest minute first, then oldest sighting.
	ListObservedAfter(
		ctx context.Context, symbols []string, since time.Time,
	) ([]LiveKCandleSnapshot, error)

	// DeleteObservedBefore drops snapshots nobody can still need.
	DeleteObservedBefore(ctx context.Context, cutoff time.Time) error
}

// ILiveMarketDataProxy follows a channel of symbols (the unit data plans are sold in) and streams each symbol's
// restated candle; closing the channel is the only end-of-feed signal. It makes one attempt and never reconnects, so
// retry and give-up rules stay testable in the domain.
type ILiveMarketDataProxy interface {
	FollowKCandles(
		ctx context.Context, channel tradingsymbol.LiveFollowChannelVo,
	) (<-chan LiveKCandleVo, error)
}

// ITradingSymbolReader tells the live follow which market a spot symbol trades on and which symbols are followed.
type ITradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the symbol.
	FindBySymbol(ctx context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error)
	// ListWatched is ordered by registration time, which is how a market that limits the follows gives its places away.
	ListWatched(ctx context.Context) ([]tradingsymbol.TradingSymbol, error)
}

// IContractTradingSymbolReader tells the live follow whether a contract is registered and followed.
type IContractTradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the contract.
	FindBySymbol(ctx context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error)
}

// IKCandleSaver stores the closed K candles the live follow saw.
type IKCandleSaver interface {
	// Save overwrites any candle with the same symbol and open time.
	Save(ctx context.Context, kCandle kcandle.KCandle) (kcandle.KCandle, error)
}
