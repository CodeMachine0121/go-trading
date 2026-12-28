package market

import (
	"time"

	"github.com/shopspring/decimal"
)

// MarketVo is which market a symbol belongs to, decided explicitly rather than guessed from the symbol's spelling; see
// MarketDomain.
type MarketVo string

const (
	// MarketCrypto is the original round-the-clock market and also what an absent or unknown market means.
	MarketCrypto MarketVo = "crypto"
	// MarketTaiwanStock closes, follows only a few symbols at once, and reports fewer volume figures.
	MarketTaiwanStock MarketVo = "taiwanStock"
)

// TradingSessionVo is a market's daily trading window in its own time zone (so daylight saving is handled); a nil
// Location means it never closes.
type TradingSessionVo struct {
	Location   *time.Location
	DailyStart time.Duration
	// DailyEnd is when the day's last K candle finishes.
	DailyEnd time.Duration
	// Weekdays empty means none, which only makes sense for a market that never closes.
	Weekdays []time.Weekday
}

// MarketRulesVo is everything that differs between markets; the follow ceiling is derived from the two plan numbers
// rather than stored, so it can never contradict them.
type MarketRulesVo struct {
	TradingSession TradingSessionVo
	// FollowsFixedRoster means the market follows every watched symbol from a roster instead of on demand; it is set
	// explicitly, not inferred from the ceiling.
	FollowsFixedRoster bool
	// SimultaneousChannelCeiling is how many live channels may be open at once; zero means no ceiling.
	SimultaneousChannelCeiling int
	// SymbolsPerLiveChannel is how many symbols one channel may carry; zero means one.
	SymbolsPerLiveChannel int
	// TradingDaysPerYear annualises risk-adjusted returns; zero means a round-the-clock market's 365.
	TradingDaysPerYear int
	// DailyPriceLimitRate is how far a price may move within one day, 0.1 being 10%; zero means the market sets no
	// limit.
	DailyPriceLimitRate decimal.Decimal
}
