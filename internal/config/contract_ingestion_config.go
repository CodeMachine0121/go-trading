package config

import (
	"os"
	"time"
)

// ContractIngestionConfig mirrors the spot settings without sharing any: the venues budget requests
// separately and each contract candle costs two requests.
type ContractIngestionConfig struct {
	RoundCandleCount              int
	BackfillLookback              time.Duration
	HistorySyncMaxLookbackDays    int
	HistorySyncMaxConcurrentSyncs int
	// BaseUrl serves traded figures; the other three serve mark, index and premium index prices,
	// all combined into one contract candle.
	BaseUrl         string
	MarkPriceUrl    string
	IndexPriceUrl   string
	PremiumIndexUrl string
	// SymbolCatalogUrl returns the venue's whole catalogue regardless of the query.
	SymbolCatalogUrl string
	// FundingInfoUrl lists contracts whose funding rate settles on a non-default interval.
	FundingInfoUrl string
	// SymbolCatalogueCacheTTL caches exchangeInfo and fundingInfo in memory; zero or less disables caching.
	SymbolCatalogueCacheTTL time.Duration
	// FundingRateUrl shares the candle request allowance.
	FundingRateUrl    string
	RequestTimeout    time.Duration
	RequestsPerMinute int
	// StatisticsBaseUrl is rate-limited by the venue separately from everything else, hence its own
	// allowance.
	StatisticsBaseUrl           string
	StatisticsRequestsPerMinute int
	// PositionStatisticArchiveBaseUrl is a different host holding years of daily files, where the
	// live endpoints keep only thirty days.
	PositionStatisticArchiveBaseUrl           string
	PositionStatisticArchiveRequestsPerMinute int
	// Zero disables the respective round.
	FundingRateIngestionInterval        time.Duration
	PositionStatisticIngestionInterval  time.Duration
	TradingSpecificationRefreshInterval time.Duration
	// AccountApiKey and AccountApiSecret are read-only credentials needed only for the maintenance
	// margin ladder; they have no default, and when empty the ladder is skipped.
	AccountApiKey                        string
	AccountApiSecret                     string
	MaintenanceMarginTierUrl             string
	MaintenanceMarginTierRefreshInterval time.Duration
}

func newContractIngestionConfig() ContractIngestionConfig {
	return ContractIngestionConfig{
		RoundCandleCount: positiveIntWithDefault(
			"CONTRACT_KCANDLE_INGESTION_ROUND_CANDLE_COUNT", 25),
		BackfillLookback: positiveDurationWithDefault("CONTRACT_KCANDLE_INGESTION_BACKFILL_LOOKBACK_HOURS", 24, time.Hour),
		HistorySyncMaxLookbackDays: positiveIntWithDefault(
			"CONTRACT_KCANDLE_HISTORY_SYNC_MAX_LOOKBACK_DAYS", 3650),
		HistorySyncMaxConcurrentSyncs: positiveIntWithDefault(
			"CONTRACT_KCANDLE_HISTORY_SYNC_MAX_CONCURRENT_SYNCS", 2),
		BaseUrl: stringWithDefault(
			"CONTRACT_MARKET_DATA_BASE_URL", "https://fapi.binance.com/fapi/v1/klines"),
		MarkPriceUrl: stringWithDefault(
			"CONTRACT_MARKET_DATA_MARK_PRICE_URL",
			"https://fapi.binance.com/fapi/v1/markPriceKlines"),
		IndexPriceUrl: stringWithDefault(
			"CONTRACT_MARKET_DATA_INDEX_PRICE_URL",
			"https://fapi.binance.com/fapi/v1/indexPriceKlines"),
		PremiumIndexUrl: stringWithDefault(
			"CONTRACT_MARKET_DATA_PREMIUM_INDEX_URL",
			"https://fapi.binance.com/fapi/v1/premiumIndexKlines"),
		SymbolCatalogUrl: stringWithDefault(
			"CONTRACT_MARKET_DATA_SYMBOL_CATALOG_URL",
			"https://fapi.binance.com/fapi/v1/exchangeInfo"),
		FundingInfoUrl: stringWithDefault(
			"CONTRACT_MARKET_DATA_FUNDING_INFO_URL",
			"https://fapi.binance.com/fapi/v1/fundingInfo"),
		SymbolCatalogueCacheTTL: jobIntervalWithDefault(
			"CONTRACT_SYMBOL_CATALOGUE_CACHE_TTL_SECONDS", 300, time.Second),
		FundingRateUrl: stringWithDefault(
			"CONTRACT_MARKET_DATA_FUNDING_RATE_URL",
			"https://fapi.binance.com/fapi/v1/fundingRate"),
		StatisticsBaseUrl: stringWithDefault(
			"CONTRACT_MARKET_DATA_STATISTICS_BASE_URL",
			"https://fapi.binance.com/futures/data"),
		// Slightly under the venue's 1000-per-5-minutes limit so a thirty-day catch-up and the
		// five-minute round never hit it together.
		StatisticsRequestsPerMinute: positiveIntWithDefault(
			"CONTRACT_MARKET_DATA_STATISTICS_REQUESTS_PER_MINUTE", 180),
		PositionStatisticArchiveBaseUrl: stringWithDefault(
			"CONTRACT_MARKET_DATA_POSITION_STATISTIC_ARCHIVE_BASE_URL",
			"https://data.binance.vision/data/futures/um/daily/metrics"),
		// The archive host publishes no limit; two per second is already far faster than candle
		// syncs.
		PositionStatisticArchiveRequestsPerMinute: positiveIntWithDefault(
			"CONTRACT_MARKET_DATA_POSITION_STATISTIC_ARCHIVE_REQUESTS_PER_MINUTE", 120),
		FundingRateIngestionInterval: jobIntervalWithDefault(
			"CONTRACT_FUNDING_RATE_INGESTION_INTERVAL_MINUTES", 60, time.Minute),
		PositionStatisticIngestionInterval: jobIntervalWithDefault(
			"CONTRACT_POSITION_STATISTIC_INGESTION_INTERVAL_MINUTES", 5, time.Minute),
		TradingSpecificationRefreshInterval: jobIntervalWithDefault(
			"CONTRACT_TRADING_SPECIFICATION_REFRESH_INTERVAL_HOURS", 24, time.Hour),
		AccountApiKey:    os.Getenv("CONTRACT_ACCOUNT_API_KEY"),
		AccountApiSecret: os.Getenv("CONTRACT_ACCOUNT_API_SECRET"),
		MaintenanceMarginTierUrl: stringWithDefault(
			"CONTRACT_MARKET_DATA_MAINTENANCE_MARGIN_TIER_URL",
			"https://fapi.binance.com/fapi/v1/leverageBracket"),
		MaintenanceMarginTierRefreshInterval: jobIntervalWithDefault(
			"CONTRACT_MAINTENANCE_MARGIN_TIER_REFRESH_INTERVAL_HOURS", 24, time.Hour),
		RequestTimeout: positiveDurationWithDefault("CONTRACT_MARKET_DATA_REQUEST_TIMEOUT_SECONDS", 10, time.Second),
		// Half the spot allowance because each contract candle costs two requests.
		RequestsPerMinute: positiveIntWithDefault(
			"CONTRACT_MARKET_DATA_REQUESTS_PER_MINUTE", 300),
	}
}

// HasAccountCredentials gates fetching the maintenance margin ladder.
func (contractIngestionConfig ContractIngestionConfig) HasAccountCredentials() bool {
	return contractIngestionConfig.AccountApiKey != "" && contractIngestionConfig.AccountApiSecret != ""
}
