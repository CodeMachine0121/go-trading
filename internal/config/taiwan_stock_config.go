package config

import (
	"time"

	// Embedded zone database, since scratch containers have none and "Asia/Taipei" would silently
	// fail to load.
	_ "time/tzdata"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

type TaiwanStockConfig struct {
	ApiKey               string
	IntradayCandlesUrl   string
	HistoricalCandlesUrl string
	TickerUrl            string
	// LiveCandleInterval shares RequestsPerMinute with history fetches, and since one request
	// covers one symbol the proxy uses whichever of the two is slower.
	LiveCandleInterval time.Duration
	// TimeZone is the zone the session hours are stated in, which matters under daylight saving.
	TimeZone *time.Location
	// SessionStart and SessionEnd are offsets into the local day.
	SessionStart time.Duration
	SessionEnd   time.Duration
	// SymbolsPerLiveChannel is symbols per request round, not a subscription limit; each symbol is
	// queried under both boards, so requests carry twice this many entries.
	SymbolsPerLiveChannel int
	RequestTimeout        time.Duration
	// RequestsPerMinute matters because this source answers one local day per request, so
	// multi-year syncs take thousands of requests.
	RequestsPerMinute int
}

// taiwanStockTimeZone is used whenever the written zone is one nobody has heard of.
const taiwanStockTimeZone = "Asia/Taipei"

// newTaiwanStockConfig never leaves the time zone nil, because a nil zone means the market never closes and a typo would
// silently make it so.
func newTaiwanStockConfig() TaiwanStockConfig {
	timeZone, loadError := time.LoadLocation(stringWithDefault("TAIWAN_STOCK_TIME_ZONE", taiwanStockTimeZone))
	if loadError != nil {
		timeZone, loadError = time.LoadLocation(taiwanStockTimeZone)
	}
	if loadError != nil {
		timeZone = time.UTC
	}

	return TaiwanStockConfig{
		ApiKey: stringWithDefault("TAIWAN_STOCK_API_KEY", ""),
		IntradayCandlesUrl: stringWithDefault("TAIWAN_STOCK_INTRADAY_CANDLES_URL",
			"https://api.fugle.tw/marketdata/v1.0/stock/intraday/candles"),
		HistoricalCandlesUrl: stringWithDefault("TAIWAN_STOCK_HISTORICAL_CANDLES_URL",
			"https://api.fugle.tw/marketdata/v1.0/stock/historical/candles"),
		TickerUrl: stringWithDefault("TAIWAN_STOCK_TICKER_URL",
			"https://api.fugle.tw/marketdata/v1.0/stock/intraday/ticker"),
		LiveCandleInterval: positiveDurationWithDefault("TAIWAN_STOCK_LIVE_CANDLE_INTERVAL_SECONDS", 5, time.Second),
		TimeZone:           timeZone,
		SessionStart:       timeOfDayWithDefault("TAIWAN_STOCK_SESSION_START", 9*time.Hour),
		SessionEnd:         timeOfDayWithDefault("TAIWAN_STOCK_SESSION_END", 13*time.Hour+30*time.Minute),
		SymbolsPerLiveChannel: positiveIntWithDefault(
			"TAIWAN_STOCK_SYMBOLS_PER_LIVE_CHANNEL", 25),
		RequestTimeout:    positiveDurationWithDefault("TAIWAN_STOCK_REQUEST_TIMEOUT_SECONDS", 10, time.Second),
		RequestsPerMinute: positiveIntWithDefault("TAIWAN_STOCK_REQUESTS_PER_MINUTE", 55),
	}
}

// marketRules are the trading hours and limits of the Taiwan stock market.
func (taiwanStockConfig TaiwanStockConfig) marketRules() market.MarketRulesVo {
	return market.MarketRulesVo{
		TradingSession: market.TradingSessionVo{
			Location:   taiwanStockConfig.TimeZone,
			DailyStart: taiwanStockConfig.SessionStart,
			DailyEnd:   taiwanStockConfig.SessionEnd,
			// Weekends are fixed; exchange holidays are inferred from the venue's own answers.
			Weekdays: []time.Weekday{
				time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday,
			},
		},
		// Taiwan follows a fixed roster of watched stocks regardless of viewers; the
		// per-channel cap stays zero (uncapped) because the exchange sells no subscriptions.
		FollowsFixedRoster:    true,
		SymbolsPerLiveChannel: taiwanStockConfig.SymbolsPerLiveChannel,
		TradingDaysPerYear:    252,
		// The exchange refuses any order more than 10% away from the previous close.
		DailyPriceLimitRate: decimal.RequireFromString("0.1"),
	}
}
