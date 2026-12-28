package livefollow

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// liveKCandleSnapshotRetention keeps snapshots long enough for a relay that reconnected after a short outage, and no longer.
const liveKCandleSnapshotRetention = 10 * time.Minute

// kCandleFollowPersistenceDrainGrace is how long Stop waits for queued storage; it fits inside the server's shutdown grace.
const kCandleFollowPersistenceDrainGrace = 5 * time.Second

// ErrKCandleFollowStopped lets callers tell "shutting down" apart from "this market cannot be followed".
var ErrKCandleFollowStopped = errors.New("k candle follow stopped")

// KCandleFollowUseCase keeps one live follow per spot trading symbol, started by the first viewer and ended by the last, so many viewers share one source connection.
type KCandleFollowUseCase struct {
	tradingSymbols      ITradingSymbolReader
	now                 func() time.Time
	marketCatalogDomain market.MarketCatalogDomain
	registry            *kCandleFollowRegistry
	// feed follows from the source.
	feed *kCandleFollowFeed
	// relayFeed follows a roster from what the replica on duty saw, for a replica off duty.
	relayFeed *kCandleFollowFeed
	// persistence stores closed candles and snapshots off the feed consumer, so viewers never wait on the database.
	persistence *kCandleFollowPersistence
}

func NewKCandleFollowUseCase(
	liveMarketDataProxy ILiveMarketDataProxy,
	kCandles IKCandleSaver,
	tradingSymbols ITradingSymbolReader,
	now func() time.Time,
	marketCatalogDomain market.MarketCatalogDomain,
	updateIntervalCeiling time.Duration,
	quietTimeout time.Duration,
	maximumRetryDelay time.Duration,
	liveKCandleSnapshotRepository ILiveKCandleSnapshotRepository,
	relayInterval time.Duration,
) *KCandleFollowUseCase {
	kCandleFollowUseCase := &KCandleFollowUseCase{
		tradingSymbols:      tradingSymbols,
		now:                 now,
		marketCatalogDomain: marketCatalogDomain,
		registry:            newKCandleFollowRegistry(updateIntervalCeiling, now),
		persistence:         newKCandleFollowPersistence(kCandles, liveKCandleSnapshotRepository),
	}
	kCandleFollowUseCase.feed = newKCandleFollowFeed(
		"spot", liveMarketDataProxy, now, quietTimeout, maximumRetryDelay, kCandleFollowUseCase.report)
	kCandleFollowUseCase.relayFeed = newKCandleFollowFeed(
		"spot relay", newKCandleSnapshotRelay(liveKCandleSnapshotRepository, now, relayInterval, quietTimeout),
		now, quietTimeout, maximumRetryDelay, kCandleFollowUseCase.reportRelayed)

	return kCandleFollowUseCase
}

// WatchKCandles joins the viewer to the symbol's follow, starting it if needed; the viewer leaves when their context ends, and the returned channel closes then or when the live follow stops.
func (u *KCandleFollowUseCase) WatchKCandles(
	executionContext context.Context, symbol string,
) (<-chan KCandleFollowUpdateDto, error) {
	registeredSymbol, isRegistered, findError := u.tradingSymbols.
		FindBySymbol(executionContext, symbol)
	if findError != nil {
		return nil, findError
	}

	// The market comes only from registration; it is deliberately never guessed from the symbol name.
	if !isRegistered {
		return nil, fmt.Errorf("%w: %s", tradingsymbol.ErrTradingSymbolNotRegistered, symbol)
	}

	marketDomain := u.marketCatalogDomain.MarketOf(registeredSymbol.Market)

	if !marketDomain.FollowsFixedRoster() {
		return u.registry.watch(
			executionContext, symbol, marketDomain.Value(), u.feed)
	}

	rosteredUpdates, isOnRoster, watchError := u.registry.watchFollowed(executionContext, symbol)
	if watchError != nil || isOnRoster {
		return rosteredUpdates, watchError
	}

	// A symbol off the roster is told so rather than given a live-looking follow the roster never asked for. Its channel
	// stays open until the viewer leaves, since a closed one means the feed ended.
	updates := make(chan KCandleFollowUpdateDto, 1)
	updates <- KCandleFollowUpdateDto{
		Symbol: symbol,
		Status: u.statusWithoutPlace(marketDomain, u.now()),
	}
	go func() {
		<-executionContext.Done()
		close(updates)
	}()

	return updates, nil
}

