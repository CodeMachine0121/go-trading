package main

import (
	"fmt"
	"net/http"
	"os"

	"github.com/CodeMachine0121/go-trading/internal/config"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/claude"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/exchange"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/fugle"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/marketdata"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/marketrouting"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/security"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/telegram"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/yaegi"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/livefollow"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// proxies holds one proxy per outside resource, so every feature that uses a venue spends the same allowance.
type proxies struct {
	accessToken      *security.CachingAccessTokenProxy
	passwordProof    *security.BcryptPasswordProofProxy
	refreshToken     *security.RandomRefreshTokenProxy
	opaqueIdentifier *security.RandomOpaqueIdentifierProxy
	secretSeal       *security.AesSecretSealProxy

	marketData     *marketrouting.MarketRoutedMarketDataProxy
	symbolLookup   *marketrouting.MarketRoutedSymbolLookupProxy
	liveMarketData *marketrouting.MarketRoutedLiveMarketDataProxy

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

	telegramMessage        *telegram.TelegramMessageDeliveryProxy
	tradingKeyVerification *exchange.BinanceTradingKeyVerificationProxy
	contractOrder          *exchange.BinanceContractOrderProxy
	assistant              *claude.ClaudeAssistantProxy
}

// indicatorScriptProxies runs the scripts of one workload, over spot and over contract candles.
type indicatorScriptProxies struct {
	spot     *yaegi.YaegiIndicatorScriptProxy
	contract *yaegi.YaegiContractIndicatorScriptProxy
}

// newIndicatorScriptProxies takes the isolation by value: only the copy gets the workload.
func newIndicatorScriptProxies(
	isolation yaegi.IndicatorScriptIsolation, workload yaegi.IndicatorScriptWorkload,
) indicatorScriptProxies {
	isolation.Workload = workload

	return indicatorScriptProxies{
		spot:     yaegi.NewYaegiIndicatorScriptProxy(isolation),
		contract: yaegi.NewYaegiContractIndicatorScriptProxy(isolation),
	}
}

// newProxies refuses when the program cannot find its own binary, without which no script can run.
func newProxies(
	applicationConfig config.ApplicationConfig,
	accessTokens *security.CachingAccessTokenProxy,
) (proxies, error) {
	// Each script runs in this binary re-launched as a memory-capped worker, so a runaway script
	// kills only its compartment.
	serverExecutable, executableError := os.Executable()
	if executableError != nil {
		return proxies{}, fmt.Errorf("failed to locate the server binary for script compartments: %w", executableError)
	}
	scriptIsolation := yaegi.IndicatorScriptIsolation{
		WorkerCommand:    []string{serverExecutable, yaegi.IndicatorScriptWorkerCommand},
		ExecutionTimeout: applicationConfig.IndicatorScriptTimeout,
		MemoryLimitBytes: applicationConfig.IndicatorScriptMemoryLimitBytes,
		CompartmentSlots: yaegi.NewIndicatorScriptCompartmentSlots(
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
		accessToken:      accessTokens,
		passwordProof:    security.NewBcryptPasswordProofProxy(),
		refreshToken:     security.NewRandomRefreshTokenProxy(),
		opaqueIdentifier: security.NewRandomOpaqueIdentifierProxy(),
		secretSeal:       security.NewAesSecretSealProxy(applicationConfig.Secrets.SealKey),

		marketData: marketrouting.NewMarketRoutedMarketDataProxy(
			map[market.MarketVo]kcandle.IMarketDataProxy{
				market.MarketCrypto: marketdata.NewBinanceMarketDataProxy(
					ingestion.MarketDataBaseUrl, ingestion.MarketDataRequestTimeout, venuePacers.crypto),
				market.MarketTaiwanStock: fugle.NewFugleMarketDataProxy(
					taiwanStock.IntradayCandlesUrl,
					taiwanStock.HistoricalCandlesUrl,
					taiwanStock.ApiKey,
					// 給市場本身而不是時段，讓它能跳過窗口中間的休市日。
					market.NewMarketCatalogDomain(applicationConfig.MarketRules).MarketOf(string(market.MarketTaiwanStock)),
					currentTime,
					taiwanStock.RequestTimeout,
					venuePacers.taiwanStock,
				),
			}),
		symbolLookup: marketrouting.NewMarketRoutedSymbolLookupProxy(
			map[market.MarketVo]tradingsymbol.ISymbolLookupProxy{
				market.MarketCrypto: marketdata.NewBinanceSymbolLookupProxy(
					ingestion.SymbolCatalogUrl, ingestion.MarketDataRequestTimeout, venuePacers.crypto),
				market.MarketTaiwanStock: fugle.NewFugleSymbolLookupProxy(
					taiwanStock.TickerUrl, taiwanStock.ApiKey, taiwanStock.RequestTimeout, venuePacers.taiwanStock),
			}),
		liveMarketData: marketrouting.NewMarketRoutedLiveMarketDataProxy(
			map[market.MarketVo]livefollow.ILiveMarketDataProxy{
				market.MarketCrypto: marketdata.NewBinanceLiveMarketDataProxy(liveFollow.MarketDataStreamUrl),
				// Same venue and pacer as stored history, so live and stored figures agree and share one allowance.
				market.MarketTaiwanStock: fugle.NewFugleIntradayLiveMarketDataProxy(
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
			currentTime,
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
			currentTime,
		),

		interactiveScripts: newIndicatorScriptProxies(scriptIsolation, yaegi.InteractiveIndicatorScriptWorkload),
		backgroundBatchScripts: newIndicatorScriptProxies(
			scriptIsolation, yaegi.BackgroundBatchIndicatorScriptWorkload),
		strategyBotScripts: newIndicatorScriptProxies(scriptIsolation, yaegi.StrategyBotIndicatorScriptWorkload),

		telegramMessage: telegram.NewTelegramMessageDeliveryProxy(
			applicationConfig.Telegram.ApiBaseUrl,
			&http.Client{Timeout: applicationConfig.Telegram.RequestTimeout, Transport: outboundTransport},
		),
		tradingKeyVerification: exchange.NewBinanceTradingKeyVerificationProxy(
			applicationConfig.BinanceTrading.ApiBaseUrl,
			&http.Client{Timeout: applicationConfig.BinanceTrading.RequestTimeout, Transport: outboundTransport},
			currentTime,
		),
		contractOrder: exchange.NewBinanceContractOrderProxy(
			applicationConfig.AutoOrder.ContractApiBaseUrl,
			&http.Client{Timeout: applicationConfig.AutoOrder.RequestTimeout, Transport: outboundTransport},
			currentTime,
		),
		assistant: claude.NewClaudeAssistantProxy(
			applicationConfig.Assistant.ApiKey,
			applicationConfig.Assistant.Model,
			applicationConfig.Assistant.Effort,
			applicationConfig.Assistant.BaseUrl,
			applicationConfig.Assistant.ResponseTimeout,
			&http.Client{Transport: outboundTransport},
		),
	}, nil
}
