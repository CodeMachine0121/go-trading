package livefollow

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// kCandleFollowRegistry holds the follows of one kind of market and the lines open for them under one lock, so every
// symbol has one follow however many watch it. Lines are ended outside the lock, because ending one waits for it.
type kCandleFollowRegistry struct {
	updateIntervalCeiling time.Duration
	// throttledSince is when a new follow counts as having last sent an update.
	throttledSince func() time.Time

	mutex   sync.Mutex
	follows map[string]*kCandleFollowSymbol
	// channels is keyed by the symbol set on each line, so a roster producing the same set matches the line already open.
	channels map[string]*kCandleFollowChannel
	stopped  bool
}

func newKCandleFollowRegistry(
	updateIntervalCeiling time.Duration, throttledSince func() time.Time,
) *kCandleFollowRegistry {
	return &kCandleFollowRegistry{
		updateIntervalCeiling: updateIntervalCeiling,
		throttledSince:        throttledSince,
		follows:               make(map[string]*kCandleFollowSymbol),
		channels:              make(map[string]*kCandleFollowChannel),
	}
}

// watch joins a viewer to the symbol's follow until their context ends, starting the follow on a line of its own from
// the given feed when nobody watches it yet.
func (k *kCandleFollowRegistry) watch(
	executionContext context.Context, symbol string, symbolMarket market.MarketVo, feed *kCandleFollowFeed,
) (<-chan KCandleFollowUpdateDto, error) {
	k.mutex.Lock()
	defer k.mutex.Unlock()

	if k.stopped {
		return nil, ErrKCandleFollowStopped
	}

	follow, isFollowing := k.follows[symbol]
	if !isFollowing {
		follow = newKCandleFollowSymbol(symbol, symbolMarket, false,
			NewViewerUpdateThrottleDomain(k.updateIntervalCeiling, k.throttledSince()))
		k.follows[symbol] = follow
		k.open(executionContext, tradingsymbol.NewLiveFollowChannelVo(symbolMarket, []string{symbol}),
			map[string]*kCandleFollowSymbol{symbol: follow}, feed)
	}

	return k.seat(executionContext, follow), nil
}

// watchFollowed joins a viewer to a follow that is already there, and returns false when there is none.
func (k *kCandleFollowRegistry) watchFollowed(
	executionContext context.Context, symbol string,
) (<-chan KCandleFollowUpdateDto, bool, error) {
	k.mutex.Lock()
	defer k.mutex.Unlock()

	if k.stopped {
		return nil, false, ErrKCandleFollowStopped
	}

	follow, isFollowing := k.follows[symbol]
	if !isFollowing {
		return nil, false, nil
	}

	return k.seat(executionContext, follow), true, nil
}

// seat adds a viewer with the lock held; they give the seat up when their context ends.
func (k *kCandleFollowRegistry) seat(
	executionContext context.Context, follow *kCandleFollowSymbol,
) <-chan KCandleFollowUpdateDto {
	viewer := follow.join()
	go viewer.leaveWhenDone(executionContext, k)

	return viewer.updates
}

// open starts a line with the lock held; the line outlives its requester, so it must not inherit their cancellable context.
func (k *kCandleFollowRegistry) open(
	executionContext context.Context,
	channel tradingsymbol.LiveFollowChannelVo,
	follows map[string]*kCandleFollowSymbol,
	feed *kCandleFollowFeed,
) {
	channelContext, cancel := context.WithCancel(context.WithoutCancel(executionContext))
	openChannel := newKCandleFollowChannel(channel, follows, cancel, feed)
	k.channels[channel.Key] = openChannel

	go feed.keep(channelContext, openChannel)
}

// takeLineLeftBy removes the viewer and, when that ends the follow, the follow and its line, which it returns for the
// caller to cancel.
func (k *kCandleFollowRegistry) takeLineLeftBy(viewer kCandleFollowViewer) (*kCandleFollowChannel, bool) {
	k.mutex.Lock()
	defer k.mutex.Unlock()

	symbol := viewer.follow.symbol
	// Check it is still the follow this viewer joined; a replacement reuses ids from zero and would otherwise lose another viewer's stream.
	if k.follows[symbol] != viewer.follow || !viewer.follow.leave(viewer.id) {
		return nil, false
	}
	delete(k.follows, symbol)

	// A viewer-started follow is alone on its line, so the last viewer takes the line with it.
	channelKey := tradingsymbol.NewLiveFollowChannelVo(viewer.follow.market, []string{symbol}).Key
	departingChannel, isOpen := k.channels[channelKey]
	delete(k.channels, channelKey)

	return departingChannel, isOpen
}

