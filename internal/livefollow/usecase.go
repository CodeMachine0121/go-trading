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
func (kCandleFollowUseCase *KCandleFollowUseCase) WatchKCandles(
	executionContext context.Context, symbol string,
) (<-chan KCandleFollowUpdateDto, error) {
	registeredSymbol, isRegistered, findError := kCandleFollowUseCase.tradingSymbols.
		FindBySymbol(executionContext, symbol)
	if findError != nil {
		return nil, findError
	}

	// The market comes only from registration; it is deliberately never guessed from the symbol name.
	if !isRegistered {
		return nil, fmt.Errorf("%w: %s", tradingsymbol.ErrTradingSymbolNotRegistered, symbol)
	}

	marketDomain := kCandleFollowUseCase.marketCatalogDomain.MarketOf(registeredSymbol.Market)

	if !marketDomain.FollowsFixedRoster() {
		return kCandleFollowUseCase.registry.watch(
			executionContext, symbol, marketDomain.Value(), kCandleFollowUseCase.feed)
	}

	rosteredUpdates, isOnRoster, watchError := kCandleFollowUseCase.registry.watchFollowed(executionContext, symbol)
	if watchError != nil || isOnRoster {
		return rosteredUpdates, watchError
	}

	// A symbol off the roster is told so rather than given a live-looking follow the roster never asked for. Its channel
	// stays open until the viewer leaves, since a closed one means the feed ended.
	updates := make(chan KCandleFollowUpdateDto, 1)
	updates <- KCandleFollowUpdateDto{
		Symbol: symbol,
		Status: kCandleFollowUseCase.statusWithoutPlace(marketDomain, kCandleFollowUseCase.now()),
	}
	go func() {
		<-executionContext.Done()
		close(updates)
	}()

	return updates, nil
}

// RefreshFixedFollows gives the live places of ceiling-limited markets to the earliest-registered watched symbols, followed from the source; only the replica on duty does this.
// Places are released before new ones are taken, because exceeding the source's limit even briefly drops every place.
func (kCandleFollowUseCase *KCandleFollowUseCase) RefreshFixedFollows(
	executionContext context.Context,
) error {
	return kCandleFollowUseCase.followRoster(executionContext, kCandleFollowUseCase.feed)
}

// RefreshRelayedFollows follows the same roster from what the replica on duty saw, for a replica off duty, so its viewers see live updates without spending a place.
func (kCandleFollowUseCase *KCandleFollowUseCase) RefreshRelayedFollows(
	executionContext context.Context,
) error {
	return kCandleFollowUseCase.followRoster(executionContext, kCandleFollowUseCase.relayFeed)
}

// followRoster follows the roster from the given feed, swapping any line of the other feed for one of this one.
func (kCandleFollowUseCase *KCandleFollowUseCase) followRoster(
	executionContext context.Context, feed *kCandleFollowFeed,
) error {
	watchedSymbols, findError := kCandleFollowUseCase.tradingSymbols.FindWatched(
		executionContext)
	if findError != nil {
		return findError
	}

	// One clock reading for the whole round, so the roster and the end reasons use the same trading day.
	currentTime := kCandleFollowUseCase.now()

	// Same roster the console reads, so what it promises and what this does cannot drift.
	wantedChannels := tradingsymbol.NewLiveFollowRosterDomain(
		watchedSymbols, kCandleFollowUseCase.marketCatalogDomain, currentTime).Channels()

	// Lines and symbols are retired separately: a roster change replaces a line, but symbols on both old and new lines must not be told they lost their place.
	departing, retired := kCandleFollowUseCase.registry.takeUnwanted(wantedChannels, feed)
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
		retiredFollow.publishWithoutPlace(kCandleFollowUseCase.statusWithoutPlace(
			kCandleFollowUseCase.marketCatalogDomain.MarketOf(string(retiredFollow.market)), currentTime))
		retiredFollow.end()
	}

	kCandleFollowUseCase.registry.openMissing(executionContext, wantedChannels, feed)

	return nil
}

// statusWithoutPlace tells a shut market, whose updates come back by themselves, from a place given to another symbol.
func (kCandleFollowUseCase *KCandleFollowUseCase) statusWithoutPlace(
	marketDomain market.MarketDomain, currentTime time.Time,
) string {
	if marketDomain.IsOpen(currentTime) {
		return KCandleFollowStatusUnavailable
	}

	return KCandleFollowStatusMarketClosed
}

// Stop ends every follow and closes all viewers' updates, then stores what is still queued; viewers arriving afterwards are turned away.
func (kCandleFollowUseCase *KCandleFollowUseCase) Stop() {
	if !kCandleFollowUseCase.registry.stop() {
		return
	}

	// Every channel has ended, so no report can queue more while the persistence drains.
	kCandleFollowUseCase.persistence.stop(kCandleFollowPersistenceDrainGrace)
}

// FollowedSymbolCount is how many symbols are followed, however many watch each.
func (kCandleFollowUseCase *KCandleFollowUseCase) FollowedSymbolCount() int {
	return kCandleFollowUseCase.registry.followedSymbolCount()
}

// report passes the candle on to viewers first, then hands storage to the persistence worker: the snapshot for the replicas off duty when rostered, and the candle itself once closed.
func (kCandleFollowUseCase *KCandleFollowUseCase) report(
	follow *kCandleFollowSymbol, liveKCandle LiveKCandleVo,
) {
	now := kCandleFollowUseCase.now()
	admitted := follow.pass(liveKCandle, now)

	// Every sighting is passed on, throttled or not, so relays see the same minutes the source reported.
	if follow.isOnARoster {
		kCandleFollowUseCase.persistence.enqueueSnapshot(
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
	kCandleFollowUseCase.persistence.enqueueClosedCandle(kCandleDomain.ToEntity())
}

// reportRelayed only passes the candle on: the replica on duty already stores the closed one.
func (kCandleFollowUseCase *KCandleFollowUseCase) reportRelayed(
	follow *kCandleFollowSymbol, liveKCandle LiveKCandleVo,
) {
	follow.pass(liveKCandle, kCandleFollowUseCase.now())
}
