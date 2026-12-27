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

// KCandleFollowService keeps one live follow per spot trading symbol, started by the first viewer and ended by the last, so many viewers share one source connection.
type KCandleFollowService struct {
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

func NewKCandleFollowService(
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
) *KCandleFollowService {
	kCandleFollowService := &KCandleFollowService{
		tradingSymbols:      tradingSymbols,
		now:                 now,
		marketCatalogDomain: marketCatalogDomain,
		registry:            newKCandleFollowRegistry(updateIntervalCeiling, now),
		persistence:         newKCandleFollowPersistence(kCandles, liveKCandleSnapshotRepository),
	}
	kCandleFollowService.feed = newKCandleFollowFeed(
		"spot", liveMarketDataProxy, now, quietTimeout, maximumRetryDelay, kCandleFollowService.report)
	kCandleFollowService.relayFeed = newKCandleFollowFeed(
		"spot relay", newKCandleSnapshotRelay(liveKCandleSnapshotRepository, now, relayInterval, quietTimeout),
		now, quietTimeout, maximumRetryDelay, kCandleFollowService.reportRelayed)

	return kCandleFollowService
}

// WatchKCandles joins the viewer to the symbol's follow, starting it if needed; the viewer leaves when their context ends, and the returned channel closes then or when the service stops.
func (kCandleFollowService *KCandleFollowService) WatchKCandles(
	executionContext context.Context, symbol string,
) (<-chan KCandleFollowUpdateDto, error) {
	registeredSymbol, isRegistered, findError := kCandleFollowService.tradingSymbols.
		FindBySymbol(executionContext, symbol)
	if findError != nil {
		return nil, findError
	}

	// The market comes only from registration; it is deliberately never guessed from the symbol name.
	if !isRegistered {
		return nil, fmt.Errorf("%w: %s", tradingsymbol.ErrTradingSymbolNotRegistered, symbol)
	}

	marketDomain := kCandleFollowService.marketCatalogDomain.MarketOf(registeredSymbol.Market)

	if !marketDomain.FollowsFixedRoster() {
		return kCandleFollowService.registry.watch(
			executionContext, symbol, marketDomain.Value(), kCandleFollowService.feed)
	}

	rosteredUpdates, isOnRoster, watchError := kCandleFollowService.registry.watchFollowed(executionContext, symbol)
	if watchError != nil || isOnRoster {
		return rosteredUpdates, watchError
	}

	// A symbol off the roster is told so rather than given a live-looking follow the roster never asked for. Its channel
	// stays open until the viewer leaves, since a closed one means the feed ended.
	updates := make(chan KCandleFollowUpdateDto, 1)
	updates <- KCandleFollowUpdateDto{
		Symbol: symbol,
		Status: kCandleFollowService.statusWithoutPlace(marketDomain, kCandleFollowService.now()),
	}
	go func() {
		<-executionContext.Done()
		close(updates)
	}()

	return updates, nil
}

// RefreshFixedFollows gives the live places of ceiling-limited markets to the earliest-registered watched symbols, followed from the source; only the replica on duty does this.
// Places are released before new ones are taken, because exceeding the source's limit even briefly drops every place.
func (kCandleFollowService *KCandleFollowService) RefreshFixedFollows(
	executionContext context.Context,
) error {
	return kCandleFollowService.followRoster(executionContext, kCandleFollowService.feed)
}

// RefreshRelayedFollows follows the same roster from what the replica on duty saw, for a replica off duty, so its viewers see live updates without spending a place.
func (kCandleFollowService *KCandleFollowService) RefreshRelayedFollows(
	executionContext context.Context,
) error {
	return kCandleFollowService.followRoster(executionContext, kCandleFollowService.relayFeed)
}

// followRoster follows the roster from the given feed, swapping any line of the other feed for one of this one.
func (kCandleFollowService *KCandleFollowService) followRoster(
	executionContext context.Context, feed *kCandleFollowFeed,
) error {
	watchedSymbols, findError := kCandleFollowService.tradingSymbols.FindWatched(
		executionContext)
	if findError != nil {
		return findError
	}

	// One clock reading for the whole round, so the roster and the end reasons use the same trading day.
	currentTime := kCandleFollowService.now()

	// Same roster the console reads, so what it promises and what this does cannot drift.
	wantedChannels := tradingsymbol.NewLiveFollowRosterDomain(
		watchedSymbols, kCandleFollowService.marketCatalogDomain, currentTime).Channels()

	// Lines and symbols are retired separately: a roster change replaces a line, but symbols on both old and new lines must not be told they lost their place.
	departing, retired := kCandleFollowService.registry.takeUnwanted(wantedChannels, feed)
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
		retiredFollow.publishWithoutPlace(kCandleFollowService.statusWithoutPlace(
			kCandleFollowService.marketCatalogDomain.MarketOf(string(retiredFollow.market)), currentTime))
		retiredFollow.end()
	}

	kCandleFollowService.registry.openMissing(executionContext, wantedChannels, feed)

	return nil
}

