package livefollow

import (
	"context"
	"log"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// kCandleFollowChannel is one live line and the symbols on it, which break, stall and recover together; its identity is the exact symbol set, so a changed set means a new channel.
type kCandleFollowChannel struct {
	channel  tradingsymbol.LiveFollowChannelVo
	follows  map[string]*kCandleFollowSymbol
	cancel   context.CancelFunc
	finished chan struct{}
	// feed is where the line's candles come from: the source, or what the replica on duty saw.
	feed *kCandleFollowFeed
}

func newKCandleFollowChannel(
	channel tradingsymbol.LiveFollowChannelVo,
	follows map[string]*kCandleFollowSymbol,
	cancel context.CancelFunc,
	feed *kCandleFollowFeed,
) *kCandleFollowChannel {
	return &kCandleFollowChannel{
		channel:  channel,
		follows:  follows,
		cancel:   cancel,
		finished: make(chan struct{}),
		feed:     feed,
	}
}

// isRostered reports whether the channel exists because of a market roster rather than a viewer; only those are the roster's to retire.
func (followChannel *kCandleFollowChannel) isRostered() bool {
	for _, follow := range followChannel.follows {
		if follow.isOnARoster {
			return true
		}
	}

	return false
}

// deliver hands the line's candles to their symbols until the connection ends or goes quiet, since an open-looking but silent connection is a feed's usual failure mode.
func (followChannel *kCandleFollowChannel) deliver(
	attemptContext context.Context, healthDomain *LiveChannelHealthDomain, liveKCandles <-chan LiveKCandleVo,
) {
	feed := followChannel.feed
	quietCheck := time.NewTicker(healthDomain.QuietCheckInterval())
	defer quietCheck.Stop()

	for {
		select {
		case <-attemptContext.Done():
			return

		case liveKCandle, isDelivering := <-liveKCandles:
			if !isDelivering {
				return
			}

			// Any candle proves the line is alive; silence belongs to the line, not to a symbol.
			healthDomain.MarkReceived(feed.now())

			follow, isCarried := followChannel.follows[liveKCandle.Symbol]
			if !isCarried {
				// Logged because a mismatched symbol name (case, suffix) otherwise looks exactly like a quiet market.
				log.Printf("live k candle follow: %s %s carries no %s, dropping its candle",
					feed.feedName, followChannel.channel.Key, liveKCandle.Symbol)

				continue
			}
			feed.report(follow, liveKCandle)

		case <-quietCheck.C:
			if healthDomain.HasGoneQuiet(feed.now()) {
				return
			}
		}
	}
}

// publishStalled tells every symbol on the channel that live updates stopped, skipping retired ones, which are owed their real reason instead.
func (followChannel *kCandleFollowChannel) publishStalled(
	retiredSymbols map[string]bool,
) {
	for symbol, follow := range followChannel.follows {
		if retiredSymbols[symbol] {
			continue
		}

		follow.publishStalled()
	}
}

// end stops the line and waits until nothing is publishing; whether its symbols are finished is left to the caller.
func (followChannel *kCandleFollowChannel) end() {
	followChannel.cancel()
	<-followChannel.finished
}
