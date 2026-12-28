package config

import "time"

// ContractOrderFlowConfig is where contract trades are read from for footprints, and how much of them is kept in
// memory; nothing is stored.
type ContractOrderFlowConfig struct {
	ArchiveBaseUrl string
	LiveTradesUrl  string
	// ArchiveTimeout covers a whole day's download, which runs to a hundred megabytes for busy symbols.
	ArchiveTimeout time.Duration
	// LiveRequestsPerMinute is its own allowance so gathering footprints never starves candle ingestion.
	LiveRequestsPerMinute      int
	MemoryBytes                int64
	ConcurrentArchiveDownloads int
	// BotPreparationAllowance is how long a bot round may spend gathering before it skips.
	BotPreparationAllowance time.Duration
}

func newContractOrderFlowConfig() ContractOrderFlowConfig {
	return ContractOrderFlowConfig{
		ArchiveBaseUrl: stringWithDefault(
			"CONTRACT_ORDER_FLOW_ARCHIVE_BASE_URL",
			"https://data.binance.vision/data/futures/um/daily/aggTrades"),
		LiveTradesUrl: stringWithDefault(
			"CONTRACT_ORDER_FLOW_TRADES_URL", "https://fapi.binance.com/fapi/v1/aggTrades"),
		ArchiveTimeout: positiveDurationWithDefault("CONTRACT_ORDER_FLOW_ARCHIVE_TIMEOUT_SECONDS", 180, time.Second),
		// Each page weighs twenty against the venue's 2400-per-minute allowance, so forty leaves most of it to candles.
		LiveRequestsPerMinute: positiveIntWithDefault("CONTRACT_ORDER_FLOW_REQUESTS_PER_MINUTE", 40),
		MemoryBytes: int64(positiveIntWithDefault(
			"CONTRACT_ORDER_FLOW_MEMORY_MEGABYTES", 256)) << 20,
		ConcurrentArchiveDownloads: positiveIntWithDefault(
			"CONTRACT_ORDER_FLOW_CONCURRENT_ARCHIVE_DOWNLOADS", 2),
		BotPreparationAllowance: positiveDurationWithDefault("CONTRACT_ORDER_FLOW_BOT_PREPARATION_SECONDS", 40, time.Second),
	}
}
