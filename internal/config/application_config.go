package config

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/chartdrawing"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// ApplicationConfig is every setting of the server; one feature's own settings are grouped in a config of their own.
type ApplicationConfig struct {
	ServerPort             string
	CorsAllowedOrigins     []string
	KCandleQueryMaxResults int
	// KCandleSummaryInterval paces the round that summarizes watched symbols' recently finished days; zero or less
	// switches it off.
	KCandleSummaryInterval time.Duration
	IndicatorScriptTimeout time.Duration
	// IndicatorScriptMemoryLimitBytes applies per script compartment and must sit well below the
	// service's own memory, as several run concurrently.
	IndicatorScriptMemoryLimitBytes int64
	// IndicatorScriptMaxConcurrentCompartments times the memory limit must leave room for the service.
	IndicatorScriptMaxConcurrentCompartments int
	// IndicatorScriptInteractiveReservedCompartments guarantees interactive calculations can run even when bots and
	// background batches saturate their share.
	IndicatorScriptInteractiveReservedCompartments int
	// BacktestMaxCandleCount limits buckets per replay, separately from the single-query ceiling.
	BacktestMaxCandleCount int
	// BacktestTimeAllowance covers an on-demand replay someone waits on (trade journal comparison, assistant)
	// and sits below the common 100s reverse-proxy timeout so the replay reports a timeout itself.
	BacktestTimeAllowance         time.Duration
	BacktestDefaultWarmupBarCount int
	BacktestRun                   BacktestRunConfig
	SymbolScreening               SymbolScreeningConfig
	// ChartDrawingLimits caps one chart drawing board, its anchors and one assistant batch.
	ChartDrawingLimits    chartdrawing.ChartDrawingLimitsVo
	BackgroundJobsEnabled bool
	Replica               ReplicaConfig
	JobLeadership         JobLeadershipConfig
	PendingMessage        PendingMessageConfig
	Ingestion             IngestionConfig
	ContractIngestion     ContractIngestionConfig
	ContractOrderFlow     ContractOrderFlowConfig
	LiveFollow            LiveFollowConfig
	TaiwanStock           TaiwanStockConfig
	// MarketRules maps each market to its behaviour so nothing branches on market identity.
	MarketRules            map[market.MarketVo]market.MarketRulesVo
	Assistant              AssistantConfig
	Authentication         AuthenticationConfig
	AccountActivation      AccountActivationConfig
	SignInLockout          SignInLockoutConfig
	Secrets                SecretsConfig
	Telegram               TelegramConfig
	BinanceTrading         BinanceTradingConfig
	AutoOrder              AutoOrderConfig
	StrategyBot            StrategyBotConfig
	RequestLimit           RequestLimitConfig
	ConnectorAuthorization ConnectorAuthorizationConfig
	// FrontendBaseUrl is where links sent to people point, such as the journal link in a bot message.
	FrontendBaseUrl string
	Database        DatabaseConfig
}

// Load reads every setting; timing settings that contradict each other are corrected rather than trusted, since each
// mistake would fail silently.
func Load() ApplicationConfig {
	taiwanStock := newTaiwanStockConfig()
	telegram := newTelegramConfig()
	frontendBaseUrl := strings.TrimRight(stringWithDefault("FRONTEND_BASE_URL", "http://localhost:3000"), "/")
	// On unless switched off in so many words.
	backgroundJobsEnabled, unreadableSwitch := strconv.ParseBool(os.Getenv("BACKGROUND_JOBS_ENABLED"))

	return ApplicationConfig{
		ServerPort: stringWithDefault("SERVER_PORT", "8080"),
		CorsAllowedOrigins: commaSeparatedListWithDefault(
			"CORS_ALLOWED_ORIGINS", []string{"http://localhost:3000"}),
		KCandleQueryMaxResults: positiveIntWithDefault("KCANDLE_QUERY_MAX_RESULTS", 1000),
		KCandleSummaryInterval: jobIntervalWithDefault("KCANDLE_SUMMARY_INTERVAL_MINUTES", 5, time.Minute),
		IndicatorScriptTimeout: positiveDurationWithDefault("INDICATOR_SCRIPT_TIMEOUT_SECONDS", 40, time.Second),
		IndicatorScriptMemoryLimitBytes: int64(
			positiveIntWithDefault("INDICATOR_SCRIPT_MEMORY_LIMIT_MEGABYTES", 512)) << 20,
		// Six 512MB compartments fill 3GB of the production 4GB, leaving 1GB for the service.
		IndicatorScriptMaxConcurrentCompartments: positiveIntWithDefault(
			"INDICATOR_SCRIPT_MAX_CONCURRENT_COMPARTMENTS", 6),
		IndicatorScriptInteractiveReservedCompartments: intWithDefault(
			"INDICATOR_SCRIPT_INTERACTIVE_RESERVED_COMPARTMENTS", 0, 2),
		BacktestMaxCandleCount:        positiveIntWithDefault("BACKTEST_MAX_CANDLE_COUNT", 50000),
		BacktestTimeAllowance:         positiveDurationWithDefault("BACKTEST_TIME_ALLOWANCE_SECONDS", 90, time.Second),
		BacktestDefaultWarmupBarCount: positiveIntWithDefault("BACKTEST_DEFAULT_WARMUP_BAR_COUNT", 200),
		BacktestRun:                   newBacktestRunConfig(),
		ChartDrawingLimits: chartdrawing.ChartDrawingLimitsVo{
			BoardCapacity:          positiveIntWithDefault("CHART_DRAWING_BOARD_CAPACITY", 200),
			BoardAnchorCapacity:    positiveIntWithDefault("CHART_DRAWING_BOARD_ANCHOR_CAPACITY", 4000),
			AssistantBatchCapacity: positiveIntWithDefault("CHART_DRAWING_ASSISTANT_BATCH_CAPACITY", 20),
		},
		SymbolScreening:       newSymbolScreeningConfig(),
		BackgroundJobsEnabled: unreadableSwitch != nil || backgroundJobsEnabled,
		Replica:               newReplicaConfig(),
		JobLeadership:         newJobLeadershipConfig(),
		PendingMessage:        newPendingMessageConfig(telegram.RequestTimeout),
		TaiwanStock:           taiwanStock,
		MarketRules: map[market.MarketVo]market.MarketRulesVo{
			// The zero value is a market that never closes and has no cap.
			market.MarketCrypto:      {},
			market.MarketTaiwanStock: taiwanStock.marketRules(),
		},
		Ingestion:              newIngestionConfig(),
		ContractIngestion:      newContractIngestionConfig(),
		ContractOrderFlow:      newContractOrderFlowConfig(),
		LiveFollow:             newLiveFollowConfig(),
		Assistant:              newAssistantConfig(),
		ConnectorAuthorization: newConnectorAuthorizationConfig(frontendBaseUrl),
		FrontendBaseUrl:        frontendBaseUrl,
		Authentication:         newAuthenticationConfig(),
		AccountActivation:      newAccountActivationConfig(),
		SignInLockout:          newSignInLockoutConfig(),
		Secrets:                newSecretsConfig(),
		Telegram:               telegram,
		BinanceTrading:         newBinanceTradingConfig(),
		AutoOrder:              newAutoOrderConfig(),
		StrategyBot:            newStrategyBotConfig(),
		RequestLimit:           newRequestLimitConfig(),
		Database:               newDatabaseConfig(),
	}
}
