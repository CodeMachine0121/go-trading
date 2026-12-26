package strategybot

import (
	"errors"
	"fmt"
)

// ErrStrategyBotValidation is the single sentinel for every bot rule violation; the wrapped message names the rule.
var ErrStrategyBotValidation = errors.New("strategy bot validation failed")

// ErrStrategyBotNotFound also covers bots owned by someone else so identifiers can't be probed for existence.
var ErrStrategyBotNotFound = errors.New("strategy bot not found")

func StrategyBotNotFound(id uint) error {
	return fmt.Errorf("%w: 找不到識別碼為 %d 的策略機器人", ErrStrategyBotNotFound, id)
}

// ErrStrategyBotNameConflict is scoped to one owner; other owners may reuse a name.
var ErrStrategyBotNameConflict = errors.New("strategy bot name already in use")

// ErrStrategyBotRunning refuses edits mid-run so every round uses a well-defined version of the bot.
var ErrStrategyBotRunning = errors.New("strategy bot is running")

var ErrStrategyBotDeliveryNotConfigured = errors.New("strategy bot delivery not configured")

// ErrStrategyBotRunningLimitReached never stops another bot to make room.
var ErrStrategyBotRunningLimitReached = errors.New("strategy bot running limit reached")

// ErrStrategyBotAlreadyRunningARound refuses rather than queues a manual round, since a queued one would re-read the same candles.
var ErrStrategyBotAlreadyRunningARound = errors.New("strategy bot is already running a round")

// StrategyBotAlreadyRunningARound names no identifier because the caller is already looking at the bot.
func StrategyBotAlreadyRunningARound() error {
	return fmt.Errorf(
		"%w: 這台機器人正在跑一輪，等它跑完再試一次", ErrStrategyBotAlreadyRunningARound)
}

// ErrStrategyBotMarketDataStale means a contract's candles stopped arriving (e.g. it left the watchlist); the round is skipped rather than halting the bot.
var ErrStrategyBotMarketDataStale = errors.New("strategy bot market data stale")

// ErrStrategyBotAutoOrderKeyNotConfigured refuses switching auto order on before a Binance trading key is stored; switching off is never refused.
var ErrStrategyBotAutoOrderKeyNotConfigured = errors.New("strategy bot auto order needs a binance trading key")

// ErrStrategyBotAutoOrderMarketNotCovered means the stored key may not trade the bot's kind of market.
var ErrStrategyBotAutoOrderMarketNotCovered = errors.New("strategy bot auto order market not covered")

// ErrStrategyBotAutoOrderKeyChanged means the key was replaced or removed while the switch was being turned on; retrying re-checks against the current key.
var ErrStrategyBotAutoOrderKeyChanged = errors.New("strategy bot auto order key changed meanwhile")

// ErrStrategyBotAutoOrderEntryOutstanding refuses deleting a bot whose entry order still rests at the venue: with the bot gone nothing would cancel or guard it.
var ErrStrategyBotAutoOrderEntryOutstanding = errors.New("strategy bot has an entry order outstanding")

func StrategyBotAutoOrderEntryOutstanding() error {
	return fmt.Errorf("%w: 這台機器人還有一張進場單掛在幣安上，請先關掉自動下單，等它撤單後再刪除",
		ErrStrategyBotAutoOrderEntryOutstanding)
}

// ErrStrategyBotWatchedSymbolHoldsPosition refuses removing a watched symbol that still holds what auto orders opened.
var ErrStrategyBotWatchedSymbolHoldsPosition = errors.New("strategy bot watched symbol holds a position")

// ErrStrategyBotWatchedSymbolAutoOrderOutstanding refuses removing a watched symbol whose auto order is not yet done.
var ErrStrategyBotWatchedSymbolAutoOrderOutstanding = errors.New("strategy bot watched symbol has an auto order outstanding")

// ErrStrategyBotTradingDirectionAutoOrderOn refuses a new trading direction while auto orders are on; switching them off is web-only, so a plugin can never turn a bot trading real money around.
var ErrStrategyBotTradingDirectionAutoOrderOn = errors.New("strategy bot trading direction changed while auto orders are on")

// ErrStrategyBotHaltReasonUnknown means a message was given up for a reason that halts no bot; it is logged, never answered.
var ErrStrategyBotHaltReasonUnknown = errors.New("no strategy bot halts for this reason")
