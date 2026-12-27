package strategybot

import (
	"context"
	"log"
	"sync"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// roundPlayer works out what a round of a bot comes to on every watched symbol that takes part, without writing anything;
// failures are outcomes too, already classified by the failure model.
type roundPlayer struct {
	tradingStrategyUseCase      *tradingstrategy.TradingStrategyUseCase
	strategyScriptAccessUseCase *strategyscript.StrategyScriptAccessUseCase
	watchedSymbolRoundPlayer    watchedSymbolRoundPlayer
}

func (player roundPlayer) play(executionContext context.Context, botDto StrategyBotDto) StrategyBotRoundOutcomeDto {
	watchedSymbolRounds := NewStrategyBotRoundDomain(botDto).WatchedSymbolRounds()
	watchedSymbolOutcomes := make([]StrategyBotWatchedSymbolRoundOutcomeDto, len(watchedSymbolRounds))

	// The rules and their scripts are read once per round, as the bot's owner, so every symbol follows the same version and edits apply on the next round.
	// A trading strategy gone is nearly unreachable since deleting a followed one is refused, but like a script gone it halts rather than skips, so the bot does not silently report itself as running.
	tradingStrategyDto, rulesError := player.tradingStrategyUseCase.GetTradingStrategy(
		executionContext, botDto.OwnerID, botDto.TradingStrategyID)
	rules := StrategyBotRulesDto{
		TradingStrategy: tradingStrategyDto,
		Scripts:         make([]strategyscript.RunnableStrategyScriptDto, len(tradingStrategyDto.SignalSources)),
	}
	for index := 0; rulesError == nil && index < len(rules.Scripts); index++ {
		rules.Scripts[index], rulesError = player.strategyScriptAccessUseCase.ResolveOwnedCalculationScript(
			executionContext, botDto.OwnerID, tradingStrategyDto.SignalSources[index].StrategyScriptID)
	}
	if rulesError != nil {
		log.Printf("strategy bot %d: round could not read its rules: %v", botDto.ID, rulesError)

		for index, watchedSymbolRound := range watchedSymbolRounds {
			watchedSymbolOutcomes[index] = watchedSymbolRound.Failed(rulesError)
		}

		return StrategyBotRoundOutcomeDto{WatchedSymbolOutcomes: watchedSymbolOutcomes}
	}

	// Symbols run side by side within the round's one deadline; each lands in its own slot, so the bot's order is kept.
	waitGroup := sync.WaitGroup{}
	for index, watchedSymbolRound := range watchedSymbolRounds {
		waitGroup.Go(func() {
			watchedSymbolOutcomes[index] = player.watchedSymbolRoundPlayer.play(executionContext, watchedSymbolRound, rules)
		})
	}
	waitGroup.Wait()

	return StrategyBotRoundOutcomeDto{WatchedSymbolOutcomes: watchedSymbolOutcomes}
}
