package strategybot

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=strategybot -self_package=github.com/CodeMachine0121/go-trading/internal/strategybot -mock_names=IStrategyBotRepository=MockStrategyBotRepository,IStrategyBotRunRecordRepository=MockStrategyBotRunRecordRepository,IJournalLinkOfferer=MockJournalLinkOfferer,IContractTradingSymbolReader=MockContractTradingSymbolReader,ITransactionRepository=MockTransactionRepository

// IStrategyBotRepository stores bots together with their watched symbols, which have no meaning apart from the bot; every read brings the watched symbols along, in the order they were added.
// UpdateRunState is separate from Save so a finishing round can only touch run-state columns.
type IStrategyBotRepository interface {
	// Save writes the bot's settings and makes its watched symbols the given list in one call: symbols kept keep their state, new ones start blank, dropped ones are deleted.
	Save(executionContext context.Context, bot StrategyBot) (StrategyBot, error)

	// FindOne maps storage not-found to the domain's not-found error.
	FindOne(executionContext context.Context, id uint) (StrategyBot, error)

	FindAllByOwner(executionContext context.Context, ownerID uint) ([]StrategyBot, error)

	// FindAllByTradingStrategy returns every bot using the strategy regardless of owner or state, in one read so both running-bot and any-bot refusals see the same moment.
	FindAllByTradingStrategy(
		executionContext context.Context, tradingStrategyID uint,
	) ([]StrategyBot, error)

	// FindAllByStrategyScript returns every bot whose trading strategy has a signal source naming the script, regardless of owner or state, so a rewrite sees running and idle references at the same moment.
	FindAllByStrategyScript(
		executionContext context.Context, strategyScriptID uint,
	) ([]StrategyBot, error)

	// Delete removes the watched symbols and history by cascade.
	Delete(executionContext context.Context, id uint) error

	// UpdateRunState writes only run state, next due time and halt reason, and each watched symbol's last signal, conflict flag and halt reason.
	UpdateRunState(executionContext context.Context, bot StrategyBot) error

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
	) ([]StrategyBot, error)

	// ClaimOne claims one bot regardless of its run state; false means another replica's claim is still live at moment.
	ClaimOne(
		executionContext context.Context, id uint, claimant string, moment time.Time, claimedUntil time.Time,
	) (bool, error)

	// FindOneLocked reads the bot and holds it against other writers until the surrounding transaction ends; outside one it is a plain read.
	FindOneLocked(executionContext context.Context, id uint) (StrategyBot, error)

	// ForgetSentSignal clears one watched symbol's last sent signal only while it still comes from the round due at roundDueAt.
	ForgetSentSignal(executionContext context.Context, id uint, symbol string, roundDueAt time.Time) error

	// ReleaseRoundClaim frees the bot only when claimant still holds it, so a late finisher never frees a newer claim.
	ReleaseRoundClaim(executionContext context.Context, id uint, claimant string) error
}

// IStrategyBotRunRecordRepository has its own repository because run history is read independently of the bot.
type IStrategyBotRunRecordRepository interface {
	// Append numbers the record across all the bot's symbols, trims the record's symbol beyond its retention window in one operation, and returns the record's number.
	Append(executionContext context.Context, writeDto StrategyBotRunRecordWriteDto) (int, error)

	// FindLatestByBot returns newest first, only the given symbol's when one is given.
	FindLatestByBot(
		executionContext context.Context, strategyBotID uint, symbol string,
	) ([]StrategyBotRunRecord, error)

	// FindByJournalLinkIdentifier answers false for a blank identifier or a round no longer remembered.
	FindByJournalLinkIdentifier(
		executionContext context.Context, journalLinkIdentifier string,
	) (StrategyBotRunRecord, bool, error)
}

// IJournalLinkOfferer invites a round's reader to record the trade it suggests.
type IJournalLinkOfferer interface {
	// OfferJournalLink returns the round with its journal link, or unchanged when it suggests nothing to record or no link can be made.
	OfferJournalLink(round StrategyBotRoundDto) StrategyBotRoundDto
}

// IContractTradingSymbolReader tells a contract bot what the venue allows for its contracts.
type IContractTradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the contract.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error)
}

// ITransactionRepository makes writes to several repositories land together or not at all; the work receives a context that carries the transaction, and only repositories reading it take part.
type ITransactionRepository interface {
	// Atomically runs work in one transaction, rolled back when work returns an error; inside another, it joins that one.
	Atomically(executionContext context.Context, work func(transactionContext context.Context) error) error
}
