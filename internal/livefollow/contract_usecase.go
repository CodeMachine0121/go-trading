package livefollow

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// KCandleContractFollowService keeps one live follow per perpetual contract, apart from the spot registry because spot and perpetual BTCUSDT are different markets.
// It has no roster (contracts never close and have no follow ceiling) and never stores closed candles, since only the scheduled round reads all four readings.
type KCandleContractFollowService struct {
	contractTradingSymbols IContractTradingSymbolReader
	now                    func() time.Time
	registry               *kCandleFollowRegistry
	feed                   *kCandleFollowFeed
}

func NewKCandleContractFollowService(
	liveMarketDataProxy ILiveMarketDataProxy,
	contractTradingSymbols IContractTradingSymbolReader,
	now func() time.Time,
	updateIntervalCeiling time.Duration,
	quietTimeout time.Duration,
	maximumRetryDelay time.Duration,
) *KCandleContractFollowService {
	kCandleContractFollowService := &KCandleContractFollowService{
		contractTradingSymbols: contractTradingSymbols,
		now:                    now,
		// A zero last-sent time lets the first forming candle go out immediately instead of after a whole ceiling.
		registry: newKCandleFollowRegistry(updateIntervalCeiling, func() time.Time { return time.Time{} }),
	}
	kCandleContractFollowService.feed = newKCandleFollowFeed(
		"contract", liveMarketDataProxy, now, quietTimeout, maximumRetryDelay,
		kCandleContractFollowService.report)

	return kCandleContractFollowService
}

// WatchKCandleContracts joins the viewer to the contract's live follow; only watchlisted contracts are served because closed candles are stored only by the watchlist round.
// Watch status is checked once on arrival, and the returned channel closes when the viewer's context ends or the service stops.
func (kCandleContractFollowService *KCandleContractFollowService) WatchKCandleContracts(
	executionContext context.Context, symbol string,
) (<-chan KCandleFollowUpdateDto, error) {
	contractSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(symbol))
	if symbolError != nil {
		return nil, fmt.Errorf("%w: %w", contractkcandle.ErrKCandleContractValidation, symbolError)
	}

	contractTradingSymbol, isRegistered, findError := kCandleContractFollowService.
		contractTradingSymbols.FindBySymbol(executionContext, contractSymbol.Value())
	if findError != nil {
		return nil, findError
	}

	if !isRegistered {
		return nil, fmt.Errorf("%w: 找不到這個合約標的 %s", tradingsymbol.ErrTradingSymbolNotRegistered, contractSymbol.Value())
	}

	if !contractTradingSymbol.IsWatched {
		return nil, ContractTradingSymbolNotWatched(contractSymbol.Value())
	}

	return kCandleContractFollowService.registry.watch(
		executionContext, contractSymbol.Value(), market.MarketCrypto, kCandleContractFollowService.feed)
}

// Stop ends every follow and closes all viewers' updates; viewers arriving afterwards are turned away.
func (kCandleContractFollowService *KCandleContractFollowService) Stop() {
	kCandleContractFollowService.registry.stop()
}

func (kCandleContractFollowService *KCandleContractFollowService) FollowedSymbolCount() int {
	return kCandleContractFollowService.registry.followedSymbolCount()
}

// report throttles each candle; closed ones are not stored here because the scheduled round stores them with all four readings.
func (kCandleContractFollowService *KCandleContractFollowService) report(
	follow *kCandleFollowSymbol, liveKCandle LiveKCandleVo,
) {
	follow.pass(liveKCandle, kCandleContractFollowService.now())
}

type KCandleContractFollowApplication struct {
	kCandleContractFollowService *KCandleContractFollowService
}

func NewKCandleContractFollowApplication(
	kCandleContractFollowService *KCandleContractFollowService,
) *KCandleContractFollowApplication {
	return &KCandleContractFollowApplication{kCandleContractFollowService: kCandleContractFollowService}
}

// WatchKCandleContracts streams one contract's updates until ctx is cancelled.
func (kCandleContractFollowApplication *KCandleContractFollowApplication) WatchKCandleContracts(
	executionContext context.Context, symbol string,
) (<-chan KCandleFollowUpdateDto, error) {
	return kCandleContractFollowApplication.kCandleContractFollowService.WatchKCandleContracts(
		executionContext, symbol)
}

func (kCandleContractFollowApplication *KCandleContractFollowApplication) Stop() {
	kCandleContractFollowApplication.kCandleContractFollowService.Stop()
}
