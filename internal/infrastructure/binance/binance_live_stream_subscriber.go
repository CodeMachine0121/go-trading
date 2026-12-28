package binance

import (
	"context"
	"sync"

	"github.com/CodeMachine0121/go-trading/internal/livefollow"
)

// binanceLiveStreamSubscriber is one follow on a shared connection: it owns the follow's channel and closes it exactly
// once.
type binanceLiveStreamSubscriber struct {
	followContext context.Context
	liveKCandles  chan livefollow.LiveKCandleVo

	// mutex is held across a send so end can never close the channel under it.
	mutex   sync.Mutex
	isEnded bool
}

// deliver drops a forming candle when the follow is behind, since the next tick supersedes it, but waits to hand over a
// closed one until the follow or the connection ends.
func (b *binanceLiveStreamSubscriber) deliver(
	liveKCandle livefollow.LiveKCandleVo, connectionEnded <-chan struct{},
) {
	b.mutex.Lock()
	defer b.mutex.Unlock()

	if b.isEnded {
		return
	}

	if !liveKCandle.Closed {
		select {
		case b.liveKCandles <- liveKCandle:
		default:
		}

		return
	}

	select {
	case b.liveKCandles <- liveKCandle:
	case <-b.followContext.Done():
	case <-connectionEnded:
	}
}

// end closes the follow's channel, telling the domain the feed ended; later calls do nothing.
func (b *binanceLiveStreamSubscriber) end() {
	b.mutex.Lock()
	defer b.mutex.Unlock()

	if b.isEnded {
		return
	}
	b.isEnded = true
	close(b.liveKCandles)
}