// takeUnwanted removes the rostered lines the wanted roster no longer names, or names from another feed, and returns
// them together with the follows nobody wants any more, for the caller to end.
func (k *kCandleFollowRegistry) takeUnwanted(
	wantedChannels []tradingsymbol.LiveFollowChannelVo, feed *kCandleFollowFeed,
) ([]*kCandleFollowChannel, []*kCandleFollowSymbol) {
	k.mutex.Lock()
	defer k.mutex.Unlock()

	if k.stopped {
		return nil, nil
	}

	isWantedChannel := make(map[string]bool, len(wantedChannels))
	isWantedSymbol := make(map[string]bool)
	for _, wantedChannel := range wantedChannels {
		isWantedChannel[wantedChannel.Key] = true
		for _, symbol := range wantedChannel.Symbols {
			isWantedSymbol[symbol] = true
		}
	}

	departing := make([]*kCandleFollowChannel, 0)
	retired := make([]*kCandleFollowSymbol, 0)
	for key, openChannel := range k.channels {
		// A wanted line from another feed is replaced too, so a replica never follows the source off duty or relays on duty.
		if (isWantedChannel[key] && openChannel.feed == feed) || !openChannel.isRostered() {
			continue
		}

		departing = append(departing, openChannel)
		delete(k.channels, key)

		// A symbol the new roster still wants keeps its viewers across the line replacement; only unwanted ones are retired.
		for symbol, follow := range openChannel.follows {
			if !isWantedSymbol[symbol] {
				retired = append(retired, follow)
				delete(k.follows, symbol)
			}
		}
	}

	return departing, retired
}

// openMissing opens every wanted line not already open.
func (k *kCandleFollowRegistry) openMissing(
	executionContext context.Context, wantedChannels []tradingsymbol.LiveFollowChannelVo, feed *kCandleFollowFeed,
) {
	k.mutex.Lock()
	defer k.mutex.Unlock()

	if k.stopped {
		return
	}

	throttledSince := k.throttledSince()
	for _, wantedChannel := range wantedChannels {
		if _, isOpen := k.channels[wantedChannel.Key]; isOpen {
			continue
		}

		follows := make(map[string]*kCandleFollowSymbol, len(wantedChannel.Symbols))
		for _, symbol := range wantedChannel.Symbols {
			// Reuse a follow that survived a line replacement so its viewers keep their stream.
			follow, isFollowing := k.follows[symbol]
			if !isFollowing {
				follow = newKCandleFollowSymbol(symbol, wantedChannel.Market, true,
					NewViewerUpdateThrottleDomain(k.updateIntervalCeiling, throttledSince))
				k.follows[symbol] = follow
			}
			follows[symbol] = follow
		}

		k.open(executionContext, wantedChannel, follows, feed)
	}
}

// stop ends every line and then every viewer's updates, and turns later viewers away; only the first call returns true.
func (k *kCandleFollowRegistry) stop() bool {
	k.mutex.Lock()
	if k.stopped {
		k.mutex.Unlock()

		return false
	}
	k.stopped = true
	stoppedChannels := slices.Collect(maps.Values(k.channels))
	stoppedFollows := slices.Collect(maps.Values(k.follows))
	clear(k.channels)
	clear(k.follows)
	k.mutex.Unlock()

	for _, openChannel := range stoppedChannels {
		openChannel.end()
	}
	for _, follow := range stoppedFollows {
		follow.end()
	}

	return true
}

// followedSymbolCount is the only observable effect of the one-follow-per-symbol rule.
func (k *kCandleFollowRegistry) followedSymbolCount() int {
	k.mutex.Lock()
	defer k.mutex.Unlock()

	return len(k.follows)
}
