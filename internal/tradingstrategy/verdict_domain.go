package tradingstrategy

import (
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// StrategyBotVerdictDomain is one round's conclusion and whether to send it; comparing against the last signal sent (not concluded) means repeated conclusions send once and quiet rounds never displace it.
type StrategyBotVerdictDomain struct {
	verdict        StrategyBotVerdictVo
	lastSentSignal position.SignalVo
}

// NewStrategyBotVerdictDomain treats both conditions holding as a conflict rather than picking a side.
func NewStrategyBotVerdictDomain(
	buyConditionHolds bool, sellConditionHolds bool, lastSentSignal string,
) StrategyBotVerdictDomain {
	verdict := StrategyBotVerdictNone

	switch {
	case buyConditionHolds && sellConditionHolds:
		verdict = StrategyBotVerdictConflict
	case buyConditionHolds:
		verdict = StrategyBotVerdictBuy
	case sellConditionHolds:
		verdict = StrategyBotVerdictSell
	}

	return StrategyBotVerdictDomain{
		verdict:        verdict,
		lastSentSignal: position.SignalVo(lastSentSignal),
	}
}

func (strategyBotVerdictDomain StrategyBotVerdictDomain) Verdict() StrategyBotVerdictVo {
	return strategyBotVerdictDomain.verdict
}

// IsConflicting is not a halt; the mark clears on the next non-conflicting round.
func (strategyBotVerdictDomain StrategyBotVerdictDomain) IsConflicting() bool {
	return strategyBotVerdictDomain.verdict == StrategyBotVerdictConflict
}

// Signal reports no signal for conflict and quiet rounds.
func (strategyBotVerdictDomain StrategyBotVerdictDomain) Signal() (position.SignalVo, bool) {
	switch strategyBotVerdictDomain.verdict {
	case StrategyBotVerdictBuy:
		return position.SignalBuy, true
	case StrategyBotVerdictSell:
		return position.SignalSell, true
	default:
		return "", false
	}
}

// ShouldSend suppresses repeats of the last sent signal; an empty last signal (after a start) guarantees the first conclusion is sent.
func (strategyBotVerdictDomain StrategyBotVerdictDomain) ShouldSend() bool {
	signal, hasSignal := strategyBotVerdictDomain.Signal()

	return hasSignal && signal != strategyBotVerdictDomain.lastSentSignal
}

// Opinion is the buy, sell or hold this round concluded; a conflict has none, so it never breaks a run of holds.
func (strategyBotVerdictDomain StrategyBotVerdictDomain) Opinion() position.SignalVo {
	switch strategyBotVerdictDomain.verdict {
	case StrategyBotVerdictBuy:
		return position.SignalBuy
	case StrategyBotVerdictSell:
		return position.SignalSell
	case StrategyBotVerdictNone:
		return position.SignalHold
	default:
		return ""
	}
}

// ReturnsToHoldFrom tells a hold that follows anything but a hold, including nothing at all since a start.
func (strategyBotVerdictDomain StrategyBotVerdictDomain) ReturnsToHoldFrom(lastOpinion string) bool {
	return strategyBotVerdictDomain.verdict == StrategyBotVerdictNone && position.SignalVo(lastOpinion) != position.SignalHold
}
