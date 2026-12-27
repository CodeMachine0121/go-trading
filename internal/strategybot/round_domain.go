package strategybot

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// StrategyBotRoundDomain is one round of a bot, before it is known what the round comes to.
type StrategyBotRoundDomain struct {
	bot StrategyBotDto
}

func NewStrategyBotRoundDomain(bot StrategyBotDto) StrategyBotRoundDomain {
	return StrategyBotRoundDomain{bot: bot}
}

// Deadline is the shorter of the bot's trigger interval and the ceiling, so a round never spans more than one of its own intervals.
func (roundDomain StrategyBotRoundDomain) Deadline(ceiling time.Duration) time.Duration {
	triggerInterval := time.Duration(roundDomain.bot.TriggerIntervalMinutes) * time.Minute
	if triggerInterval > 0 && triggerInterval < ceiling {
		return triggerInterval
	}

	return ceiling
}

// WatchedSymbolRounds are the rounds of the symbols that take part, in the bot's order: while running, all but those halted on their own; a round pressed by hand on a stopped bot tries every symbol, so the owner can see whether a fix worked.
func (roundDomain StrategyBotRoundDomain) WatchedSymbolRounds() []StrategyBotWatchedSymbolRoundDomain {
	isRunning := StrategyBotRunStateVo(roundDomain.bot.RunState) == StrategyBotRunning
	watchedSymbolRounds := make([]StrategyBotWatchedSymbolRoundDomain, 0, len(roundDomain.bot.WatchedSymbols))
	for _, watchedSymbolDto := range roundDomain.bot.WatchedSymbols {
		if !isRunning || StrategyBotHaltReasonVo(watchedSymbolDto.HaltReason) == StrategyBotHaltNone {
			watchedSymbolRounds = append(watchedSymbolRounds,
				NewStrategyBotWatchedSymbolRoundDomain(roundDomain.bot, watchedSymbolDto))
		}
	}

	return watchedSymbolRounds
}

// StrategyBotWatchedSymbolRoundDomain is one round of a bot on one of the symbols it watches.
type StrategyBotWatchedSymbolRoundDomain struct {
	bot           StrategyBotDto
	watchedSymbol StrategyBotWatchedSymbolDto
	market        StrategyBotMarketDomain
}

func NewStrategyBotWatchedSymbolRoundDomain(
	bot StrategyBotDto, watchedSymbol StrategyBotWatchedSymbolDto,
) StrategyBotWatchedSymbolRoundDomain {
	return StrategyBotWatchedSymbolRoundDomain{
		bot: bot, watchedSymbol: watchedSymbol,
		market: NewStrategyBotMarketDomain(bot.MarketDataKind, bot.ContractTradingMode),
	}
}

func (roundDomain StrategyBotWatchedSymbolRoundDomain) Symbol() string {
	return roundDomain.watchedSymbol.Symbol
}

// LastSentSignal is what the symbol's last message said, blank when none was sent since the bot started.
func (roundDomain StrategyBotWatchedSymbolRoundDomain) LastSentSignal() string {
	return roundDomain.watchedSymbol.LastSentSignal
}

func (roundDomain StrategyBotWatchedSymbolRoundDomain) IsOnContract() bool {
	return roundDomain.market.IsContract()
}

// Subject opens every log line about this round.
func (roundDomain StrategyBotWatchedSymbolRoundDomain) Subject() string {
	return fmt.Sprintf("strategy bot %d on %s", roundDomain.bot.ID, roundDomain.watchedSymbol.Symbol)
}

// RequireCurrentMarket refuses a contract round whose market data has stopped arriving; Failed reads the refusal as a skipped round.
func (roundDomain StrategyBotWatchedSymbolRoundDomain) RequireCurrentMarket(
	reference StrategyBotReferencePriceDto, now time.Time,
) error {
	return roundDomain.market.RequireCurrentMarket(reference.Time, reference.Known, now)
}

