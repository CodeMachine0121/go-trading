package livefollow

import (
	"context"
	"fmt"
	"strings"
	"sync"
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
	updateIntervalCeiling  time.Duration
	feed                   *kCandleFollowFeed

	mutex   sync.Mutex
	follows map[string]*kCandleFollowSymbol
	// channels holds one line per follow, keyed like the spot registry so a channel value always names the same line.
	channels map[string]*kCandleFollowChannel
	stopped  bool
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
		updateIntervalCeiling:  updateIntervalCeiling,
		follows:                make(map[string]*kCandleFollowSymbol),
		channels:               make(map[string]*kCandleFollowChannel),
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

	kCandleContractFollowService.mutex.Lock()

	if kCandleContractFollowService.stopped {
		kCandleContractFollowService.mutex.Unlock()

		return nil, ErrKCandleFollowStopped
	}

	follow, isFollowing := kCandleContractFollowService.follows[contractSymbol.Value()]
	if !isFollowing {
		// A zero last-sent time lets the first forming candle go out immediately instead of after a whole ceiling.
		follow = newKCandleFollowSymbol(contractSymbol.Value(), market.MarketCrypto, false,
			NewViewerUpdateThrottleDomain(
				kCandleContractFollowService.updateIntervalCeiling, time.Time{}))
		kCandleContractFollowService.follows[contractSymbol.Value()] = follow

		// The line outlives the requesting viewer, so it must not inherit their cancellable context.
		channel := tradingsymbol.NewLiveFollowChannelVo(market.MarketCrypto, []string{contractSymbol.Value()})
		channelContext, cancel := context.WithCancel(context.WithoutCancel(executionContext))
		openChannel := newKCandleFollowChannel(
			channel, map[string]*kCandleFollowSymbol{contractSymbol.Value(): follow}, cancel, false)
		kCandleContractFollowService.channels[channel.Key] = openChannel

		go kCandleContractFollowService.feed.keep(channelContext, openChannel)
	}

	viewerId, updates := follow.join()
	kCandleContractFollowService.mutex.Unlock()

	go func() {
		<-executionContext.Done()

		if departingChannel, isOpen := kCandleContractFollowService.leave(
			contractSymbol.Value(), viewerId); isOpen {
			departingChannel.cancel()
		}
	}()

	return updates, nil
}

// Stop ends every follow and closes all viewers' updates; viewers arriving afterwards are turned away.
func (kCandleContractFollowService *KCandleContractFollowService) Stop() {
	kCandleContractFollowService.mutex.Lock()
	if kCandleContractFollowService.stopped {
		kCandleContractFollowService.mutex.Unlock()

		return
	}
	kCandleContractFollowService.stopped = true

	stoppedChannels := make([]*kCandleFollowChannel, 0, len(kCandleContractFollowService.channels))
	for key, openChannel := range kCandleContractFollowService.channels {
		stoppedChannels = append(stoppedChannels, openChannel)
		delete(kCandleContractFollowService.channels, key)
	}
	stoppedFollows := make([]*kCandleFollowSymbol, 0, len(kCandleContractFollowService.follows))
	for _, follow := range kCandleContractFollowService.follows {
		stoppedFollows = append(stoppedFollows, follow)
	}
	clear(kCandleContractFollowService.follows)
	kCandleContractFollowService.mutex.Unlock()

	for _, openChannel := range stoppedChannels {
		openChannel.end()
	}
	for _, follow := range stoppedFollows {
		follow.end()
	}
}

func (kCandleContractFollowService *KCandleContractFollowService) FollowedSymbolCount() int {
	kCandleContractFollowService.mutex.Lock()
	defer kCandleContractFollowService.mutex.Unlock()

	return len(kCandleContractFollowService.follows)
}

// leave removes a viewer and, if they were the last, removes the follow and returns its line for the caller to cancel outside the lock.
func (kCandleContractFollowService *KCandleContractFollowService) leave(
	symbol string, viewerId int,
) (*kCandleFollowChannel, bool) {
	kCandleContractFollowService.mutex.Lock()
	defer kCandleContractFollowService.mutex.Unlock()

	follow, isFollowing := kCandleContractFollowService.follows[symbol]
	if !isFollowing || !follow.leave(viewerId) {
		return nil, false
	}
	delete(kCandleContractFollowService.follows, symbol)

	channelKey := tradingsymbol.NewLiveFollowChannelVo(follow.market, []string{symbol}).Key
	departingChannel, isOpen := kCandleContractFollowService.channels[channelKey]
	if isOpen {
		delete(kCandleContractFollowService.channels, channelKey)
	}

	return departingChannel, isOpen
}

// report throttles each candle; closed ones are not stored here because the scheduled round stores them with all four readings.
func (kCandleContractFollowService *KCandleContractFollowService) report(
	_ context.Context, follow *kCandleFollowSymbol, liveKCandle LiveKCandleVo,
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
