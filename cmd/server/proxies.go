package main

import (
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/config"
	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/assistant"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/clock"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/exchange"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/marketdata"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/messaging"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/script"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/security"
)

const (
	accessTokenCacheTtl      = 30 * time.Second
	accessTokenCacheCapacity = 10000
)

// proxies holds one proxy per outside resource, so every feature that uses a venue spends the same allowance.
type proxies struct {
	accessToken      *security.CachingAccessTokenProxy
	passwordProof    *security.BcryptPasswordProofProxy
	refreshToken     *security.RandomRefreshTokenProxy
	opaqueIdentifier *security.RandomOpaqueIdentifierProxy
	secretSeal       *security.AesSecretSealProxy

	marketData     *marketdata.MarketRoutedMarketDataProxy
	symbolLookup   *marketdata.MarketRoutedSymbolLookupProxy
	liveMarketData *marketdata.MarketRoutedLiveMarketDataProxy

	contractMarketData               *marketdata.BinanceContractMarketDataProxy
	contractLiveMarketData           *marketdata.BinanceLiveMarketDataProxy
	contractFundingRate              *marketdata.BinanceContractFundingRateProxy
	contractMaintenanceMarginTier    *marketdata.BinanceContractMaintenanceMarginTierProxy
	contractPositionStatistic        *marketdata.BinanceContractPositionStatisticProxy
	contractPositionStatisticArchive *marketdata.BinanceContractPositionStatisticArchiveProxy
	contractTradeHistory             *marketdata.BinanceContractTradeHistoryProxy
	// contractSymbolLookup keeps exchangeInfo and fundingInfo cached for the watchlist, the trading specifications and
	// symbol screening alike.
	contractSymbolLookup *marketdata.BinanceContractSymbolLookupProxy

	// interactiveScripts runs what a person waits for.
	interactiveScripts indicatorScriptProxies
	// backgroundBatchScripts runs replays (backtests, screening, comparisons), which cannot exhaust the interactive reserve.
	backgroundBatchScripts indicatorScriptProxies
	// strategyBotScripts shares the non-interactive allowance and waits ahead of on-demand and background calculations.
	strategyBotScripts indicatorScriptProxies

	telegramMessage        *messaging.TelegramMessageDeliveryProxy
	tradingKeyVerification *exchange.BinanceTradingKeyVerificationProxy
	contractOrder          *exchange.BinanceContractOrderProxy
	assistant              *assistant.ClaudeAssistantProxy
}

// indicatorScriptProxies runs the scripts of one workload, over spot and over contract candles.
type indicatorScriptProxies struct {
	spot     *script.YaegiIndicatorScriptProxy
	contract *script.YaegiContractIndicatorScriptProxy
}

// newIndicatorScriptProxies takes the isolation by value: only the copy gets the workload.
func newIndicatorScriptProxies(
	isolation script.IndicatorScriptIsolation, workload script.IndicatorScriptWorkload,
) indicatorScriptProxies {
	isolation.Workload = workload

	return indicatorScriptProxies{
		spot:     script.NewYaegiIndicatorScriptProxy(isolation),
		contract: script.NewYaegiContractIndicatorScriptProxy(isolation),
	}
}