// Failed is what the round comes to when something it needs could not be had.
func (roundDomain StrategyBotWatchedSymbolRoundDomain) Failed(roundError error) StrategyBotWatchedSymbolRoundOutcomeDto {
	return NewStrategyBotRoundFailureDomain(roundError).ToOutcomeDto(roundDomain.watchedSymbol.Symbol)
}

// Skipped changes nothing but when the bot is next due.
func (roundDomain StrategyBotWatchedSymbolRoundDomain) Skipped() StrategyBotWatchedSymbolRoundOutcomeDto {
	return StrategyBotWatchedSymbolRoundOutcomeDto{Symbol: roundDomain.watchedSymbol.Symbol, Kind: strategyBotRoundSkipped}
}

// Decide holds the buy and sell conditions against what every source said, with no I/O, so it can be replayed over history; it fails on a stored condition no one can read.
func (roundDomain StrategyBotWatchedSymbolRoundDomain) Decide(
	tradingStrategyDto tradingstrategy.TradingStrategyDto, sourceSignals []StrategyBotSourceSignalDto,
) (StrategyBotRoundDecisionDomain, error) {
	declaredLabels := make([]string, 0, len(tradingStrategyDto.SignalSources))
	for _, signalSource := range tradingStrategyDto.SignalSources {
		declaredLabels = append(declaredLabels, signalSource.Label)
	}

	buyCondition, buyError := tradingstrategy.NewTradingStrategyConditionDomain(
		tradingStrategyDto.BuyCondition, declaredLabels)
	if buyError != nil {
		return StrategyBotRoundDecisionDomain{}, buyError
	}

	sellCondition, sellError := tradingstrategy.NewTradingStrategyConditionDomain(
		tradingStrategyDto.SellCondition, declaredLabels)
	if sellError != nil {
		return StrategyBotRoundDecisionDomain{}, sellError
	}

	signalsByLabel := make(map[string]position.SignalVo, len(sourceSignals))
	for _, sourceSignal := range sourceSignals {
		signalsByLabel[sourceSignal.Label] = position.SignalVo(sourceSignal.Signal)
	}

	return StrategyBotRoundDecisionDomain{
		bot: roundDomain.bot, watchedSymbol: roundDomain.watchedSymbol, sourceSignals: sourceSignals,
		verdict: tradingstrategy.NewStrategyBotVerdictDomain(
			buyCondition.Holds(signalsByLabel), sellCondition.Holds(signalsByLabel), roundDomain.watchedSymbol.LastSentSignal),
		notifications: NewStrategyBotNotificationDomain(roundDomain.bot.Notifications),
	}, nil
}

// StrategyBotRoundDecisionDomain is what a round concluded on one watched symbol, and what it has to say about it.
type StrategyBotRoundDecisionDomain struct {
	bot           StrategyBotDto
	watchedSymbol StrategyBotWatchedSymbolDto
	sourceSignals []StrategyBotSourceSignalDto
	verdict       tradingstrategy.StrategyBotVerdictDomain
	notifications StrategyBotNotificationDomain
}

// DecidesANewSignal is a signal other than the last one sent, whether or not its message is wanted.
func (decisionDomain StrategyBotRoundDecisionDomain) DecidesANewSignal() bool {
	return decisionDomain.verdict.ShouldSend()
}

func (decisionDomain StrategyBotRoundDecisionDomain) Verdict() tradingstrategy.StrategyBotVerdictVo {
	return decisionDomain.verdict.Verdict()
}

// SpeaksReturnToHold sends the one-off message saying the symbol is back to holding.
func (decisionDomain StrategyBotRoundDecisionDomain) SpeaksReturnToHold() bool {
	return decisionDomain.verdict.ReturnsToHoldFrom(decisionDomain.watchedSymbol.LastOpinion) &&
		decisionDomain.notifications.NotifiesHold()
}

