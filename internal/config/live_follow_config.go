package config

import "time"

// LiveFollowConfig sets how live candles are followed and passed on between replicas.
type LiveFollowConfig struct {
	UpdateIntervalCeiling time.Duration
	QuietTimeout          time.Duration
	// RelayInterval is how often a replica off duty reads the live candles the replica on duty passed on.
	RelayInterval       time.Duration
	MaximumRetryDelay   time.Duration
	MarketDataStreamUrl string
	// ContractMarketDataStreamUrl is the only contract-specific live setting; the timing rules are
	// market-independent.
	ContractMarketDataStreamUrl string
}

func newLiveFollowConfig() LiveFollowConfig {
	return LiveFollowConfig{
		RelayInterval:         positiveDurationWithDefault("LIVE_FOLLOW_RELAY_INTERVAL_SECONDS", 2, time.Second),
		UpdateIntervalCeiling: positiveDurationWithDefault("LIVE_UPDATE_INTERVAL_CEILING_SECONDS", 10, time.Second),
		QuietTimeout:          positiveDurationWithDefault("LIVE_FEED_QUIET_TIMEOUT_SECONDS", 30, time.Second),
		MaximumRetryDelay:     positiveDurationWithDefault("LIVE_FEED_MAX_RETRY_DELAY_SECONDS", 30, time.Second),
		MarketDataStreamUrl: stringWithDefault(
			"MARKET_DATA_STREAM_URL", "wss://stream.binance.com:9443/ws"),
		ContractMarketDataStreamUrl: stringWithDefault(
			"CONTRACT_MARKET_DATA_STREAM_URL", "wss://fstream.binance.com/market/ws"),
	}
}
