package fugle

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/venuehttp"
	"github.com/CodeMachine0121/go-trading/internal/livefollow"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// fugleLiveKCandleBufferSize lets the polling run ahead of a busy consumer without an unbounded backlog.
const fugleLiveKCandleBufferSize = 16

// FugleIntradayLiveMarketDataProxy follows Taiwan stocks by polling the history venue's intraday candles, which are complete and consistent with stored history (the public quote feed proved laggy and inconsistent); one request per symbol means followable symbols are bounded by the rate allowance, and it never retries.
type FugleIntradayLiveMarketDataProxy struct {
	candlesUrl string
	source     fugleCandleSource
	pace       fuglePollPace
}

func NewFugleIntradayLiveMarketDataProxy(
	candlesUrl string,
	apiKey string,
	pollInterval time.Duration,
	requestsPerMinute int,
	quietTimeout time.Duration,
	requestTimeout time.Duration,
	pacer venuehttp.RequestPacer,
) *FugleIntradayLiveMarketDataProxy {
	return &FugleIntradayLiveMarketDataProxy{
		candlesUrl: candlesUrl,
		source:     fugleCandleSource{apiKey: apiKey, httpClient: venuehttp.NewHttpClient(requestTimeout), pacer: pacer},
		pace: fuglePollPace{
			interval: pollInterval, requestsPerMinute: requestsPerMinute, quietTimeout: quietTimeout,
		},
	}
}

// FollowKCandles polls until the feed ends, the context is done, or the venue stops answering, then closes the channel; the first round is fetched before returning.
func (fugleIntradayLiveMarketDataProxy *FugleIntradayLiveMarketDataProxy) FollowKCandles(
	executionContext context.Context, channel tradingsymbol.LiveFollowChannelVo,
) (<-chan livefollow.LiveKCandleVo, error) {
	pollInterval := fugleIntradayLiveMarketDataProxy.pace.intervalFor(len(channel.Symbols))

	feed := &fugleIntradayFeed{
		source:        fugleIntradayLiveMarketDataProxy.source,
		candlesUrl:    fugleIntradayLiveMarketDataProxy.candlesUrl,
		channel:       channel,
		latestMinutes: make(fugleLatestMinutes, len(channel.Symbols)),
		liveKCandles:  make(chan livefollow.LiveKCandleVo, fugleLiveKCandleBufferSize),
	}
	firstRound, askError := feed.askRound(executionContext)
	if askError != nil {
		return nil, askError
	}
	go feed.poll(executionContext, pollInterval, firstRound)

	return feed.liveKCandles, nil
}
