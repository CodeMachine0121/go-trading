package strategybot

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
)

// StrategyBotRoundBookingDomain is one round being written onto its bot: the state the bot ends in, and what each
// watched symbol leaves behind.
type StrategyBotRoundBookingDomain struct {
	storedBot      StrategyBot
	endedBot       StrategyBot
	botHaltReason  StrategyBotHaltReasonVo
	symbolOutcomes []StrategyBotWatchedSymbolRoundOutcomeDto
	dueAt          time.Time
	ranAt          time.Time
}

// NewStrategyBotRoundBookingDomain takes the bot as it is stored now, not as it was when the round began.
func NewStrategyBotRoundBookingDomain(
	storedBot StrategyBot, outcomeDto StrategyBotRoundOutcomeDto, dueAt time.Time, ranAt time.Time,
) StrategyBotRoundBookingDomain {
	endedBot, botHaltReason := NewStrategyBotRoundOutcomeDomain(outcomeDto).ApplyTo(
		NewStrategyBotRunStateDomain(storedBot), dueAt, ranAt)

	return StrategyBotRoundBookingDomain{
		storedBot: storedBot, endedBot: endedBot, botHaltReason: botHaltReason,
		symbolOutcomes: outcomeDto.WatchedSymbolOutcomes, dueAt: dueAt, ranAt: ranAt,
	}
}

func (s StrategyBotRoundBookingDomain) EndedBot() StrategyBot {
	return s.endedBot
}

// WatchedSymbolBookings leaves out a symbol dropped from the bot while the round ran: it has nowhere to land.
func (s StrategyBotRoundBookingDomain) WatchedSymbolBookings() []StrategyBotWatchedSymbolRoundBookingDomain {
	watchedSymbolBookings := make([]StrategyBotWatchedSymbolRoundBookingDomain, 0, len(s.symbolOutcomes))
	for _, outcomeDto := range s.symbolOutcomes {
		if _, isWatched := s.storedBot.WatchedSymbol(outcomeDto.Symbol); isWatched {
			watchedSymbolBookings = append(watchedSymbolBookings, StrategyBotWatchedSymbolRoundBookingDomain{
				round: s, outcomeDto: outcomeDto,
				outcome: NewStrategyBotWatchedSymbolRoundOutcomeDomain(outcomeDto),
			})
		}
	}

	return watchedSymbolBookings
}

// StoppedMessage is said only when this round is what stopped the bot.
func (s StrategyBotRoundBookingDomain) StoppedMessage() (pendingmessage.PendingMessage, bool) {
	if s.botHaltReason == StrategyBotHaltNone {
		return pendingmessage.PendingMessage{}, false
	}

	return pendingmessage.NewLifecyclePendingMessageDomain(
		s.storedBot.ID, s.storedBot.OwnerID,
		NewStrategyBotLifecycleMessageDomain(
			s.endedBot.Name, s.endedBot.MarketDataKind,
			s.endedBot.Symbols(), s.botHaltReason).StoppedText(),
		s.ranAt).ToEntity(), true
}

// StrategyBotWatchedSymbolRoundBookingDomain is what one round leaves behind for one watched symbol.
type StrategyBotWatchedSymbolRoundBookingDomain struct {
	round      StrategyBotRoundBookingDomain
	outcomeDto StrategyBotWatchedSymbolRoundOutcomeDto
	outcome    StrategyBotWatchedSymbolRoundOutcomeDomain
}

// RunRecord is taken from the outcome because the bot's settings may have changed since the round was decided.
func (s StrategyBotWatchedSymbolRoundBookingDomain) RunRecord() StrategyBotRunRecordWriteDto {
	return StrategyBotRunRecordWriteDto{
		StrategyBotID:         s.round.storedBot.ID,
		Symbol:                s.outcomeDto.Symbol,
		RanAt:                 s.round.ranAt,
		Result:                string(s.outcome.RecordedResult()),
		PositionPlan:          s.outcomeDto.PositionPlan,
		HasPositionPlan:       s.outcomeDto.HasPositionPlan,
		ReferencePrice:        s.outcomeDto.ReferencePrice,
		JournalLinkIdentifier: s.outcomeDto.JournalLinkIdentifier,
	}
}

// RoundMessage is what the round has to say, if anything, naming its place in the bot's history.
func (s StrategyBotWatchedSymbolRoundBookingDomain) RoundMessage(
	runNumber int,
) (pendingmessage.PendingMessage, bool) {
	if !s.outcomeDto.HasMessage {
		return pendingmessage.PendingMessage{}, false
	}

	round := s.outcomeDto.Round
	round.RunNumber = runNumber
	storedBot := s.round.storedBot

	return pendingmessage.NewRoundPendingMessageDomain(pendingmessage.RoundMessageDto{
		StrategyBotID:   storedBot.ID,
		RecipientUserID: storedBot.OwnerID,
		Symbol:          s.outcomeDto.Symbol,
		RoundDueAt:      s.round.dueAt,
		Signal:          s.outcome.MessageSignal(),
		Text:            NewStrategyBotMessageDomain(round).Text(),
		TriggerInterval: time.Duration(storedBot.TriggerIntervalMinutes) * time.Minute,
	}, s.round.ranAt).ToEntity(), true
}

// AutoOrder is judged on the bot as stored now, not the round's snapshot: a bot stopped, or switched off, while the
// round ran sends nothing. Only a round that decided a new contract signal carries an intent, whether or not its
// message is wanted.
func (s StrategyBotWatchedSymbolRoundBookingDomain) AutoOrder(
	runNumber int,
) (autoorder.ContractAutoOrder, bool) {
	storedBot := s.round.storedBot
	if !s.outcomeDto.HasAutoOrderIntent || !storedBot.AutoOrderEnabled ||
		!NewStrategyBotRunStateDomain(storedBot).IsRunning() {
		return autoorder.ContractAutoOrder{}, false
	}

	return autoorder.NewQueuedContractAutoOrderDomain(
		storedBot.ToAutoOrderBotVo(s.outcomeDto.Symbol), s.round.dueAt, runNumber,
		s.outcomeDto.AutoOrderIntent, s.round.ranAt).ToEntity(), true
}

// HaltedMessage tells a symbol's own halt only while the other symbols carry on: a halted bot says it once for all, and
// a stopped bot has nothing carrying on.
func (s StrategyBotWatchedSymbolRoundBookingDomain) HaltedMessage() (pendingmessage.PendingMessage, bool) {
	storedBot := s.round.storedBot
	if !s.outcome.HaltsTheWatchedSymbol() || s.round.botHaltReason != StrategyBotHaltNone ||
		!NewStrategyBotRunStateDomain(storedBot).IsRunning() {
		return pendingmessage.PendingMessage{}, false
	}

	return pendingmessage.NewLifecyclePendingMessageDomain(
		storedBot.ID, storedBot.OwnerID,
		NewStrategyBotLifecycleMessageDomain(
			storedBot.Name, storedBot.MarketDataKind, []string{s.outcomeDto.Symbol},
			s.outcome.HaltReason()).WatchedSymbolHaltedText(),
		s.round.ranAt).ToEntity(), true
}
