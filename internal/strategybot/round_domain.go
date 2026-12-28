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
func (s StrategyBotRoundDomain) Deadline(ceiling time.Duration) time.Duration {
	triggerInterval := time.Duration(s.bot.TriggerIntervalMinutes) * time.Minute
	if triggerInterval > 0 && triggerInterval < ceiling {
		return triggerInterval
	}

	return ceiling
}

// WatchedSymbolRounds are the rounds of the symbols that take part, in the bot's order: while running, all but those halted on their own; a round pressed by hand on a stopped bot tries every symbol, so the owner can see whether a fix worked.
func (s StrategyBotRoundDomain) WatchedSymbolRounds() []StrategyBotWatchedSymbolRoundDomain {
	isRunning := StrategyBotRunStateVo(s.bot.RunState) == StrategyBotRunning
	watchedSymbolRounds := make([]StrategyBotWatchedSymbolRoundDomain, 0, len(s.bot.WatchedSymbols))
	for _, watchedSymbolDto := range s.bot.WatchedSymbols {
		if !isRunning || StrategyBotHaltReasonVo(watchedSymbolDto.HaltReason) == StrategyBotHaltNone {
			watchedSymbolRounds = append(watchedSymbolRounds,
				NewStrategyBotWatchedSymbolRoundDomain(s.bot, watchedSymbolDto))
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

func (s StrategyBotWatchedSymbolRoundDomain) Symbol() string {
	return s.watchedSymbol.Symbol
}

// LastSentSignal is what the symbol's last message said, blank when none was sent since the bot started.
func (s StrategyBotWatchedSymbolRoundDomain) LastSentSignal() string {
	return s.watchedSymbol.LastSentSignal
}

func (s StrategyBotWatchedSymbolRoundDomain) IsOnContract() bool {
	return s.market.IsContract()
}

// Subject opens every log line about this round.
func (s StrategyBotWatchedSymbolRoundDomain) Subject() string {
	return fmt.Sprintf("strategy bot %d on %s", s.bot.ID, s.watchedSymbol.Symbol)
}

// CheckCurrentMarket refuses a contract round whose market data has stopped arriving; Failed reads the refusal as a skipped round.
func (s StrategyBotWatchedSymbolRoundDomain) CheckCurrentMarket(
	reference StrategyBotReferencePriceDto, now time.Time,
) error {
	return s.market.CheckCurrentMarket(reference.Time, reference.IsKnown, now)
}

// Failed is what the round comes to when something it needs could not be had.
func (s StrategyBotWatchedSymbolRoundDomain) Failed(roundError error) StrategyBotWatchedSymbolRoundOutcomeDto {
	return NewStrategyBotRoundFailureDomain(roundError).ToOutcomeDto(s.watchedSymbol.Symbol)
}

// Skipped changes nothing but when the bot is next due.
func (s StrategyBotWatchedSymbolRoundDomain) Skipped() StrategyBotWatchedSymbolRoundOutcomeDto {
	return StrategyBotWatchedSymbolRoundOutcomeDto{Symbol: s.watchedSymbol.Symbol, Kind: strategyBotRoundSkipped}
}

// Decide holds the buy and sell conditions against what every source said, with no I/O, so it can be replayed over history; it fails on a stored condition no one can read.
func (s StrategyBotWatchedSymbolRoundDomain) Decide(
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
		bot: s.bot, watchedSymbol: s.watchedSymbol, sourceSignals: sourceSignals,
		verdict: tradingstrategy.NewStrategyBotVerdictDomain(
			buyCondition.Holds(signalsByLabel), sellCondition.Holds(signalsByLabel), s.watchedSymbol.LastSentSignal),
		notifications: NewStrategyBotNotificationDomain(s.bot.Notifications),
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
func (s StrategyBotRoundDecisionDomain) DecidesANewSignal() bool {
	return s.verdict.ShouldSend()
}

func (s StrategyBotRoundDecisionDomain) Verdict() tradingstrategy.StrategyBotVerdictVo {
	return s.verdict.Verdict()
}

// SpeaksReturnToHold sends the one-off message saying the symbol is back to holding.
func (s StrategyBotRoundDecisionDomain) SpeaksReturnToHold() bool {
	return s.verdict.ReturnsToHoldFrom(s.watchedSymbol.LastOpinion) &&
		s.notifications.NotifiesHold()
}

// ToConcludedOutcomeDto is a round with no new signal: at most it says the symbol is back to holding.
func (s StrategyBotRoundDecisionDomain) ToConcludedOutcomeDto() StrategyBotWatchedSymbolRoundOutcomeDto {
	outcomeDto := s.outcomeDto()
	if s.SpeaksReturnToHold() {
		outcomeDto.Round = s.roundDto()
		outcomeDto.Round.ReturnsToHold = true
		outcomeDto.HasMessage = true
	}

	return outcomeDto
}

// ToRoundDto is the round with everything a suggested position is worked out from.
func (s StrategyBotRoundDecisionDomain) ToRoundDto(reference StrategyBotReferencePriceDto) StrategyBotRoundDto {
	roundDto := s.roundDto()
	roundDto.ReferencePrice, roundDto.ReferenceTime, roundDto.HasReference = reference.Price, reference.Time, reference.IsKnown
	// From the bot, not the rules: capital and risk tolerance differ per bot sharing one strategy.
	roundDto.PositionPlanSettings = s.bot.PositionPlan
	roundDto.AllocationPercentage = s.watchedSymbol.AllocationPercentage

	return roundDto
}

// ToSuggestingOutcomeDto is a round with a new signal: it carries the message to queue, the position it suggests, what a contract round would do with real money and, with a journal link, the reference price the link prefills.
// The signal is decided, and acted on, whether or not its message is wanted.
func (s StrategyBotRoundDecisionDomain) ToSuggestingOutcomeDto(
	suggestedRound StrategyBotRoundDto,
) StrategyBotWatchedSymbolRoundOutcomeDto {
	signal, hasSignal := s.verdict.Signal()

	outcomeDto := s.outcomeDto()
	outcomeDto.SentSignal = outcomeDto.Verdict
	outcomeDto.Round = suggestedRound
	outcomeDto.HasMessage = hasSignal && s.notifications.NotifiesSignal(signal)
	outcomeDto.PositionPlan, outcomeDto.HasPositionPlan = suggestedRound.PositionPlan, suggestedRound.HasPositionPlan
	outcomeDto.AutoOrderIntent, outcomeDto.HasAutoOrderIntent = NewContractAutoOrderIntentDomain(suggestedRound).ToDto()

	if suggestedRound.JournalLinkIdentifier != "" {
		outcomeDto.JournalLinkIdentifier = suggestedRound.JournalLinkIdentifier
		outcomeDto.ReferencePrice = decimal.NullDecimal{Decimal: suggestedRound.ReferencePrice, Valid: suggestedRound.HasReference}
	}

	return outcomeDto
}

func (s StrategyBotRoundDecisionDomain) outcomeDto() StrategyBotWatchedSymbolRoundOutcomeDto {
	return StrategyBotWatchedSymbolRoundOutcomeDto{
		Symbol:      s.watchedSymbol.Symbol,
		Kind:        strategyBotRoundConcluded,
		Verdict:     string(s.verdict.Verdict()),
		Conflicting: s.verdict.IsConflicting(),
		Opinion:     string(s.verdict.Opinion()),
	}
}

func (s StrategyBotRoundDecisionDomain) roundDto() StrategyBotRoundDto {
	return StrategyBotRoundDto{
		BotName:             s.bot.Name,
		Symbol:              s.watchedSymbol.Symbol,
		MarketDataKind:      s.bot.MarketDataKind,
		ContractTradingMode: s.bot.ContractTradingMode,
		Verdict:             string(s.verdict.Verdict()),
		SourceSignals:       s.sourceSignals,
	}
}
