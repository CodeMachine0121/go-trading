package config

import "time"

// SymbolScreeningConfig bounds a screening and says how long its runs and market data are kept.
type SymbolScreeningConfig struct {
	MaximumCandidatesPerRun int
	TimeAllowance           time.Duration
	// PollInterval is how often the duty replica looks for a queued screening.
	PollInterval        time.Duration
	RunRetention        time.Duration
	MarketDataRetention time.Duration
}

func newSymbolScreeningConfig() SymbolScreeningConfig {
	return SymbolScreeningConfig{
		MaximumCandidatesPerRun: positiveIntWithDefault("SYMBOL_SCREENING_MAX_CANDIDATES_PER_RUN", 20),
		TimeAllowance:           positiveDurationWithDefault("SYMBOL_SCREENING_RUN_TIME_ALLOWANCE_MINUTES", 120, time.Minute),
		PollInterval:            positiveDurationWithDefault("SYMBOL_SCREENING_RUN_POLL_INTERVAL_SECONDS", 5, time.Second),
		RunRetention:            positiveDurationWithDefault("SYMBOL_SCREENING_RUN_RETENTION_DAYS", 90, 24*time.Hour),
		MarketDataRetention:     positiveDurationWithDefault("SYMBOL_SCREENING_MARKET_DATA_RETENTION_DAYS", 30, 24*time.Hour),
	}
}
