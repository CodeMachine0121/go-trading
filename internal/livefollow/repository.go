package livefollow

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=livefollow -self_package=github.com/CodeMachine0121/go-trading/internal/livefollow -mock_names=ILiveKCandleSnapshotRepository=MockLiveKCandleSnapshotRepository,ILiveMarketDataProxy=MockLiveMarketDataProxy,ITradingSymbolReader=MockTradingSymbolReader,IContractTradingSymbolReader=MockContractTradingSymbolReader,IKCandleSaver=MockKCandleSaver

// ILiveKCandleSnapshotRepository holds the latest the replica on duty saw of each rostered symbol's minute, read by the rest.
type ILiveKCandleSnapshotRepository interface {
	// Save replaces that symbol's snapshot of that minute.
	Save(executionContext context.Context, snapshot LiveKCandleSnapshot) error

	// FindObservedAfter returns the symbols' snapshots seen after since, oldest minute first, then oldest sighting.
	FindObservedAfter(
		executionContext context.Context, symbols []string, since time.Time,
	) ([]LiveKCandleSnapshot, error)

	// DeleteObservedBefore drops snapshots nobody can still need.
	DeleteObservedBefore(executionContext context.Context, cutoff time.Time) error
}

// ILiveMarketDataProxy follows a channel of symbols (the unit data plans are sold in) and streams each symbol's restated candle; closing the channel is the only end-of-feed signal.
// It makes one attempt and never reconnects, so retry and give-up rules stay testable in the domain.
type ILiveMarketDataProxy interface {
	FollowKCandles(
		executionContext context.Context, channel tradingsymbol.LiveFollowChannelVo,
	) (<-chan LiveKCandleVo, error)
}

// ITradingSymbolReader tells the live follow which market a spot symbol trades on and which symbols are followed.
type ITradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the symbol.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error)
	// FindWatched is ordered by registration time, which is how a market that limits the follows gives its places away.
	FindWatched(executionContext context.Context) ([]tradingsymbol.TradingSymbol, error)
}

// IContractTradingSymbolReader tells the live follow whether a contract is registered and followed.
type IContractTradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the contract.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error)
}

// IKCandleSaver stores the closed K candles the live follow saw.
type IKCandleSaver interface {
	// Save overwrites any candle with the same symbol and open time.
	Save(executionContext context.Context, kCandle kcandle.KCandle) (kcandle.KCandle, error)
}
