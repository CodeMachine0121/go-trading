package config

import "time"

// IngestionConfig has no round interval because it is fixed at one K candle's length; disable
// ingestion via BackgroundJobsEnabled or an empty watchlist.
type IngestionConfig struct {
	Symbols          []string
	RoundCandleCount int
	BackfillLookback time.Duration
	// HistorySyncMaxLookbackDays is only a typo guard (ten years exceeds any source's history),
	// since syncs now stream chunk by chunk.
	HistorySyncMaxLookbackDays int
	// HistorySyncMaxConcurrentSyncs is the real cost limit: running syncs share the venue allowance.
	HistorySyncMaxConcurrentSyncs int
	MarketDataBaseUrl             string
	SymbolCatalogUrl              string
	MarketDataRequestTimeout      time.Duration
	// MarketDataRequestsPerMinute is configurable because it is the venue's allowance, which can
	// change.
	MarketDataRequestsPerMinute int
}

func newIngestionConfig() IngestionConfig {
	return IngestionConfig{
		RoundCandleCount: positiveIntWithDefault("KCANDLE_INGESTION_ROUND_CANDLE_COUNT", 25),
		BackfillLookback: positiveDurationWithDefault("KCANDLE_INGESTION_BACKFILL_LOOKBACK_HOURS", 24, time.Hour),
		HistorySyncMaxLookbackDays: positiveIntWithDefault(
			"KCANDLE_HISTORY_SYNC_MAX_LOOKBACK_DAYS", 3650),
		HistorySyncMaxConcurrentSyncs: positiveIntWithDefault(
			"KCANDLE_HISTORY_SYNC_MAX_CONCURRENT_SYNCS", 2),
		MarketDataBaseUrl: stringWithDefault(
			"MARKET_DATA_BASE_URL", "https://api.binance.com/api/v3/klines"),
		SymbolCatalogUrl: stringWithDefault(
			"MARKET_DATA_SYMBOL_CATALOG_URL", "https://api.binance.com/api/v3/exchangeInfo"),
		MarketDataRequestTimeout: positiveDurationWithDefault("MARKET_DATA_REQUEST_TIMEOUT_SECONDS", 10, time.Second),
		// Deliberately below the venue's limit, since the allowance is shared with other
		// requests and throttling costs more than slowness.
		MarketDataRequestsPerMinute: positiveIntWithDefault(
			"MARKET_DATA_REQUESTS_PER_MINUTE", 600),
	}
}
