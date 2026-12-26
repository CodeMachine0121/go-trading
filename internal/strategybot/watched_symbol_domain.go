package strategybot

import (
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// StrategyBotWatchedSymbolDomain is one watched symbol's own state transitions; each method returns the whole record so a transition can't be half-applied.
type StrategyBotWatchedSymbolDomain struct {
	watchedSymbol StrategyBotWatchedSymbol
}

func NewStrategyBotWatchedSymbolDomain(watchedSymbol StrategyBotWatchedSymbol) StrategyBotWatchedSymbolDomain {
	return StrategyBotWatchedSymbolDomain{watchedSymbol: watchedSymbol}
}

func (watchedSymbolDomain StrategyBotWatchedSymbolDomain) Symbol() string {
	return watchedSymbolDomain.watchedSymbol.Symbol
}

// IsHalted is a symbol the system stopped watching on its own; rounds pass it by until the bot is started again.
func (watchedSymbolDomain StrategyBotWatchedSymbolDomain) IsHalted() bool {
	return StrategyBotHaltReasonVo(watchedSymbolDomain.watchedSymbol.HaltReason) != StrategyBotHaltNone
}

// RequireRemovable refuses dropping a symbol that still holds what auto orders opened, or has an auto order not yet done: once dropped, nothing would close or guard it.
func (watchedSymbolDomain StrategyBotWatchedSymbolDomain) RequireRemovable(hasUnsettledAutoOrder bool) error {
	direction := position.TargetPositionVo(watchedSymbolDomain.watchedSymbol.AutoOrderPositionDirection)
	if direction != "" && direction != position.TargetPositionFlat {
		return fmt.Errorf("%w: %s 還有機器人持倉，要先讓它空手才能移除",
			ErrStrategyBotWatchedSymbolHoldsPosition, watchedSymbolDomain.watchedSymbol.Symbol)
	}

	if hasUnsettledAutoOrder {
		return fmt.Errorf("%w: %s 還有沒做完的自動下單，要等它做完才能移除",
			ErrStrategyBotWatchedSymbolAutoOrderOutstanding, watchedSymbolDomain.watchedSymbol.Symbol)
	}

	return nil
}

// RequireFlatForDirectionChange refuses a new trading direction while this symbol holds what auto orders opened or has an auto order not yet done: the new direction could leave it with nothing that closes it.
func (watchedSymbolDomain StrategyBotWatchedSymbolDomain) RequireFlatForDirectionChange(hasUnsettledAutoOrder bool) error {
	direction := position.TargetPositionVo(watchedSymbolDomain.watchedSymbol.AutoOrderPositionDirection)
	if direction != "" && direction != position.TargetPositionFlat {
		return fmt.Errorf("%w: %s 還有機器人持倉，要先讓它空手才能改交易方向",
			ErrStrategyBotWatchedSymbolHoldsPosition, watchedSymbolDomain.watchedSymbol.Symbol)
	}

	if hasUnsettledAutoOrder {
		return fmt.Errorf("%w: %s 還有沒做完的自動下單，要等它做完才能改交易方向",
			ErrStrategyBotWatchedSymbolAutoOrderOutstanding, watchedSymbolDomain.watchedSymbol.Symbol)
	}

	return nil
}

// Concluded moves the last sent signal, with the round that said it, only when the round queued a message; a symbol that concluded is no longer halted, which only a round pressed by hand on a stopped bot can show, since a running bot passes halted symbols by.
func (watchedSymbolDomain StrategyBotWatchedSymbolDomain) Concluded(
	dueAt time.Time, sentSignal position.SignalVo, opinion position.SignalVo, conflicting bool,
) StrategyBotWatchedSymbol {
	concludedSymbol := watchedSymbolDomain.watchedSymbol
	concludedSymbol.Conflicting = conflicting
	concludedSymbol.HaltReason = string(StrategyBotHaltNone)

	// A conflict has no opinion, so it leaves a run of holds unbroken.
	if opinion != "" {
		concludedSymbol.LastOpinion = string(opinion)
	}

	if sentSignal != "" {
		dueAtUtc := dueAt.UTC()
		concludedSymbol.LastSentSignal = string(sentSignal)
		concludedSymbol.LastSentRoundDueAt = &dueAtUtc
	}

	return concludedSymbol
}

func (watchedSymbolDomain StrategyBotWatchedSymbolDomain) Halted(
	haltReason StrategyBotHaltReasonVo,
) StrategyBotWatchedSymbol {
	haltedSymbol := watchedSymbolDomain.watchedSymbol
	haltedSymbol.HaltReason = string(haltReason)

	return haltedSymbol
}

// ClearedForStart forgets what was said and why the symbol halted, so the first conclusion after a start is always sent; what auto orders opened stays.
func (watchedSymbolDomain StrategyBotWatchedSymbolDomain) ClearedForStart() StrategyBotWatchedSymbol {
	clearedSymbol := watchedSymbolDomain.watchedSymbol
	clearedSymbol.LastSentSignal = ""
	clearedSymbol.LastOpinion = ""
	clearedSymbol.LastSentRoundDueAt = nil
	clearedSymbol.Conflicting = false
	clearedSymbol.HaltReason = string(StrategyBotHaltNone)

	return clearedSymbol
}

// Watched symbol round outcome kinds as carried on the application-layer DTO.
const (
	strategyBotRoundSkipped             = "skipped"
	strategyBotRoundHalted              = "halted"
	strategyBotRoundWatchedSymbolHalted = "watchedSymbolHalted"
	strategyBotRoundConcluded           = "concluded"
)

// StrategyBotWatchedSymbolRoundOutcomeDomain is what one round came to on one watched symbol: skipped, halting the whole bot, halting this symbol alone, or concluded.
type StrategyBotWatchedSymbolRoundOutcomeDomain struct {
	symbol      string
	kind        string
	haltReason  StrategyBotHaltReasonVo
	verdict     tradingstrategy.StrategyBotVerdictVo
	sentSignal  position.SignalVo
	opinion     position.SignalVo
	conflicting bool
}

// NewStrategyBotWatchedSymbolRoundOutcomeDomain reads unrecognised kinds, and halts without a reason, as skipped, the harmless reading.
func NewStrategyBotWatchedSymbolRoundOutcomeDomain(
	outcomeDto StrategyBotWatchedSymbolRoundOutcomeDto,
) StrategyBotWatchedSymbolRoundOutcomeDomain {
	outcome := StrategyBotWatchedSymbolRoundOutcomeDomain{symbol: outcomeDto.Symbol, kind: strategyBotRoundSkipped}

	switch outcomeDto.Kind {
	case strategyBotRoundHalted, strategyBotRoundWatchedSymbolHalted:
		if StrategyBotHaltReasonVo(outcomeDto.HaltReason) != StrategyBotHaltNone {
			outcome.kind = outcomeDto.Kind
			outcome.haltReason = StrategyBotHaltReasonVo(outcomeDto.HaltReason)
		}
	case strategyBotRoundConcluded:
		outcome.kind = strategyBotRoundConcluded
		outcome.verdict = tradingstrategy.StrategyBotVerdictVo(outcomeDto.Verdict)
		outcome.sentSignal = position.SignalVo(outcomeDto.SentSignal)
		outcome.opinion = position.SignalVo(outcomeDto.Opinion)
		outcome.conflicting = outcomeDto.Conflicting
	}

	return outcome
}

// HaltsTheBot is a failure every symbol would meet alike, so the whole bot stops.
func (outcome StrategyBotWatchedSymbolRoundOutcomeDomain) HaltsTheBot() bool {
	return outcome.kind == strategyBotRoundHalted
}

// HaltsTheWatchedSymbol is a failure of this symbol alone; the bot keeps running its other symbols.
func (outcome StrategyBotWatchedSymbolRoundOutcomeDomain) HaltsTheWatchedSymbol() bool {
	return outcome.kind == strategyBotRoundWatchedSymbolHalted
}

func (outcome StrategyBotWatchedSymbolRoundOutcomeDomain) HaltReason() StrategyBotHaltReasonVo {
	return outcome.haltReason
}

// RecordedResult comes from the verdict, not the sent signal, and keeps conflict distinct from hold because a conflicted symbol needs its owner to change a condition.
func (outcome StrategyBotWatchedSymbolRoundOutcomeDomain) RecordedResult() StrategyBotRoundResultVo {
	switch outcome.verdict {
	case tradingstrategy.StrategyBotVerdictBuy:
		return StrategyBotRoundResultBuy
	case tradingstrategy.StrategyBotVerdictSell:
		return StrategyBotRoundResultSell
	case tradingstrategy.StrategyBotVerdictConflict:
		return StrategyBotRoundResultConflict
	default:
		return StrategyBotRoundResultHold
	}
}

// ApplyTo writes a concluded or symbol-halting outcome onto the bot's watched symbol; a skip, a bot-wide halt or a symbol the bot no longer watches changes nothing here.
func (outcome StrategyBotWatchedSymbolRoundOutcomeDomain) ApplyTo(
	runStateDomain StrategyBotRunStateDomain, dueAt time.Time,
) StrategyBotRunStateDomain {
	watchedSymbol, isWatched := runStateDomain.WatchedSymbol(outcome.symbol)
	if !isWatched {
		return runStateDomain
	}

	switch outcome.kind {
	case strategyBotRoundWatchedSymbolHalted:
		return runStateDomain.WithWatchedSymbol(watchedSymbol.Halted(outcome.haltReason))
	case strategyBotRoundConcluded:
		return runStateDomain.WithWatchedSymbol(
			watchedSymbol.Concluded(dueAt, outcome.sentSignal, outcome.opinion, outcome.conflicting))
	default:
		return runStateDomain
	}
}

// MessageSignal is what a queued round message speaks of: the decided signal, or hold for a return to holding.
func (outcome StrategyBotWatchedSymbolRoundOutcomeDomain) MessageSignal() position.SignalVo {
	if outcome.sentSignal == "" && outcome.opinion == position.SignalHold {
		return position.SignalHold
	}

	return outcome.sentSignal
}
