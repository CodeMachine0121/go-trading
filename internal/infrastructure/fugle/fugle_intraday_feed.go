package fugle

import (
	"context"
	"log"
	"math"
	"net/url"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/livefollow"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// fuglePollPace is how often a feed may ask.
type fuglePollPace struct {
	// interval is the requested cadence; the actual one comes from intervalFor.
	interval time.Duration
	// requestsPerMinute is the venue's allowance, shared with everything else calling it.
	requestsPerMinute int
	// quietTimeout is held only to say out loud when rounds could not beat it.
	quietTimeout time.Duration
}

// intervalFor slows the poll to what the allowance can sustain for this many symbols, so the slowdown is explicit rather than silently stretched rounds.
func (f fuglePollPace) intervalFor(symbolCount int) time.Duration {
	if symbolCount <= 0 || f.requestsPerMinute <= 0 {
		return f.interval
	}

	affordable := time.Duration(math.Ceil(
		float64(symbolCount) / float64(f.requestsPerMinute) * float64(time.Minute)))
	pollInterval := max(f.interval, affordable)

	// Logged because a watchlist too large for the allowance otherwise looks like a quiet market that keeps reconnecting.
	if f.quietTimeout > 0 && pollInterval >= f.quietTimeout {
		log.Printf(
			"live market data: %d symbols need a round every %s, which is longer than "+
				"the %s a caller waits before giving a feed up for dead — follow fewer "+
				"symbols or raise the venue allowance",
			symbolCount, pollInterval, f.quietTimeout)
	}

	return pollInterval
}

// fugleLatestMinutes is each symbol's latest minute so far; once a later minute appears, the earlier one is complete as stated by the venue.
type fugleLatestMinutes map[string]time.Time

// advance moves on to this round and returns what it has to tell: any just-finished minute before the forming one, so charts never go backwards.
func (f fugleLatestMinutes) advance(
	round map[string][]livefollow.LiveKCandleVo,
) []livefollow.LiveKCandleVo {
	news := make([]livefollow.LiveKCandleVo, 0, len(round))
	for symbol, reportedKCandles := range round {
		if len(reportedKCandles) == 0 {
			continue
		}

		formingKCandle := reportedKCandles[len(reportedKCandles)-1]
		previousLatest, hasFollowed := f[symbol]
		f[symbol] = formingKCandle.OpenTime

		// A rollover answered with only the new minute has no finished minute to emit; the scheduled round stores it.
		if hasFollowed && formingKCandle.OpenTime.After(previousLatest) && len(reportedKCandles) >= 2 {
			finishedKCandle := reportedKCandles[len(reportedKCandles)-2]
			finishedKCandle.Closed = true
			news = append(news, finishedKCandle)
		}
		news = append(news, formingKCandle)
	}

	return news
}

// fugleIntradayFeed is one follow under way: it asks round after round and hands on what is new.
type fugleIntradayFeed struct {
	source        fugleCandleSource
	candlesUrl    string
	channel       tradingsymbol.LiveFollowChannelVo
	latestMinutes fugleLatestMinutes
	liveKCandles  chan livefollow.LiveKCandleVo
}

// askRound requests every symbol and fails the whole round if any fails, so a symbol cannot silently stop updating.
func (f *fugleIntradayFeed) askRound(
	executionContext context.Context,
) (map[string][]livefollow.LiveKCandleVo, error) {
	round := make(map[string][]livefollow.LiveKCandleVo, len(f.channel.Symbols))
	for _, symbol := range f.channel.Symbols {
		reportedCandles, readError := f.source.readCandles(
			executionContext, f.candlesUrl, url.Values{"timeframe": {fugleTimeframe}}, symbol)
		if readError != nil {
			return nil, readError
		}

		reportedKCandles := make([]livefollow.LiveKCandleVo, 0, len(reportedCandles))
		for _, reportedCandle := range reportedCandles {
			liveKCandle, convertError := reportedCandle.toLiveKCandleVo(symbol)
			if convertError != nil {
				return nil, convertError
			}
			reportedKCandles = append(reportedKCandles, liveKCandle)
		}
		round[symbol] = reportedKCandles
	}

	return round, nil
}

// poll closes the channel on any exit.
func (f *fugleIntradayFeed) poll(
	executionContext context.Context, pollInterval time.Duration, firstRound map[string][]livefollow.LiveKCandleVo,
) {
	defer close(f.liveKCandles)

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	round := firstRound
	for {
		for _, liveKCandle := range f.latestMinutes.advance(round) {
			select {
			case f.liveKCandles <- liveKCandle:
			case <-executionContext.Done():
				return
			}
		}

		select {
		case <-executionContext.Done():
			return
		case <-ticker.C:
		}

		polledRound, askError := f.askRound(executionContext)
		if askError != nil {
			// Do not log an intentional shutdown.
			if executionContext.Err() == nil {
				log.Printf("live market data: the feed for %s ended: %v", f.channel.Key, askError)
			}

			return
		}

		round = polledRound
	}
}
