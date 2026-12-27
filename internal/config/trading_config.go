package config

import "time"

// autoOrderRequestsPerExecution is the most venue requests one order makes: a lookup, the account mode, two cancels, the position, the close, a lookup, margin and leverage, the open, and two lookups and two placements to protect it.
const autoOrderRequestsPerExecution = 14

// BinanceTradingConfig is where a person's own Binance trading key is checked; RequestTimeout is the wait ceiling before a save counts as timed out.
type BinanceTradingConfig struct {
	ApiBaseUrl     string
	RequestTimeout time.Duration
}

func newBinanceTradingConfig() BinanceTradingConfig {
	return BinanceTradingConfig{
		ApiBaseUrl:     stringWithDefault("BINANCE_TRADING_API_BASE_URL", "https://api.binance.com"),
		RequestTimeout: positiveDurationWithDefault("BINANCE_TRADING_KEY_REQUEST_TIMEOUT_SECONDS", 10, time.Second),
	}
}

// AutoOrderConfig tunes how auto orders are carried out on the contract venue; ExecutionTimeout must outlast every request one order may make, or a slow order is resumed by another replica while still in flight.
// It should also stay well inside the two-minute send deadline: an order left by a dying replica is only resumed once its claim runs out, and by then an unsent order may already be too late to send.
type AutoOrderConfig struct {
	ContractApiBaseUrl      string
	RequestTimeout          time.Duration
	DispatchInterval        time.Duration
	ExecutionTimeout        time.Duration
	MaxConcurrentExecutions int
}

func newAutoOrderConfig() AutoOrderConfig {
	return AutoOrderConfig{
		ContractApiBaseUrl:      stringWithDefault("AUTO_ORDER_CONTRACT_API_BASE_URL", "https://fapi.binance.com"),
		RequestTimeout:          positiveDurationWithDefault("AUTO_ORDER_REQUEST_TIMEOUT_SECONDS", 5, time.Second),
		DispatchInterval:        positiveDurationWithDefault("AUTO_ORDER_DISPATCH_INTERVAL_SECONDS", 5, time.Second),
		ExecutionTimeout:        positiveDurationWithDefault("AUTO_ORDER_EXECUTION_TIMEOUT_SECONDS", 70, time.Second),
		MaxConcurrentExecutions: positiveIntWithDefault("AUTO_ORDER_MAX_CONCURRENT_EXECUTIONS", 8),
	}.outlasting()
}

// StrategyBotConfig holds deployment tuning; limits that define bot semantics live in the domain.
type StrategyBotConfig struct {
	// ScanInterval matches the shortest bot trigger interval.
	ScanInterval time.Duration
	// MaxConcurrentRounds caps both how many due bots one scan loads and how many run in parallel.
	MaxConcurrentRounds int
	RoundTimeout        time.Duration
}

func newStrategyBotConfig() StrategyBotConfig {
	return StrategyBotConfig{
		ScanInterval:        positiveDurationWithDefault("STRATEGY_BOT_SCAN_INTERVAL_SECONDS", 60, time.Second),
		MaxConcurrentRounds: positiveIntWithDefault("STRATEGY_BOT_MAX_CONCURRENT_ROUNDS", 4),
		RoundTimeout:        positiveDurationWithDefault("STRATEGY_BOT_ROUND_TIMEOUT_SECONDS", 120, time.Second),
	}
}

// outlasting keeps an order's claim longer than all the requests it may make.
func (autoOrderConfig AutoOrderConfig) outlasting() AutoOrderConfig {
	if floor := autoOrderRequestsPerExecution * autoOrderConfig.RequestTimeout; autoOrderConfig.ExecutionTimeout < floor {
		autoOrderConfig.ExecutionTimeout = floor
	}

	return autoOrderConfig
}
