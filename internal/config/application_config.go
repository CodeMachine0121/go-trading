package config

import (
	"cmp"
	"crypto/rand"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	// Embedded zone database, since scratch containers have none and "Asia/Taipei" would silently
	// fail to load.
	_ "time/tzdata"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/chartdrawing"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

type DatabaseConfig struct {
	Host            string
	Port            string
	User            string
	Password        string
	Database        string
	SslMode         string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
}

// consistent caps idle connections at the open limit so the pool never tries to keep more idle connections than it may open.
func (databaseConfig DatabaseConfig) consistent() DatabaseConfig {
	if databaseConfig.MaxIdleConns > databaseConfig.MaxOpenConns {
		databaseConfig.MaxIdleConns = databaseConfig.MaxOpenConns
	}

	return databaseConfig
}

func (databaseConfig DatabaseConfig) DataSourceName() string {
	return fmt.Sprintf(
		"host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		databaseConfig.Host,
		databaseConfig.Port,
		databaseConfig.User,
		databaseConfig.Password,
		databaseConfig.Database,
		databaseConfig.SslMode,
	)
}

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

// ContractOrderFlowConfig is where contract trades are read from for footprints, and how much of them is kept in memory; nothing is stored.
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

// AssistantConfig ceilings reject zero or negatives and fall back to defaults, since a zero ceiling
// would make the assistant unusable.
type AssistantConfig struct {
	ApiKey string
	Model  string
	Effort string
	// BaseUrl empty means the provider's default; set it to route through a gateway or a test
	// stand-in.
	BaseUrl string
	// RecentMessageLimit bounds how many messages the assistant sees, keeping per-exchange cost
	// flat.
	RecentMessageLimit int
	// QueryLimit is high because one answer may iterate build-replay-adjust loops of about five
	// queries each.
	QueryLimit int
	// CandleLimit bounds per-query cost and is deliberately far below KCandleQueryMaxResults.
	CandleLimit int
	// DailyUsageAllowance is the hard daily cap that bounds the bill.
	DailyUsageAllowance int
	AnswerLengthLimit   int
	ResponseTimeout     time.Duration
}

// AuthenticationConfig's signing key has no default, because a shared default key would let anyone
// forge tokens; unset means sign-in is refused.
type AuthenticationConfig struct {
	AccessTokenSigningKey string
	// AccessTokenLifetime is short because access tokens cannot be revoked, so it bounds how long a
	// signed-out token keeps working.
	AccessTokenLifetime time.Duration
	// RefreshTokenLifetime restarts at every renewal.
	RefreshTokenLifetime time.Duration
	// UserCacheTtl bounds how long an activated user's identity stays remembered in memory; zero disables caching.
	UserCacheTtl time.Duration
}

// AccountActivationConfig has defaults because neither value is a secret.
type AccountActivationConfig struct {
	RequestMailbox string
	// SubjectPrefix is followed by the applicant's address so the inbox reads as a list of
	// applicants.
	SubjectPrefix string
}

// SignInLockoutConfig is configurable mainly so tests need not wait out a week-long lock.
type SignInLockoutConfig struct {
	FailureThreshold int
	LockoutDuration  time.Duration
}

// SecretsConfig's key has no default, because a shared default key would leave secrets effectively
// in the open; unset means no secret can be stored.
type SecretsConfig struct {
	// SealKey is 32 bytes base64-encoded; any other length counts as no key rather than being
	// padded or truncated.
	SealKey string
}

type TelegramConfig struct {
	ApiBaseUrl     string
	RequestTimeout time.Duration
}

// BinanceTradingConfig is where a person's own Binance trading key is checked; RequestTimeout is the wait ceiling before a save counts as timed out.
type BinanceTradingConfig struct {
	ApiBaseUrl     string
	RequestTimeout time.Duration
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

// autoOrderRequestsPerExecution is the most venue requests one order makes: a lookup, the account mode, two cancels, the position, the close, a lookup, margin and leverage, the open, and two lookups and two placements to protect it.
const autoOrderRequestsPerExecution = 14

// outlasting keeps an order's claim longer than all the requests it may make.
func (autoOrderConfig AutoOrderConfig) outlasting() AutoOrderConfig {
	if floor := autoOrderRequestsPerExecution * autoOrderConfig.RequestTimeout; autoOrderConfig.ExecutionTimeout < floor {
		autoOrderConfig.ExecutionTimeout = floor
	}

	return autoOrderConfig
}

// StrategyBotConfig holds deployment tuning; limits that define bot semantics live in the domain.
type StrategyBotConfig struct {
	// ScanInterval matches the shortest bot trigger interval.
	ScanInterval time.Duration
	// MaxConcurrentRounds caps both how many due bots one scan loads and how many run in parallel.
	MaxConcurrentRounds int
	RoundTimeout        time.Duration
}

type BacktestRunConfig struct {
	WorkerCount      int
	OwnerActiveLimit int
	// TimeAllowance bounds one background replay; it is independent of the on-demand allowance that sits under the reverse proxy's timeout.
	TimeAllowance time.Duration
	Retention     time.Duration
	// PollInterval is how often a replica looks at the queue; the first look after a submit is at most this late.
	PollInterval           time.Duration
	ProgressWriteEveryBars int
	// StatusCheckInterval is how soon a run cancelled on another replica stops using this replica's worker place.
	StatusCheckInterval time.Duration
	// ParameterSweepMaximumCellCount caps the combinations one sweep may replay.
	ParameterSweepMaximumCellCount int
	// ParameterSweepTimeAllowance bounds a whole sweep, all its cells together.
	ParameterSweepTimeAllowance time.Duration
}

type SymbolScreeningConfig struct {
	MaximumCandidatesPerRun int
	TimeAllowance           time.Duration
	// PollInterval is how often the duty replica looks for a queued screening.
	PollInterval        time.Duration
	RunRetention        time.Duration
	MarketDataRetention time.Duration
}

// ReplicaConfig names this server among its replicas; the name only says who holds a lease or claim right now.
type ReplicaConfig struct {
	Name string
	// HeartbeatInterval is how often this replica says it is alive; three missed beats make its unfinished work count as interrupted.
	HeartbeatInterval time.Duration
}

// JobLeadershipConfig tunes how the replica on duty is chosen; the lease must outlast a renewal plus the safety margin.
type JobLeadershipConfig struct {
	LeaseDuration time.Duration
	RenewInterval time.Duration
	// SafetyMargin is how much earlier than the stored lease a replica stops acting as on duty.
	SafetyMargin time.Duration
}

// PendingMessageConfig tunes how queued bot messages are sent; SendTimeout must outlast one Telegram request, or a slow send is sent twice.
type PendingMessageConfig struct {
	DispatchInterval        time.Duration
	SendTimeout             time.Duration
	MaxConcurrentDeliveries int
}

// RequestLimitConfig bounds what one client can ask of the service; defaults sit far above what the front end
// and the MCP plugin need.
type RequestLimitConfig struct {
	// TrustedProxyCidrs empty means no forwarding header is believed.
	TrustedProxyCidrs []string
	// ClientIpHeaders are read, in order, only when the direct peer is a trusted proxy.
	ClientIpHeaders []string
	BodyLimitBytes  int64
	ReadTimeout     time.Duration
	IdleTimeout     time.Duration
	// RequestsPerMinute and RequestBurst apply per requester: the signed-in user, otherwise the address.
	RequestsPerMinute int
	RequestBurst      int
	// CredentialRequestsPerMinute and CredentialRequestBurst apply per address to register, sign-in, renewal and
	// password change, each of which costs a deliberately slow hash.
	CredentialRequestsPerMinute int
	CredentialRequestBurst      int
	// OAuthTokenRequestsPerMinute and OAuthTokenRequestBurst apply per address to OAuth token exchanges and renewals.
	OAuthTokenRequestsPerMinute int
	OAuthTokenRequestBurst      int
	// IntrospectionRequestsPerMinute and IntrospectionRequestBurst apply per verified user (or address for invalid tokens) on /oauth/introspection.
	IntrospectionRequestsPerMinute int
	IntrospectionRequestBurst      int
	LiveStreamsPerClient           int
	LiveStreamsTotal               int
}

// ConnectorAuthorizationConfig takes public addresses from configuration rather than the request, because the proxies in front rewrite the scheme to http.
type ConnectorAuthorizationConfig struct {
	PublicBaseUrl       string
	FrontendBaseUrl     string
	TrustedRedirectUris []string
}

type ApplicationConfig struct {
	ServerPort             string
	CorsAllowedOrigins     []string
	KCandleQueryMaxResults int
	// KCandleSummaryInterval paces the round that summarizes watched symbols' recently finished days; zero or less switches it off.
	KCandleSummaryInterval time.Duration
	IndicatorScriptTimeout time.Duration
	// IndicatorScriptMemoryLimitBytes applies per script compartment and must sit well below the
	// service's own memory, as several run concurrently.
	IndicatorScriptMemoryLimitBytes int64
	// IndicatorScriptMaxConcurrentCompartments times the memory limit must leave room for the service.
	IndicatorScriptMaxConcurrentCompartments int
	// IndicatorScriptInteractiveReservedCompartments guarantees interactive calculations can run even when bots and background batches saturate their share.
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

// Load reads every setting; timing settings that contradict each other are corrected rather than trusted, since each mistake would fail silently.
func Load() ApplicationConfig {
	applicationConfig := loadAsWritten()
	applicationConfig.JobLeadership = applicationConfig.JobLeadership.consistent()
	applicationConfig.PendingMessage = applicationConfig.PendingMessage.outlasting(applicationConfig.Telegram.RequestTimeout)
	applicationConfig.AutoOrder = applicationConfig.AutoOrder.outlasting()
	applicationConfig.Database = applicationConfig.Database.consistent()

	return applicationConfig
}

// consistent keeps renewals well inside the time a replica trusts its duty, or the duty would lapse between renewals and pass back and forth.
func (jobLeadershipConfig JobLeadershipConfig) consistent() JobLeadershipConfig {
	trustedFor := jobLeadershipConfig.LeaseDuration - jobLeadershipConfig.SafetyMargin
	if jobLeadershipConfig.SafetyMargin <= 0 || trustedFor <= 0 {
		jobLeadershipConfig.SafetyMargin = jobLeadershipConfig.LeaseDuration / 6
		trustedFor = jobLeadershipConfig.LeaseDuration - jobLeadershipConfig.SafetyMargin
	}
	if jobLeadershipConfig.RenewInterval*2 > trustedFor {
		jobLeadershipConfig.RenewInterval = trustedFor / 2
	}

	return jobLeadershipConfig
}

// outlasting keeps a send's claim longer than one Telegram request, or a slow send would be sent again by another replica while still in flight.
func (pendingMessageConfig PendingMessageConfig) outlasting(telegramRequestTimeout time.Duration) PendingMessageConfig {
	if pendingMessageConfig.SendTimeout <= 2*telegramRequestTimeout {
		pendingMessageConfig.SendTimeout = 2*telegramRequestTimeout + 10*time.Second
	}

	return pendingMessageConfig
}

func loadAsWritten() ApplicationConfig {
	taiwanStockConfig := loadTaiwanStockConfig()
	frontendBaseUrl := strings.TrimRight(stringWithDefault("FRONTEND_BASE_URL", "http://localhost:3000"), "/")

	return ApplicationConfig{
		ServerPort: stringWithDefault("SERVER_PORT", "8080"),
		CorsAllowedOrigins: commaSeparatedListWithDefault(
			"CORS_ALLOWED_ORIGINS", []string{"http://localhost:3000"}),
		KCandleQueryMaxResults: positiveIntWithDefault("KCANDLE_QUERY_MAX_RESULTS", 1000),
		KCandleSummaryInterval: jobIntervalWithDefault("KCANDLE_SUMMARY_INTERVAL_MINUTES", 5, time.Minute),
		IndicatorScriptTimeout: time.Duration(
			positiveIntWithDefault("INDICATOR_SCRIPT_TIMEOUT_SECONDS", 40)) * time.Second,
		IndicatorScriptMemoryLimitBytes: int64(
			positiveIntWithDefault("INDICATOR_SCRIPT_MEMORY_LIMIT_MEGABYTES", 512)) << 20,
		// Six 512MB compartments fill 3GB of the production 4GB, leaving 1GB for the service.
		IndicatorScriptMaxConcurrentCompartments: positiveIntWithDefault(
			"INDICATOR_SCRIPT_MAX_CONCURRENT_COMPARTMENTS", 6),
		IndicatorScriptInteractiveReservedCompartments: nonNegativeIntWithDefault(
			"INDICATOR_SCRIPT_INTERACTIVE_RESERVED_COMPARTMENTS", 2),
		BacktestMaxCandleCount: positiveIntWithDefault("BACKTEST_MAX_CANDLE_COUNT", 50000),
		BacktestTimeAllowance: time.Duration(
			positiveIntWithDefault("BACKTEST_TIME_ALLOWANCE_SECONDS", 90)) * time.Second,
		BacktestDefaultWarmupBarCount: positiveIntWithDefault("BACKTEST_DEFAULT_WARMUP_BAR_COUNT", 200),
		BacktestRun: BacktestRunConfig{
			WorkerCount:      positiveIntWithDefault("BACKTEST_RUN_WORKER_COUNT", 2),
			OwnerActiveLimit: positiveIntWithDefault("BACKTEST_RUN_OWNER_ACTIVE_LIMIT", 3),
			TimeAllowance: time.Duration(
				positiveIntWithDefault("BACKTEST_RUN_TIME_ALLOWANCE_MINUTES", 30)) * time.Minute,
			Retention: time.Duration(
				positiveIntWithDefault("BACKTEST_RUN_RETENTION_DAYS", 30)) * 24 * time.Hour,
			PollInterval: time.Duration(
				positiveIntWithDefault("BACKTEST_RUN_POLL_INTERVAL_SECONDS", 2)) * time.Second,
			ProgressWriteEveryBars: positiveIntWithDefault("BACKTEST_RUN_PROGRESS_WRITE_EVERY_BARS", 100),
			StatusCheckInterval: time.Duration(
				positiveIntWithDefault("BACKTEST_RUN_STATUS_CHECK_INTERVAL_SECONDS", 2)) * time.Second,
			ParameterSweepMaximumCellCount: positiveIntWithDefault("BACKTEST_PARAMETER_SWEEP_MAXIMUM_CELL_COUNT", 100),
			ParameterSweepTimeAllowance: time.Duration(
				positiveIntWithDefault("BACKTEST_PARAMETER_SWEEP_TIME_ALLOWANCE_MINUTES", 120)) * time.Minute,
		},
		ChartDrawingLimits: chartdrawing.ChartDrawingLimitsVo{
			BoardCapacity:          positiveIntWithDefault("CHART_DRAWING_BOARD_CAPACITY", 200),
			BoardAnchorCapacity:    positiveIntWithDefault("CHART_DRAWING_BOARD_ANCHOR_CAPACITY", 4000),
			AssistantBatchCapacity: positiveIntWithDefault("CHART_DRAWING_ASSISTANT_BATCH_CAPACITY", 20),
		},
		SymbolScreening: SymbolScreeningConfig{
			MaximumCandidatesPerRun: positiveIntWithDefault("SYMBOL_SCREENING_MAX_CANDIDATES_PER_RUN", 20),
			TimeAllowance: time.Duration(
				positiveIntWithDefault("SYMBOL_SCREENING_RUN_TIME_ALLOWANCE_MINUTES", 120)) * time.Minute,
			PollInterval: time.Duration(
				positiveIntWithDefault("SYMBOL_SCREENING_RUN_POLL_INTERVAL_SECONDS", 5)) * time.Second,
			RunRetention: time.Duration(
				positiveIntWithDefault("SYMBOL_SCREENING_RUN_RETENTION_DAYS", 90)) * 24 * time.Hour,
			MarketDataRetention: time.Duration(
				positiveIntWithDefault("SYMBOL_SCREENING_MARKET_DATA_RETENTION_DAYS", 30)) * 24 * time.Hour,
		},
		BackgroundJobsEnabled: boolWithDefault("BACKGROUND_JOBS_ENABLED", true),
		// The host name (the pod name in Kubernetes) with a random tail, so replicas are told apart without extra settings.
		Replica: ReplicaConfig{
			Name: stringWithDefault("REPLICA_NAME", hostnameOrRandomName()),
			HeartbeatInterval: time.Duration(
				positiveIntWithDefault("REPLICA_HEARTBEAT_INTERVAL_SECONDS", 10)) * time.Second,
		},
		JobLeadership: JobLeadershipConfig{
			LeaseDuration: time.Duration(
				positiveIntWithDefault("JOB_LEADERSHIP_LEASE_SECONDS", 30)) * time.Second,
			RenewInterval: time.Duration(
				positiveIntWithDefault("JOB_LEADERSHIP_RENEW_INTERVAL_SECONDS", 10)) * time.Second,
			SafetyMargin: time.Duration(
				positiveIntWithDefault("JOB_LEADERSHIP_SAFETY_MARGIN_SECONDS", 5)) * time.Second,
		},
		PendingMessage: PendingMessageConfig{
			DispatchInterval: time.Duration(
				positiveIntWithDefault("PENDING_MESSAGE_DISPATCH_INTERVAL_SECONDS", 2)) * time.Second,
			SendTimeout: time.Duration(
				positiveIntWithDefault("PENDING_MESSAGE_SEND_TIMEOUT_SECONDS", 120)) * time.Second,
			MaxConcurrentDeliveries: positiveIntWithDefault("PENDING_MESSAGE_MAX_CONCURRENT_DELIVERIES", 8),
		},
		TaiwanStock: taiwanStockConfig,
		MarketRules: marketRules(taiwanStockConfig),
		Ingestion: IngestionConfig{
			RoundCandleCount: positiveIntWithDefault("KCANDLE_INGESTION_ROUND_CANDLE_COUNT", 25),
			BackfillLookback: time.Duration(
				positiveIntWithDefault("KCANDLE_INGESTION_BACKFILL_LOOKBACK_HOURS", 24)) * time.Hour,
			HistorySyncMaxLookbackDays: positiveIntWithDefault(
				"KCANDLE_HISTORY_SYNC_MAX_LOOKBACK_DAYS", 3650),
			HistorySyncMaxConcurrentSyncs: positiveIntWithDefault(
				"KCANDLE_HISTORY_SYNC_MAX_CONCURRENT_SYNCS", 2),
			MarketDataBaseUrl: stringWithDefault(
				"MARKET_DATA_BASE_URL", "https://api.binance.com/api/v3/klines"),
			SymbolCatalogUrl: stringWithDefault(
				"MARKET_DATA_SYMBOL_CATALOG_URL", "https://api.binance.com/api/v3/exchangeInfo"),
			MarketDataRequestTimeout: time.Duration(
				positiveIntWithDefault("MARKET_DATA_REQUEST_TIMEOUT_SECONDS", 10)) * time.Second,
			// Deliberately below the venue's limit, since the allowance is shared with other
			// requests and throttling costs more than slowness.
			MarketDataRequestsPerMinute: positiveIntWithDefault(
				"MARKET_DATA_REQUESTS_PER_MINUTE", 600),
		},
		ContractIngestion: ContractIngestionConfig{
			RoundCandleCount: positiveIntWithDefault(
				"CONTRACT_KCANDLE_INGESTION_ROUND_CANDLE_COUNT", 25),
			BackfillLookback: time.Duration(positiveIntWithDefault(
				"CONTRACT_KCANDLE_INGESTION_BACKFILL_LOOKBACK_HOURS", 24)) * time.Hour,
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
			RequestTimeout: time.Duration(positiveIntWithDefault(
				"CONTRACT_MARKET_DATA_REQUEST_TIMEOUT_SECONDS", 10)) * time.Second,
			// Half the spot allowance because each contract candle costs two requests.
			RequestsPerMinute: positiveIntWithDefault(
				"CONTRACT_MARKET_DATA_REQUESTS_PER_MINUTE", 300),
		},
		ContractOrderFlow: ContractOrderFlowConfig{
			ArchiveBaseUrl: stringWithDefault(
				"CONTRACT_ORDER_FLOW_ARCHIVE_BASE_URL",
				"https://data.binance.vision/data/futures/um/daily/aggTrades"),
			LiveTradesUrl: stringWithDefault(
				"CONTRACT_ORDER_FLOW_TRADES_URL", "https://fapi.binance.com/fapi/v1/aggTrades"),
			ArchiveTimeout: time.Duration(positiveIntWithDefault(
				"CONTRACT_ORDER_FLOW_ARCHIVE_TIMEOUT_SECONDS", 180)) * time.Second,
			// Each page weighs twenty against the venue's 2400-per-minute allowance, so forty leaves most of it to candles.
			LiveRequestsPerMinute: positiveIntWithDefault("CONTRACT_ORDER_FLOW_REQUESTS_PER_MINUTE", 40),
			MemoryBytes: int64(positiveIntWithDefault(
				"CONTRACT_ORDER_FLOW_MEMORY_MEGABYTES", 256)) << 20,
			ConcurrentArchiveDownloads: positiveIntWithDefault(
				"CONTRACT_ORDER_FLOW_CONCURRENT_ARCHIVE_DOWNLOADS", 2),
			BotPreparationAllowance: time.Duration(positiveIntWithDefault(
				"CONTRACT_ORDER_FLOW_BOT_PREPARATION_SECONDS", 40)) * time.Second,
		},
		LiveFollow: LiveFollowConfig{
			RelayInterval: time.Duration(
				positiveIntWithDefault("LIVE_FOLLOW_RELAY_INTERVAL_SECONDS", 2)) * time.Second,
			UpdateIntervalCeiling: time.Duration(
				positiveIntWithDefault("LIVE_UPDATE_INTERVAL_CEILING_SECONDS", 10)) * time.Second,
			QuietTimeout: time.Duration(
				positiveIntWithDefault("LIVE_FEED_QUIET_TIMEOUT_SECONDS", 30)) * time.Second,
			MaximumRetryDelay: time.Duration(
				positiveIntWithDefault("LIVE_FEED_MAX_RETRY_DELAY_SECONDS", 30)) * time.Second,
			MarketDataStreamUrl: stringWithDefault(
				"MARKET_DATA_STREAM_URL", "wss://stream.binance.com:9443/ws"),
			ContractMarketDataStreamUrl: stringWithDefault(
				"CONTRACT_MARKET_DATA_STREAM_URL", "wss://fstream.binance.com/market/ws"),
		},
		Assistant: AssistantConfig{
			ApiKey: stringWithDefault("ANTHROPIC_API_KEY", ""),
			Model:  stringWithDefault("ASSISTANT_MODEL", "claude-opus-5"),
			// Low effort suits conversational questions, while the model stays the capable one
			// since wrong capability costs more round trips.
			Effort:              stringWithDefault("ASSISTANT_EFFORT", "low"),
			BaseUrl:             stringWithDefault("ASSISTANT_BASE_URL", ""),
			RecentMessageLimit:  positiveIntWithDefault("ASSISTANT_RECENT_MESSAGE_LIMIT", 20),
			QueryLimit:          positiveIntWithDefault("ASSISTANT_QUERY_LIMIT", 40),
			CandleLimit:         positiveIntWithDefault("ASSISTANT_CANDLE_LIMIT", 200),
			DailyUsageAllowance: positiveIntWithDefault("ASSISTANT_DAILY_USAGE_ALLOWANCE", 300000),
			AnswerLengthLimit:   positiveIntWithDefault("ASSISTANT_ANSWER_LENGTH_LIMIT", 2000),
			ResponseTimeout: time.Duration(
				positiveIntWithDefault("ASSISTANT_RESPONSE_TIMEOUT_SECONDS", 120)) * time.Second,
		},
		ConnectorAuthorization: ConnectorAuthorizationConfig{
			PublicBaseUrl:   strings.TrimRight(stringWithDefault("PUBLIC_BASE_URL", "http://localhost:8080"), "/"),
			FrontendBaseUrl: frontendBaseUrl,
			TrustedRedirectUris: commaSeparatedListWithDefault("CONNECTOR_TRUSTED_REDIRECT_URIS", []string{
				"https://claude.ai/api/mcp/auth_callback",
				"https://claude.com/api/mcp/auth_callback",
				"https://oauth-redirect.googleusercontent.com/r/*",
				"https://oauth-redirect.googleusercontent.com/a/*",
				"https://oauth-redirect-sandbox.googleusercontent.com/r/*",
				"https://oauth-redirect-sandbox.googleusercontent.com/a/*",
				"https://oauth-redirect-test.googleusercontent.com/r/*",
				"https://oauth-redirect-test.googleusercontent.com/a/*",
			}),
		},
		FrontendBaseUrl: frontendBaseUrl,
		Authentication: AuthenticationConfig{
			AccessTokenSigningKey: stringWithDefault("AUTH_ACCESS_TOKEN_SIGNING_KEY", ""),
			// Named MINUTES (not the old HOURS) so an existing value of 24 is ignored rather than
			// silently reinterpreted.
			AccessTokenLifetime: time.Duration(
				positiveIntWithDefault("AUTH_ACCESS_TOKEN_LIFETIME_MINUTES", 15)) * time.Minute,
			RefreshTokenLifetime: time.Duration(
				positiveIntWithDefault("AUTH_REFRESH_TOKEN_LIFETIME_DAYS", 30)) * 24 * time.Hour,
			UserCacheTtl: nonNegativeSecondsWithDefault("AUTH_USER_CACHE_TTL_SECONDS", 30),
		},
		AccountActivation: AccountActivationConfig{
			RequestMailbox: stringWithDefault(
				"ACCOUNT_ACTIVATION_REQUEST_MAILBOX", "james.afternoon.dev@gmail.com"),
			SubjectPrefix: stringWithDefault(
				"ACCOUNT_ACTIVATION_SUBJECT_PREFIX", "go-trading 開通申請"),
		},
		SignInLockout: SignInLockoutConfig{
			FailureThreshold: positiveIntWithDefault("AUTH_SIGN_IN_FAILURE_THRESHOLD", 3),
			// A week is deliberate: short locks barely slow automated guessing, and with few users
			// an unlock is just one edited row.
			LockoutDuration: time.Duration(
				positiveIntWithDefault("AUTH_SIGN_IN_LOCKOUT_DAYS", 7)) * 24 * time.Hour,
		},
		Secrets: SecretsConfig{
			SealKey: stringWithDefault("SECRET_SEAL_KEY", ""),
		},
		Telegram: TelegramConfig{
			ApiBaseUrl: stringWithDefault("TELEGRAM_API_BASE_URL", "https://api.telegram.org"),
			RequestTimeout: time.Duration(
				positiveIntWithDefault("TELEGRAM_REQUEST_TIMEOUT_SECONDS", 10)) * time.Second,
		},
		BinanceTrading: BinanceTradingConfig{
			ApiBaseUrl: stringWithDefault("BINANCE_TRADING_API_BASE_URL", "https://api.binance.com"),
			RequestTimeout: time.Duration(
				positiveIntWithDefault("BINANCE_TRADING_KEY_REQUEST_TIMEOUT_SECONDS", 10)) * time.Second,
		},
		AutoOrder: AutoOrderConfig{
			ContractApiBaseUrl: stringWithDefault("AUTO_ORDER_CONTRACT_API_BASE_URL", "https://fapi.binance.com"),
			RequestTimeout: time.Duration(
				positiveIntWithDefault("AUTO_ORDER_REQUEST_TIMEOUT_SECONDS", 5)) * time.Second,
			DispatchInterval: time.Duration(
				positiveIntWithDefault("AUTO_ORDER_DISPATCH_INTERVAL_SECONDS", 5)) * time.Second,
			ExecutionTimeout: time.Duration(
				positiveIntWithDefault("AUTO_ORDER_EXECUTION_TIMEOUT_SECONDS", 70)) * time.Second,
			MaxConcurrentExecutions: positiveIntWithDefault("AUTO_ORDER_MAX_CONCURRENT_EXECUTIONS", 8),
		},
		StrategyBot: StrategyBotConfig{
			ScanInterval: time.Duration(
				positiveIntWithDefault("STRATEGY_BOT_SCAN_INTERVAL_SECONDS", 60)) * time.Second,
			MaxConcurrentRounds: positiveIntWithDefault("STRATEGY_BOT_MAX_CONCURRENT_ROUNDS", 4),
			RoundTimeout: time.Duration(
				positiveIntWithDefault("STRATEGY_BOT_ROUND_TIMEOUT_SECONDS", 120)) * time.Second,
		},
		RequestLimit: RequestLimitConfig{
			TrustedProxyCidrs: commaSeparatedList("TRUSTED_PROXY_CIDRS"),
			ClientIpHeaders: commaSeparatedListWithDefault(
				"CLIENT_IP_HEADERS", []string{"X-Forwarded-For", "X-Real-IP"}),
			BodyLimitBytes: int64(positiveIntWithDefault("REQUEST_BODY_LIMIT_KILOBYTES", 1024)) << 10,
			ReadTimeout: time.Duration(
				positiveIntWithDefault("SERVER_READ_TIMEOUT_SECONDS", 30)) * time.Second,
			// Above the reverse proxy's 90-second idle timeout, so the proxy never reuses a connection we just closed.
			IdleTimeout: time.Duration(
				positiveIntWithDefault("SERVER_IDLE_TIMEOUT_SECONDS", 120)) * time.Second,
			RequestsPerMinute: positiveIntWithDefault("RATE_LIMIT_REQUESTS_PER_MINUTE", 600),
			RequestBurst:      positiveIntWithDefault("RATE_LIMIT_BURST", 120),
			CredentialRequestsPerMinute: positiveIntWithDefault(
				"RATE_LIMIT_CREDENTIAL_REQUESTS_PER_MINUTE", 10),
			CredentialRequestBurst: positiveIntWithDefault("RATE_LIMIT_CREDENTIAL_BURST", 10),
			OAuthTokenRequestsPerMinute: positiveIntWithDefault(
				"RATE_LIMIT_OAUTH_TOKEN_REQUESTS_PER_MINUTE", 60),
			OAuthTokenRequestBurst: positiveIntWithDefault("RATE_LIMIT_OAUTH_TOKEN_BURST", 20),
			IntrospectionRequestsPerMinute: positiveIntWithDefault(
				"RATE_LIMIT_INTROSPECTION_REQUESTS_PER_MINUTE", 600),
			IntrospectionRequestBurst: positiveIntWithDefault("RATE_LIMIT_INTROSPECTION_BURST", 120),
			LiveStreamsPerClient:      positiveIntWithDefault("LIVE_STREAM_CONNECTIONS_PER_CLIENT", 20),
			LiveStreamsTotal:          positiveIntWithDefault("LIVE_STREAM_CONNECTIONS_TOTAL", 1000),
		},
		Database: DatabaseConfig{
			Host:         stringWithDefault("POSTGRES_HOST", "localhost"),
			Port:         stringWithDefault("POSTGRES_PORT", "5432"),
			User:         stringWithDefault("POSTGRES_USER", "postgres"),
			Password:     stringWithDefault("POSTGRES_PASSWORD", "postgres"),
			Database:     stringWithDefault("POSTGRES_DATABASE", "go_trading"),
			SslMode:      stringWithDefault("POSTGRES_SSL_MODE", "disable"),
			MaxOpenConns: positiveIntWithDefault("POSTGRES_MAX_OPEN_CONNS", 25),
			MaxIdleConns: positiveIntWithDefault("POSTGRES_MAX_IDLE_CONNS", 10),
			ConnMaxLifetime: time.Duration(
				positiveIntWithDefault("POSTGRES_CONN_MAX_LIFETIME_MINUTES", 30)) * time.Minute,
			ConnMaxIdleTime: time.Duration(
				positiveIntWithDefault("POSTGRES_CONN_MAX_IDLE_TIME_MINUTES", 5)) * time.Minute,
		},
	}
}

// marketRules writes a never-closing, uncapped market as the zero value so it needs no special
// case.
func marketRules(taiwanStockConfig TaiwanStockConfig) map[market.MarketVo]market.MarketRulesVo {
	return map[market.MarketVo]market.MarketRulesVo{
		market.MarketCrypto: {},
		market.MarketTaiwanStock: {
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
		},
	}
}

func loadTaiwanStockConfig() TaiwanStockConfig {
	return TaiwanStockConfig{
		ApiKey: stringWithDefault("TAIWAN_STOCK_API_KEY", ""),
		IntradayCandlesUrl: stringWithDefault("TAIWAN_STOCK_INTRADAY_CANDLES_URL",
			"https://api.fugle.tw/marketdata/v1.0/stock/intraday/candles"),
		HistoricalCandlesUrl: stringWithDefault("TAIWAN_STOCK_HISTORICAL_CANDLES_URL",
			"https://api.fugle.tw/marketdata/v1.0/stock/historical/candles"),
		TickerUrl: stringWithDefault("TAIWAN_STOCK_TICKER_URL",
			"https://api.fugle.tw/marketdata/v1.0/stock/intraday/ticker"),
		LiveCandleInterval: time.Duration(positiveIntWithDefault(
			"TAIWAN_STOCK_LIVE_CANDLE_INTERVAL_SECONDS", 5)) * time.Second,
		TimeZone:     timeZoneWithDefault("TAIWAN_STOCK_TIME_ZONE", "Asia/Taipei"),
		SessionStart: timeOfDayWithDefault("TAIWAN_STOCK_SESSION_START", 9*time.Hour),
		SessionEnd:   timeOfDayWithDefault("TAIWAN_STOCK_SESSION_END", 13*time.Hour+30*time.Minute),
		SymbolsPerLiveChannel: positiveIntWithDefault(
			"TAIWAN_STOCK_SYMBOLS_PER_LIVE_CHANNEL", 25),
		RequestTimeout: time.Duration(
			positiveIntWithDefault("TAIWAN_STOCK_REQUEST_TIMEOUT_SECONDS", 10)) * time.Second,
		RequestsPerMinute: positiveIntWithDefault("TAIWAN_STOCK_REQUESTS_PER_MINUTE", 55),
	}
}

// timeZoneWithDefault never returns nil, because a nil zone means the market never closes and a
// typo would silently make it so.
func timeZoneWithDefault(key string, defaultName string) *time.Location {
	location, loadError := time.LoadLocation(stringWithDefault(key, defaultName))
	if loadError != nil {
		location, loadError = time.LoadLocation(defaultName)
		if loadError != nil {
			return time.UTC
		}
	}

	return location
}

// timeOfDayWithDefault parses HH:MM into an offset from midnight.
func timeOfDayWithDefault(key string, defaultValue time.Duration) time.Duration {
	timeOfDay, parseError := time.Parse("15:04", os.Getenv(key))
	if parseError != nil {
		return defaultValue
	}

	return time.Duration(timeOfDay.Hour())*time.Hour + time.Duration(timeOfDay.Minute())*time.Minute
}

func positiveIntWithDefault(key string, defaultValue int) int {
	value, parseError := strconv.Atoi(os.Getenv(key))
	if parseError != nil || value <= 0 {
		return defaultValue
	}

	return value
}

func nonNegativeIntWithDefault(key string, defaultValue int) int {
	value, parseError := strconv.Atoi(os.Getenv(key))
	if parseError != nil || value < 0 {
		return defaultValue
	}

	return value
}

// jobIntervalWithDefault treats zero or less as switching the job off, not as a mistake.
func jobIntervalWithDefault(key string, defaultValue int, unit time.Duration) time.Duration {
	value, parseError := strconv.Atoi(os.Getenv(key))
	if parseError != nil {
		return time.Duration(defaultValue) * unit
	}
	if value <= 0 {
		return 0
	}

	return time.Duration(value) * unit
}

// nonNegativeSecondsWithDefault treats zero as disabled, while negative or unreadable values fall back to defaultSeconds.
func nonNegativeSecondsWithDefault(key string, defaultSeconds int) time.Duration {
	value, parseError := strconv.Atoi(os.Getenv(key))
	if parseError != nil || value < 0 {
		return time.Duration(defaultSeconds) * time.Second
	}

	return time.Duration(value) * time.Second
}

// hostnameOrRandomName adds a random tail to the host name, so two processes on one host never share a name and never both believe they hold the duty.
func hostnameOrRandomName() string {
	hostname, hostnameError := os.Hostname()
	if hostnameError != nil || hostname == "" {
		hostname = "replica"
	}

	return hostname + "-" + rand.Text()[:8]
}

func stringWithDefault(key string, defaultValue string) string {
	return cmp.Or(os.Getenv(key), defaultValue)
}

func boolWithDefault(key string, defaultValue bool) bool {
	value, parseError := strconv.ParseBool(os.Getenv(key))
	if parseError != nil {
		return defaultValue
	}

	return value
}

func commaSeparatedListWithDefault(key string, defaultValue []string) []string {
	entries := commaSeparatedList(key)
	if len(entries) == 0 {
		return defaultValue
	}

	return entries
}

// commaSeparatedList trims entries and drops empty ones; a missing variable is an empty list.
func commaSeparatedList(key string) []string {
	entries := make([]string, 0)
	for _, entry := range strings.Split(os.Getenv(key), ",") {
		trimmedEntry := strings.TrimSpace(entry)
		if trimmedEntry != "" {
			entries = append(entries, trimmedEntry)
		}
	}

	return entries
}

// HasAccountCredentials gates fetching the maintenance margin ladder.
func (contractIngestionConfig ContractIngestionConfig) HasAccountCredentials() bool {
	return contractIngestionConfig.AccountApiKey != "" && contractIngestionConfig.AccountApiSecret != ""
}
