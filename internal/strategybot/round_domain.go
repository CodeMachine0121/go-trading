package strategybot

import (
	"errors"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// StrategyBotRoundFailureDomain decides whether a failed round on one watched symbol skips (retrying could succeed), halts that symbol alone (it can't, and the cause may lie in that symbol's market) or halts the whole bot (it can't on any symbol); unrecognised failures skip because halting is the destructive answer.
type StrategyBotRoundFailureDomain struct {
	haltReason StrategyBotHaltReasonVo
	// haltsOnlyTheWatchedSymbol marks a failure that a script can meet on one market's data and not another's.
	haltsOnlyTheWatchedSymbol bool
}

func NewStrategyBotRoundFailureDomain(roundError error) StrategyBotRoundFailureDomain {
	switch {
	// Unpublished and deleted scripts share one reason so it doesn't reveal whether someone else's script exists.
	// A script that is not the bot owner's reads the same: a bot never runs someone else's rules.
	case errors.Is(roundError, strategyscript.ErrStrategyScriptNotFound),
		errors.Is(roundError, strategyscript.ErrStrategyScriptNotPublished),
		errors.Is(roundError, strategyscript.ErrStrategyScriptNotYours),
		// A script switched to the chart, or holding a usage no one can read, is as unusable as a missing one until its owner switches it back.
		errors.Is(roundError, strategyscript.ErrStrategyScriptUsageNotCalculation),
		errors.Is(roundError, strategyscript.ErrStrategyScriptValidation):
		return StrategyBotRoundFailureDomain{haltReason: StrategyBotHaltStrategyScriptUnavailable}

	case errors.Is(roundError, tradingstrategy.ErrTradingStrategyNotFound):
		return StrategyBotRoundFailureDomain{
			haltReason: StrategyBotHaltTradingStrategyUnavailable}

	case errors.Is(roundError, strategyscript.ErrIndicatorScriptFailed),
		errors.Is(roundError, strategyscript.ErrIndicatorParameterNotDeclared):
		return StrategyBotRoundFailureDomain{haltReason: StrategyBotHaltScriptFailed, haltsOnlyTheWatchedSymbol: true}

	// Halted rather than skipped, both for reaching past 31 days and for too many price levels: a price step too fine for the symbol would otherwise skip every round without the owner ever hearing why. A source not answering or not ready in time skips.
	case errors.Is(roundError, contractorderflow.ErrContractOrderFlowRefused):
		return StrategyBotRoundFailureDomain{haltReason: StrategyBotHaltOrderFlowRefused, haltsOnlyTheWatchedSymbol: true}

	default:
		return StrategyBotRoundFailureDomain{haltReason: StrategyBotHaltNone}
	}
}

// ToOutcomeDto hands out the combined outcome for the symbol so callers can't pair a halt with no reason.
func (strategyBotRoundFailureDomain StrategyBotRoundFailureDomain) ToOutcomeDto(
	symbol string,
) StrategyBotWatchedSymbolRoundOutcomeDto {
	switch {
	case strategyBotRoundFailureDomain.haltReason == StrategyBotHaltNone:
		return StrategyBotWatchedSymbolRoundOutcomeDto{Symbol: symbol, Kind: strategyBotRoundSkipped}
	case strategyBotRoundFailureDomain.haltsOnlyTheWatchedSymbol:
		return StrategyBotWatchedSymbolRoundOutcomeDto{
			Symbol: symbol, Kind: strategyBotRoundWatchedSymbolHalted,
			HaltReason: string(strategyBotRoundFailureDomain.haltReason),
		}
	default:
		return StrategyBotWatchedSymbolRoundOutcomeDto{
			Symbol: symbol, Kind: strategyBotRoundHalted,
			HaltReason: string(strategyBotRoundFailureDomain.haltReason),
		}
	}
}

// HaltReason is empty for a failure that only skips; halting is derived from it so the two can't disagree.
func (strategyBotRoundFailureDomain StrategyBotRoundFailureDomain) HaltReason() StrategyBotHaltReasonVo {
	return strategyBotRoundFailureDomain.haltReason
}

// StrategyBotRoundOutcomeDomain is one whole round across the bot's watched symbols, booked in one call so no exit path can forget to reschedule the bot.
type StrategyBotRoundOutcomeDomain struct {
	watchedSymbolOutcomes []StrategyBotWatchedSymbolRoundOutcomeDomain
}

func NewStrategyBotRoundOutcomeDomain(outcomeDto StrategyBotRoundOutcomeDto) StrategyBotRoundOutcomeDomain {
	watchedSymbolOutcomes := make([]StrategyBotWatchedSymbolRoundOutcomeDomain, 0, len(outcomeDto.WatchedSymbolOutcomes))
	for _, watchedSymbolOutcomeDto := range outcomeDto.WatchedSymbolOutcomes {
		watchedSymbolOutcomes = append(watchedSymbolOutcomes,
			NewStrategyBotWatchedSymbolRoundOutcomeDomain(watchedSymbolOutcomeDto))
	}

	return StrategyBotRoundOutcomeDomain{watchedSymbolOutcomes: watchedSymbolOutcomes}
}

// ApplyTo writes every symbol's outcome onto the bot and returns the record to store with the reason this round halted the whole bot, empty when it did not.
// A failure every symbol would meet halts the bot at once; otherwise the bot halts only once no watched symbol is left, for the last reason a symbol halted this round, so a one-symbol bot halts exactly as before.
func (roundOutcome StrategyBotRoundOutcomeDomain) ApplyTo(
	runStateDomain StrategyBotRunStateDomain, dueAt time.Time, now time.Time,
) (StrategyBot, StrategyBotHaltReasonVo) {
	botHaltReason := StrategyBotHaltNone
	lastWatchedSymbolHaltReason := StrategyBotHaltNone

	for _, watchedSymbolOutcome := range roundOutcome.watchedSymbolOutcomes {
		runStateDomain = watchedSymbolOutcome.ApplyTo(runStateDomain, dueAt)

		if watchedSymbolOutcome.HaltsTheBot() {
			botHaltReason = watchedSymbolOutcome.HaltReason()
		}
		if watchedSymbolOutcome.HaltsTheWatchedSymbol() {
			lastWatchedSymbolHaltReason = watchedSymbolOutcome.HaltReason()
		}
	}

	if botHaltReason == StrategyBotHaltNone &&
		lastWatchedSymbolHaltReason != StrategyBotHaltNone && runStateDomain.AllWatchedSymbolsHalted() {
		botHaltReason = lastWatchedSymbolHaltReason
	}

	if botHaltReason != StrategyBotHaltNone {
		return runStateDomain.Halt(botHaltReason, now), botHaltReason
	}

	return runStateDomain.Rescheduled(now), StrategyBotHaltNone
}