// ToConcludedOutcomeDto is a round with no new signal: at most it says the symbol is back to holding.
func (decisionDomain StrategyBotRoundDecisionDomain) ToConcludedOutcomeDto() StrategyBotWatchedSymbolRoundOutcomeDto {
	outcomeDto := decisionDomain.outcomeDto()
	if decisionDomain.SpeaksReturnToHold() {
		outcomeDto.Round = decisionDomain.roundDto()
		outcomeDto.Round.ReturnsToHold = true
		outcomeDto.HasMessage = true
	}

	return outcomeDto
}

// ToRoundDto is the round with everything a suggested position is worked out from.
func (decisionDomain StrategyBotRoundDecisionDomain) ToRoundDto(reference StrategyBotReferencePriceDto) StrategyBotRoundDto {
	roundDto := decisionDomain.roundDto()
	roundDto.ReferencePrice, roundDto.ReferenceTime, roundDto.HasReference = reference.Price, reference.Time, reference.Known
	// From the bot, not the rules: capital and risk tolerance differ per bot sharing one strategy.
	roundDto.PositionPlanSettings = decisionDomain.bot.PositionPlan
	roundDto.AllocationPercentage = decisionDomain.watchedSymbol.AllocationPercentage

	return roundDto
}

// ToSuggestingOutcomeDto is a round with a new signal: it carries the message to queue, the position it suggests, what a contract round would do with real money and, with a journal link, the reference price the link prefills.
// The signal is decided, and acted on, whether or not its message is wanted.
func (decisionDomain StrategyBotRoundDecisionDomain) ToSuggestingOutcomeDto(
	suggestedRound StrategyBotRoundDto,
) StrategyBotWatchedSymbolRoundOutcomeDto {
	signal, hasSignal := decisionDomain.verdict.Signal()

	outcomeDto := decisionDomain.outcomeDto()
	outcomeDto.SentSignal = outcomeDto.Verdict
	outcomeDto.Round = suggestedRound
	outcomeDto.HasMessage = hasSignal && decisionDomain.notifications.NotifiesSignal(signal)
	outcomeDto.PositionPlan, outcomeDto.HasPositionPlan = suggestedRound.PositionPlan, suggestedRound.HasPositionPlan
	outcomeDto.AutoOrderIntent, outcomeDto.HasAutoOrderIntent = NewContractAutoOrderIntentDomain(suggestedRound).ToDto()

	if suggestedRound.JournalLinkIdentifier != "" {
		outcomeDto.JournalLinkIdentifier = suggestedRound.JournalLinkIdentifier
		outcomeDto.ReferencePrice = decimal.NullDecimal{Decimal: suggestedRound.ReferencePrice, Valid: suggestedRound.HasReference}
	}

	return outcomeDto
}

func (decisionDomain StrategyBotRoundDecisionDomain) outcomeDto() StrategyBotWatchedSymbolRoundOutcomeDto {
	return StrategyBotWatchedSymbolRoundOutcomeDto{
		Symbol:      decisionDomain.watchedSymbol.Symbol,
		Kind:        strategyBotRoundConcluded,
		Verdict:     string(decisionDomain.verdict.Verdict()),
		Conflicting: decisionDomain.verdict.IsConflicting(),
		Opinion:     string(decisionDomain.verdict.Opinion()),
	}
}

func (decisionDomain StrategyBotRoundDecisionDomain) roundDto() StrategyBotRoundDto {
	return StrategyBotRoundDto{
		BotName:             decisionDomain.bot.Name,
		Symbol:              decisionDomain.watchedSymbol.Symbol,
		MarketDataKind:      decisionDomain.bot.MarketDataKind,
		ContractTradingMode: decisionDomain.bot.ContractTradingMode,
		Verdict:             string(decisionDomain.verdict.Verdict()),
		SourceSignals:       decisionDomain.sourceSignals,
	}
}