// statusWithoutPlace tells a shut market, whose updates come back by themselves, from a place given to another symbol.
func (kCandleFollowService *KCandleFollowService) statusWithoutPlace(
	marketDomain market.MarketDomain, currentTime time.Time,
) string {
	if marketDomain.IsOpen(currentTime) {
		return KCandleFollowStatusUnavailable
	}

	return KCandleFollowStatusMarketClosed
}

// Stop ends every follow and closes all viewers' updates, then stores what is still queued; viewers arriving afterwards are turned away.
func (kCandleFollowService *KCandleFollowService) Stop() {
	if !kCandleFollowService.registry.stop() {
		return
	}

	// Every channel has ended, so no report can queue more while the persistence drains.
	kCandleFollowService.persistence.stop(kCandleFollowPersistenceDrainGrace)
}

// FollowedSymbolCount is how many symbols are followed, however many watch each.
func (kCandleFollowService *KCandleFollowService) FollowedSymbolCount() int {
	return kCandleFollowService.registry.followedSymbolCount()
}

// report passes the candle on to viewers first, then hands storage to the persistence worker: the snapshot for the replicas off duty when rostered, and the candle itself once closed.
func (kCandleFollowService *KCandleFollowService) report(
	follow *kCandleFollowSymbol, liveKCandle LiveKCandleVo,
) {
	now := kCandleFollowService.now()
	admitted := follow.pass(liveKCandle, now)

	// Every sighting is passed on, throttled or not, so relays see the same minutes the source reported.
	if follow.isOnARoster {
		kCandleFollowService.persistence.enqueueSnapshot(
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
	kCandleFollowService.persistence.enqueueClosedCandle(kCandleDomain.ToEntity())
}

// reportRelayed only passes the candle on: the replica on duty already stores the closed one.
func (kCandleFollowService *KCandleFollowService) reportRelayed(
	follow *kCandleFollowSymbol, liveKCandle LiveKCandleVo,
) {
	follow.pass(liveKCandle, kCandleFollowService.now())
}

type KCandleFollowApplication struct {
	kCandleFollowService *KCandleFollowService
}

func NewKCandleFollowApplication(
	kCandleFollowService *KCandleFollowService,
) *KCandleFollowApplication {
	return &KCandleFollowApplication{kCandleFollowService: kCandleFollowService}
}

// WatchKCandles streams one symbol's updates until ctx is cancelled.
func (kCandleFollowApplication *KCandleFollowApplication) WatchKCandles(
	executionContext context.Context, symbol string,
) (<-chan KCandleFollowUpdateDto, error) {
	return kCandleFollowApplication.kCandleFollowService.WatchKCandles(executionContext, symbol)
}

// RefreshFixedFollows reallocates live-follow slots on markets that cap how many symbols can be followed at once.
func (kCandleFollowApplication *KCandleFollowApplication) RefreshFixedFollows(
	executionContext context.Context,
) error {
	return kCandleFollowApplication.kCandleFollowService.RefreshFixedFollows(executionContext)
}

// RefreshRelayedFollows follows the roster from what the replica on duty saw, for a replica off duty.
func (kCandleFollowApplication *KCandleFollowApplication) RefreshRelayedFollows(
	executionContext context.Context,
) error {
	return kCandleFollowApplication.kCandleFollowService.RefreshRelayedFollows(executionContext)
}

func (kCandleFollowApplication *KCandleFollowApplication) Stop() {
	kCandleFollowApplication.kCandleFollowService.Stop()
}
