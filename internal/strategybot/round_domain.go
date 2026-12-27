package strategybot

import (
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/position"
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
