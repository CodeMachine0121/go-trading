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

// KCandleContractFollowUseCase keeps one live follow per perpetual contract, apart from the spot registry because spot and perpetual BTCUSDT are different markets.
// It has no roster (contracts never close and have no follow ceiling) and never stores closed candles, since only the scheduled round reads all four readings.
type KCandleContractFollowUseCase struct {
	contractTradingSymbols IContractTradingSymbolReader
	now                    func() time.Time
	registry               *kCandleFollowRegistry
	feed                   *kCandleFollowFeed
}

func NewKCandleContractFollowUseCase(
	liveMarketDataProxy ILiveMarketDataProxy,
	contractTradingSymbols IContractTradingSymbolReader,
	now func() time.Time,
	updateIntervalCeiling time.Duration,
	quietTimeout time.Duration,
	maximumRetryDelay time.Duration,
) *KCandleContractFollowUseCase {
	kCandleContractFollowUseCase := &KCandleContractFollowUseCase{
		contractTradingSymbols: contractTradingSymbols,
		now:                    now,
		// A zero last-sent time lets the first forming candle go out immediately instead of after a whole ceiling.
		registry: newKCandleFollowRegistry(updateIntervalCeiling, func() time.Time { return time.Time{} }),
	}
	kCandleContractFollowUseCase.feed = newKCandleFollowFeed(
		"contract", liveMarketDataProxy, now, quietTimeout, maximumRetryDelay,
		kCandleContractFollowUseCase.report)

	return kCandleContractFollowUseCase
}

// WatchKCandleContracts joins the viewer to the contract's live follow; only watchlisted contracts are served because closed candles are stored only by the watchlist round.
// Watch status is checked once on arrival, and the returned channel closes when the viewer's context ends or the live follow stops.
func (kCandleContractFollowUseCase *KCandleContractFollowUseCase) WatchKCandleContracts(
	executionContext context.Context, symbol string,
) (<-chan KCandleFollowUpdateDto, error) {
	contractSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(symbol))
	if symbolError != nil {
		return nil, fmt.Errorf("%w: %w", contractkcandle.ErrKCandleContractValidation, symbolError)
	}

	contractTradingSymbol, isRegistered, findError := kCandleContractFollowUseCase.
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

	return kCandleContractFollowUseCase.registry.watch(
		executionContext, contractSymbol.Value(), market.MarketCrypto, kCandleContractFollowUseCase.feed)
}

// Stop ends every follow and closes all viewers' updates; viewers arriving afterwards are turned away.
func (kCandleContractFollowUseCase *KCandleContractFollowUseCase) Stop() {
	kCandleContractFollowUseCase.registry.stop()
}

func (kCandleContractFollowUseCase *KCandleContractFollowUseCase) FollowedSymbolCount() int {
	return kCandleContractFollowUseCase.registry.followedSymbolCount()
}

// report throttles each candle; closed ones are not stored here because the scheduled round stores them with all four readings.
func (kCandleContractFollowUseCase *KCandleContractFollowUseCase) report(
	follow *kCandleFollowSymbol, liveKCandle LiveKCandleVo,
) {
	follow.pass(liveKCandle, kCandleContractFollowUseCase.now())
}