// newProxies refuses when the program cannot find its own binary, without which no script can run.
func newProxies(applicationConfig config.ApplicationConfig, systemClock *clock.SystemClockProxy) (proxies, error) {
	// Each script runs in this binary re-launched as a memory-capped worker, so a runaway script
	// kills only its compartment.
	serverExecutable, executableError := os.Executable()
	if executableError != nil {
		return proxies{}, fmt.Errorf("failed to locate the server binary for script compartments: %w", executableError)
	}
	scriptIsolation := script.IndicatorScriptIsolation{
		WorkerCommand:    []string{serverExecutable, script.IndicatorScriptWorkerCommand},
		ExecutionTimeout: applicationConfig.IndicatorScriptTimeout,
		MemoryLimitBytes: applicationConfig.IndicatorScriptMemoryLimitBytes,
		CompartmentSlots: script.NewIndicatorScriptCompartmentSlots(
			applicationConfig.IndicatorScriptMaxConcurrentCompartments,
			applicationConfig.IndicatorScriptInteractiveReservedCompartments,
		),
	}

	// 每個來源一個節奏，所有打到那個來源的 proxy 共用，因為額度是照來源算的。
	venuePacers := newVenuePacers(applicationConfig)
	outboundTransport := newOutboundHttpTransport()
	ingestion, taiwanStock := applicationConfig.Ingestion, applicationConfig.TaiwanStock
	contractIngestion, liveFollow := applicationConfig.ContractIngestion, applicationConfig.LiveFollow

	return proxies{
		accessToken: security.NewCachingAccessTokenProxy(
			security.NewJwtAccessTokenProxy(applicationConfig.Authentication.AccessTokenSigningKey),
			systemClock,
			accessTokenCacheTtl,
			accessTokenCacheCapacity,
		),
		passwordProof:    security.NewBcryptPasswordProofProxy(),
		refreshToken:     security.NewRandomRefreshTokenProxy(),
		opaqueIdentifier: security.NewRandomOpaqueIdentifierProxy(),
		secretSeal:       security.NewAesSecretSealProxy(applicationConfig.Secrets.SealKey),

		marketData: marketdata.NewMarketRoutedMarketDataProxy(
			map[vo.MarketVo]domaininterface.IMarketDataProxy{
				vo.MarketCrypto: marketdata.NewBinanceMarketDataProxy(
					ingestion.MarketDataBaseUrl, ingestion.MarketDataRequestTimeout, venuePacers.crypto),
				vo.MarketTaiwanStock: marketdata.NewFugleMarketDataProxy(
					taiwanStock.IntradayCandlesUrl,
					taiwanStock.HistoricalCandlesUrl,
					taiwanStock.ApiKey,
					// 給市場本身而不是時段，讓它能跳過窗口中間的休市日。
					domains.NewMarketCatalogDomain(applicationConfig.MarketRules).MarketOf(string(vo.MarketTaiwanStock)),
					systemClock,
					taiwanStock.RequestTimeout,
					venuePacers.taiwanStock,
				),
			}),
		symbolLookup: marketdata.NewMarketRoutedSymbolLookupProxy(
			map[vo.MarketVo]domaininterface.ISymbolLookupProxy{
				vo.MarketCrypto: marketdata.NewBinanceSymbolLookupProxy(
					ingestion.SymbolCatalogUrl, ingestion.MarketDataRequestTimeout, venuePacers.crypto),
				vo.MarketTaiwanStock: marketdata.NewFugleSymbolLookupProxy(
					taiwanStock.TickerUrl, taiwanStock.ApiKey, taiwanStock.RequestTimeout, venuePacers.taiwanStock),
			}),
		liveMarketData: marketdata.NewMarketRoutedLiveMarketDataProxy(
			map[vo.MarketVo]domaininterface.ILiveMarketDataProxy{
				vo.MarketCrypto: marketdata.NewBinanceLiveMarketDataProxy(liveFollow.MarketDataStreamUrl),
				// Same venue and pacer as stored history, so live and stored figures agree and share one allowance.
				vo.MarketTaiwanStock: marketdata.NewFugleIntradayLiveMarketDataProxy(
					taiwanStock.IntradayCandlesUrl,
					taiwanStock.ApiKey,
					taiwanStock.LiveCandleInterval,
					taiwanStock.RequestsPerMinute,
					liveFollow.QuietTimeout,
					taiwanStock.RequestTimeout,
					venuePacers.taiwanStock),
			}),

		contractMarketData: marketdata.NewBinanceContractMarketDataProxy(
			contractIngestion.BaseUrl,
			contractIngestion.MarkPriceUrl,
			contractIngestion.IndexPriceUrl,
			contractIngestion.PremiumIndexUrl,
			contractIngestion.RequestTimeout,
			venuePacers.cryptoContract,
		),
		// The spot stream proxy at the contract address.
		contractLiveMarketData: marketdata.NewBinanceLiveMarketDataProxy(liveFollow.ContractMarketDataStreamUrl),
		contractFundingRate: marketdata.NewBinanceContractFundingRateProxy(
			contractIngestion.FundingRateUrl, contractIngestion.RequestTimeout, venuePacers.cryptoContract),
		// The tier ladder needs account credentials; without them the proxy reports so and callers go without.
		contractMaintenanceMarginTier: marketdata.NewBinanceContractMaintenanceMarginTierProxy(
			contractIngestion.MaintenanceMarginTierUrl,
			contractIngestion.AccountApiKey,
			contractIngestion.AccountApiSecret,
			contractIngestion.RequestTimeout,
			venuePacers.cryptoContract,
			systemClock,
		),
		contractPositionStatistic: marketdata.NewBinanceContractPositionStatisticProxy(
			contractIngestion.StatisticsBaseUrl, contractIngestion.RequestTimeout, venuePacers.cryptoContractStatistics),
		contractPositionStatisticArchive: marketdata.NewBinanceContractPositionStatisticArchiveProxy(
			contractIngestion.PositionStatisticArchiveBaseUrl, contractIngestion.RequestTimeout,
			venuePacers.cryptoContractArchive),
		contractTradeHistory: marketdata.NewBinanceContractTradeHistoryProxy(
			applicationConfig.ContractOrderFlow.ArchiveBaseUrl,
			applicationConfig.ContractOrderFlow.LiveTradesUrl,
			applicationConfig.ContractOrderFlow.ArchiveTimeout,
			contractIngestion.RequestTimeout,
			venuePacers.cryptoContractArchive,
			venuePacers.cryptoContractTrades,
			applicationConfig.ContractOrderFlow.ConcurrentArchiveDownloads,
		),
		contractSymbolLookup: marketdata.NewBinanceContractSymbolLookupProxy(
			contractIngestion.SymbolCatalogUrl,
			contractIngestion.FundingInfoUrl,
			contractIngestion.RequestTimeout,
			venuePacers.cryptoContract,
			contractIngestion.SymbolCatalogueCacheTTL,
			systemClock,
		),

		interactiveScripts: newIndicatorScriptProxies(scriptIsolation, script.InteractiveIndicatorScriptWorkload),
		backgroundBatchScripts: newIndicatorScriptProxies(
			scriptIsolation, script.BackgroundBatchIndicatorScriptWorkload),
		strategyBotScripts: newIndicatorScriptProxies(scriptIsolation, script.StrategyBotIndicatorScriptWorkload),

		telegramMessage: messaging.NewTelegramMessageDeliveryProxy(
			applicationConfig.Telegram.ApiBaseUrl,
			&http.Client{Timeout: applicationConfig.Telegram.RequestTimeout, Transport: outboundTransport},
		),
		tradingKeyVerification: exchange.NewBinanceTradingKeyVerificationProxy(
			applicationConfig.BinanceTrading.ApiBaseUrl,
			&http.Client{Timeout: applicationConfig.BinanceTrading.RequestTimeout, Transport: outboundTransport},
			systemClock,
		),
		contractOrder: exchange.NewBinanceContractOrderProxy(
			applicationConfig.AutoOrder.ContractApiBaseUrl,
			&http.Client{Timeout: applicationConfig.AutoOrder.RequestTimeout, Transport: outboundTransport},
			systemClock,
		),
		assistant: assistant.NewClaudeAssistantProxy(
			applicationConfig.Assistant.ApiKey,
			applicationConfig.Assistant.Model,
			applicationConfig.Assistant.Effort,
			applicationConfig.Assistant.BaseUrl,
			applicationConfig.Assistant.ResponseTimeout,
			&http.Client{Transport: outboundTransport},
		),
	}, nil
}
