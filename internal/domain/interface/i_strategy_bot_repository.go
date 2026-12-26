package _interface

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
)

//go:generate go tool mockgen -source=i_strategy_bot_repository.go -destination=mocks/mock_i_strategy_bot_repository.go -package=mocks

// IStrategyBotRepository stores bots together with their watched symbols, which have no meaning apart from the bot; every read brings the watched symbols along, in the order they were added.
// UpdateRunState is separate from Save so a finishing round can only touch run-state columns.
type IStrategyBotRepository interface {
	// Save writes the bot's settings and makes its watched symbols the given list in one call: symbols kept keep their state, new ones start blank, dropped ones are deleted.
	Save(executionContext context.Context, bot strategybot.StrategyBot) (strategybot.StrategyBot, error)

	// FindOne maps storage not-found to the domain's not-found error.
	FindOne(executionContext context.Context, id uint) (strategybot.StrategyBot, error)

	FindAllByOwner(executionContext context.Context, ownerID uint) ([]strategybot.StrategyBot, error)

	// FindAllByTradingStrategy returns every bot using the strategy regardless of owner or state, in one read so both running-bot and any-bot refusals see the same moment.
	FindAllByTradingStrategy(
		executionContext context.Context, tradingStrategyID uint,
	) ([]strategybot.StrategyBot, error)

	// FindAllByStrategyScript returns every bot whose trading strategy has a signal source naming the script, regardless of owner or state, so a rewrite sees running and idle references at the same moment.
	FindAllByStrategyScript(
		executionContext context.Context, strategyScriptID uint,
	) ([]strategybot.StrategyBot, error)

	// Delete removes the watched symbols and history by cascade.
	Delete(executionContext context.Context, id uint) error

	// UpdateRunState writes only run state, next due time and halt reason, and each watched symbol's last signal, conflict flag and halt reason.
	UpdateRunState(executionContext context.Context, bot strategybot.StrategyBot) error

	CountRunningByOwner(executionContext context.Context, ownerID uint) (int, error)

	// EnableAutoOrder switches auto order on only while the owner's trading key is still the one configured at binanceTradingKeyConfiguredAt, holding that key row against replacement or removal until done; otherwise ErrStrategyBotAutoOrderKeyChanged.
	EnableAutoOrder(
		executionContext context.Context, id uint, ownerID uint, binanceTradingKeyConfiguredAt time.Time,
	) error

	DisableAutoOrder(executionContext context.Context, id uint) error

	// DisableAutoOrderByOwner switches auto order off on the owner's bots of the given market data kinds, or on all of them when none is given; it takes part in a surrounding transaction.
	DisableAutoOrderByOwner(executionContext context.Context, ownerID uint, marketDataKinds []string) error

	// UpdateAutoOrderPosition writes only the auto-order position of one watched symbol and takes part in a surrounding transaction.
	UpdateAutoOrderPosition(
		executionContext context.Context, id uint, symbol string, position autoorder.AutoOrderPositionVo,
	) error

	// ClaimDue claims for claimant, until claimedUntil, up to limit running bots due at or before moment that no other replica holds a live claim on, oldest due first; rows another replica is claiming at this instant are skipped, never waited for.
	ClaimDue(
		executionContext context.Context, moment time.Time, limit int, claimant string, claimedUntil time.Time,
	) ([]strategybot.StrategyBot, error)

	// ClaimOne claims one bot regardless of its run state; false means another replica's claim is still live at moment.
	ClaimOne(
		executionContext context.Context, id uint, claimant string, moment time.Time, claimedUntil time.Time,
	) (bool, error)

	// FindOneLocked reads the bot and holds it against other writers until the surrounding transaction ends; outside one it is a plain read.
	FindOneLocked(executionContext context.Context, id uint) (strategybot.StrategyBot, error)

	// ForgetSentSignal clears one watched symbol's last sent signal only while it still comes from the round due at roundDueAt.
	ForgetSentSignal(executionContext context.Context, id uint, symbol string, roundDueAt time.Time) error

	// ReleaseRoundClaim frees the bot only when claimant still holds it, so a late finisher never frees a newer claim.
	ReleaseRoundClaim(executionContext context.Context, id uint, claimant string) error
}