// RefreshFixedFollows gives the live places of ceiling-limited markets to the earliest-registered watched symbols, followed from the source; only the replica on duty does this.
// Places are released before new ones are taken, because exceeding the source's limit even briefly drops every place.
func (u *KCandleFollowUseCase) RefreshFixedFollows(
	executionContext context.Context,
) error {
	return u.followRoster(executionContext, u.feed)
}

// RefreshRelayedFollows follows the same roster from what the replica on duty saw, for a replica off duty, so its viewers see live updates without spending a place.
func (u *KCandleFollowUseCase) RefreshRelayedFollows(
	executionContext context.Context,
) error {
	return u.followRoster(executionContext, u.relayFeed)
}

// followRoster follows the roster from the given feed, swapping any line of the other feed for one of this one.
func (u *KCandleFollowUseCase) followRoster(
	executionContext context.Context, feed *kCandleFollowFeed,
) error {
	watchedSymbols, findError := u.tradingSymbols.ListWatched(
		executionContext)
	if findError != nil {
		return findError
	}

	// One clock reading for the whole round, so the roster and the end reasons use the same trading day.
	currentTime := u.now()

	// Same roster the console reads, so what it promises and what this does cannot drift.
	wantedChannels := tradingsymbol.NewLiveFollowRosterDomain(
		watchedSymbols, u.marketCatalogDomain, currentTime).Channels()

	// Lines and symbols are retired separately: a roster change replaces a line, but symbols on both old and new lines must not be told they lost their place.
	departing, retired := u.registry.takeUnwanted(wantedChannels, feed)
	isRetired := make(map[string]bool, len(retired))
	for _, retiredFollow := range retired {
		isRetired[retiredFollow.symbol] = true
	}
	for _, departingChannel := range departing {
		departingChannel.end()
		departingChannel.publishStalled(isRetired)
	}

	// The end reason must be decided now; afterwards "market closed" and "place taken" look identical.
	for _, retiredFollow := range retired {
		retiredFollow.publishWithoutPlace(u.statusWithoutPlace(
			u.marketCatalogDomain.MarketOf(string(retiredFollow.market)), currentTime))
		retiredFollow.end()
	}

	u.registry.openMissing(executionContext, wantedChannels, feed)

	return nil
}

// statusWithoutPlace tells a shut market, whose updates come back by themselves, from a place given to another symbol.
func (u *KCandleFollowUseCase) statusWithoutPlace(
	marketDomain market.MarketDomain, currentTime time.Time,
) string {
	if marketDomain.IsOpen(currentTime) {
		return KCandleFollowStatusUnavailable
	}

	return KCandleFollowStatusMarketClosed
}

// Stop ends every follow and closes all viewers' updates, then stores what is still queued; viewers arriving afterwards are turned away.
func (u *KCandleFollowUseCase) Stop() {
	if !u.registry.stop() {
		return
	}

	// Every channel has ended, so no report can queue more while the persistence drains.
	u.persistence.stop(kCandleFollowPersistenceDrainGrace)
}

// FollowedSymbolCount is how many symbols are followed, however many watch each.
func (u *KCandleFollowUseCase) FollowedSymbolCount() int {
	return u.registry.followedSymbolCount()
}

// report passes the candle on to viewers first, then hands storage to the persistence worker: the snapshot for the replicas off duty when rostered, and the candle itself once closed.
func (u *KCandleFollowUseCase) report(
	follow *kCandleFollowSymbol, liveKCandle LiveKCandleVo,
) {
	now := u.now()
	admitted := follow.pass(liveKCandle, now)

	// Every sighting is passed on, throttled or not, so relays see the same minutes the source reported.
	if follow.isOnARoster {
		u.persistence.enqueueSnapshot(
			NewLiveKCandleSnapshotDomain(liveKCandle, now).ToEntity())
	}

	if !admitted || !liveKCandle.Closed {
		return
	}

	// Stored through the ordinary K candle rules; failures are only logged because the scheduled round will cover them.
	kCandleDomain, validationError := kcandle.NewKCandleDomain(liveKCandle.ToWriteDto(), now)
	if validationError != nil {
		log.Printf("live k candle follow: %s at %s skipped: %v",
			liveKCandle.Symbol, liveKCandle.OpenTime.UTC(), validationError)

		return
	}
	u.persistence.enqueueClosedCandle(kCandleDomain.ToEntity())
}

// reportRelayed only passes the candle on: the replica on duty already stores the closed one.
func (u *KCandleFollowUseCase) reportRelayed(
	follow *kCandleFollowSymbol, liveKCandle LiveKCandleVo,
) {
	follow.pass(liveKCandle, u.now())
}
