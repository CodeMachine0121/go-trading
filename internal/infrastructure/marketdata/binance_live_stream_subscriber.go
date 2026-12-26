package marketdata

import (
	"context"
	"sync"

	"github.com/CodeMachine0121/go-trading/internal/livefollow"
)

// binanceLiveStreamSubscriber is one follow on a shared connection: it owns the follow's channel and closes it exactly once.
type binanceLiveStreamSubscriber struct {
	followContext context.Context
	liveKCandles  chan livefollow.LiveKCandleVo

	// mutex is held across a send so end can never close the channel under it.
	mutex   sync.Mutex
	isEnded bool
}

// deliver drops a forming candle when the follow is behind, since the next tick supersedes it, but waits to hand over a closed one until the follow or the connection ends.
func (subscriber *binanceLiveStreamSubscriber) deliver(
	liveKCandle livefollow.LiveKCandleVo, connectionEnded <-chan struct{},
) {
	subscriber.mutex.Lock()
	defer subscriber.mutex.Unlock()

	if subscriber.isEnded {
		return
	}

	if !liveKCandle.Closed {
		select {
		case subscriber.liveKCandles <- liveKCandle:
		default:
		}

		return
	}

	select {
	case subscriber.liveKCandles <- liveKCandle:
	case <-subscriber.followContext.Done():
	case <-connectionEnded:
	}
}

// end closes the follow's channel, telling the domain the feed ended; later calls do nothing.
func (subscriber *binanceLiveStreamSubscriber) end() {
	subscriber.mutex.Lock()
	defer subscriber.mutex.Unlock()

	if subscriber.isEnded {
		return
	}
	subscriber.isEnded = true
	close(subscriber.liveKCandles)
}
