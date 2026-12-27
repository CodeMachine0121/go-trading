package livefollow

import (
	"context"
	"log"
	"time"
)

// kCandleFollowFeed keeps one live line followed against a source, reconnecting with growing back-off; it is market-agnostic, so spot and contract follows share it and decide via report what a candle amounts to.
type kCandleFollowFeed struct {
	// feedName tells spot, relayed and contract lines apart in logs, since their channel keys can be identical.
	feedName            string
	liveMarketDataProxy ILiveMarketDataProxy
	now                 func() time.Time
	quietTimeout        time.Duration
	maximumRetryDelay   time.Duration
	report              func(*kCandleFollowSymbol, LiveKCandleVo)
}

func newKCandleFollowFeed(
	feedName string,
	liveMarketDataProxy ILiveMarketDataProxy,
	now func() time.Time,
	quietTimeout time.Duration,
	maximumRetryDelay time.Duration,
	report func(*kCandleFollowSymbol, LiveKCandleVo),
) *kCandleFollowFeed {
	return &kCandleFollowFeed{
		feedName:            feedName,
		liveMarketDataProxy: liveMarketDataProxy,
		now:                 now,
		quietTimeout:        quietTimeout,
		maximumRetryDelay:   maximumRetryDelay,
		report:              report,
	}
}

// keep retries the line forever, telling viewers each time it stalls, until its context is ended on purpose.
func (kCandleFollowFeed *kCandleFollowFeed) keep(
	executionContext context.Context, openChannel *kCandleFollowChannel,
) {
	defer close(openChannel.finished)

	healthDomain := NewLiveChannelHealthDomain(
		kCandleFollowFeed.quietTimeout,
		kCandleFollowFeed.maximumRetryDelay,
		kCandleFollowFeed.now(),
	)

	for {
		// A per-attempt context ensures an abandoned (e.g. silent) connection is really closed before the next dial, so there is never more than one line.
		attemptContext, abandonAttempt := context.WithCancel(executionContext)

		liveKCandles, followError := kCandleFollowFeed.liveMarketDataProxy.
			FollowKCandles(attemptContext, openChannel.channel)
		if followError == nil {
			healthDomain.MarkConnected(kCandleFollowFeed.now())
			openChannel.deliver(attemptContext, healthDomain, liveKCandles)
		} else {
			log.Printf("live k candle follow: %s %s could not be followed: %v",
				kCandleFollowFeed.feedName, openChannel.channel.Key, followError)
		}

		abandonAttempt()

		// A done context means the channel was ended on purpose; saying "stalled" would promise a recovery and overwrite the real reason.
		if executionContext.Err() != nil {
			return
		}

		openChannel.publishStalled(nil)

		// Logged because the gap is the only evidence the back-off is working against a source that accepts then drops connections.
		retryDelay := healthDomain.NextRetryDelay()
		log.Printf("live k candle follow: %s %s is not delivering; trying again in %s",
			kCandleFollowFeed.feedName, openChannel.channel.Key, retryDelay)

		select {
		case <-executionContext.Done():
			return
		case <-time.After(retryDelay):
		}
	}
}
