package strategybot

import (
	"context"
	"log"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// watchedSymbolRoundPlayer works out what a round comes to on one watched symbol, without writing anything; spot and contract
// bots share one path and differ only in how the market is read.
type watchedSymbolRoundPlayer struct {
	kCandleUseCase         *kcandle.KCandleUseCase
	contractKCandleUseCase *contractkcandle.ContractKCandleUseCase
	signalReader           signalReader
	positionSuggester      positionSuggester
	now                    func() time.Time
}

// play logs every round that says nothing, because the history records "hold" whether it failed or concluded nothing.
func (player watchedSymbolRoundPlayer) play(
	executionContext context.Context, round StrategyBotWatchedSymbolRoundDomain, rules StrategyBotRulesDto,
) StrategyBotWatchedSymbolRoundOutcomeDto {
	// A contract's newest candle is read up front: it is both the staleness check (contracts trade round the clock) and the
	// reference price; spot markets close, so a spot round reads it only for its price.
	reference := StrategyBotReferencePriceDto{}
	if round.IsOnContract() {
		newestCandle, hasNewestCandle, candleError := player.contractKCandleUseCase.GetLatestContractKCandle(
			executionContext, round.Symbol())
		if candleError == nil && hasNewestCandle {
			reference = StrategyBotReferencePriceDto{Price: newestCandle.Close, Time: newestCandle.OpenTime, IsKnown: true}
		}

		if staleError := round.CheckCurrentMarket(reference, player.now()); staleError != nil {
			log.Printf("%s: round skipped: %v", round.Subject(), staleError)

			return round.Failed(staleError)
		}
	}

	sourceSignals, signalsError := player.signalReader.read(executionContext, round, rules)
	if signalsError != nil {
		log.Printf("%s: round could not read its signals: %v", round.Subject(), signalsError)

		return round.Failed(signalsError)
	}

	decision, decideError := round.Decide(rules.TradingStrategy, sourceSignals)
	if decideError != nil {
		log.Printf("%s: round could not read its conditions: %v", round.Subject(), decideError)

		// An unreadable stored condition waits rather than halts: stopping is reserved for failures a person can correct.
		return round.Skipped()
	}

	if !decision.DecidesANewSignal() {
		if !decision.SpeaksReturnToHold() {
			log.Printf("%s: round concluded %q and said nothing (last sent %q)",
				round.Subject(), decision.Verdict(), round.LastSentSignal())
		}

		return decision.ToConcludedOutcomeDto()
	}

	// A price that cannot be read still yields a message, since the conclusion matters more than the price.
	if !round.IsOnContract() {
		newestCandle, hasNewestCandle, candleError := player.kCandleUseCase.GetLatestKCandle(executionContext, round.Symbol())
		if candleError == nil && hasNewestCandle {
			reference = StrategyBotReferencePriceDto{Price: newestCandle.Close, Time: newestCandle.OpenTime, IsKnown: true}
		}
	}

	// A bot deleted or restarted meanwhile is caught when the round is booked in, before anything is queued.
	return decision.ToSuggestingOutcomeDto(player.positionSuggester.suggest(executionContext, decision.ToRoundDto(reference)))
}
