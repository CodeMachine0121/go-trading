package domains

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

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
	haltReason  vo.StrategyBotHaltReasonVo
	verdict     tradingstrategy.StrategyBotVerdictVo
	sentSignal  position.SignalVo
	opinion     position.SignalVo
	conflicting bool
}

// NewStrategyBotWatchedSymbolRoundOutcomeDomain reads unrecognised kinds, and halts without a reason, as skipped, the harmless reading.
func NewStrategyBotWatchedSymbolRoundOutcomeDomain(
	outcomeDto dto.StrategyBotWatchedSymbolRoundOutcomeDto,
) StrategyBotWatchedSymbolRoundOutcomeDomain {
	outcome := StrategyBotWatchedSymbolRoundOutcomeDomain{symbol: outcomeDto.Symbol, kind: strategyBotRoundSkipped}

	switch outcomeDto.Kind {
	case strategyBotRoundHalted, strategyBotRoundWatchedSymbolHalted:
		if vo.StrategyBotHaltReasonVo(outcomeDto.HaltReason) != vo.StrategyBotHaltNone {
			outcome.kind = outcomeDto.Kind
			outcome.haltReason = vo.StrategyBotHaltReasonVo(outcomeDto.HaltReason)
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

func (outcome StrategyBotWatchedSymbolRoundOutcomeDomain) HaltReason() vo.StrategyBotHaltReasonVo {
	return outcome.haltReason
}

// RecordedResult comes from the verdict, not the sent signal, and keeps conflict distinct from hold because a conflicted symbol needs its owner to change a condition.
func (outcome StrategyBotWatchedSymbolRoundOutcomeDomain) RecordedResult() vo.StrategyBotRoundResultVo {
	switch outcome.verdict {
	case tradingstrategy.StrategyBotVerdictBuy:
		return vo.StrategyBotRoundResultBuy
	case tradingstrategy.StrategyBotVerdictSell:
		return vo.StrategyBotRoundResultSell
	case tradingstrategy.StrategyBotVerdictConflict:
		return vo.StrategyBotRoundResultConflict
	default:
		return vo.StrategyBotRoundResultHold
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
