package strategybot

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
)

// StrategyBotRoundBookingDomain is one round being written onto its bot: the state the bot ends in, and what each watched symbol leaves behind.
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

func (bookingDomain StrategyBotRoundBookingDomain) EndedBot() StrategyBot {
	return bookingDomain.endedBot
}

// WatchedSymbolBookings leaves out a symbol dropped from the bot while the round ran: it has nowhere to land.
func (bookingDomain StrategyBotRoundBookingDomain) WatchedSymbolBookings() []StrategyBotWatchedSymbolRoundBookingDomain {
	watchedSymbolBookings := make([]StrategyBotWatchedSymbolRoundBookingDomain, 0, len(bookingDomain.symbolOutcomes))
	for _, outcomeDto := range bookingDomain.symbolOutcomes {
		if _, isWatched := bookingDomain.storedBot.WatchedSymbol(outcomeDto.Symbol); isWatched {
			watchedSymbolBookings = append(watchedSymbolBookings, StrategyBotWatchedSymbolRoundBookingDomain{
				round: bookingDomain, outcomeDto: outcomeDto,
				outcome: NewStrategyBotWatchedSymbolRoundOutcomeDomain(outcomeDto),
			})
		}
	}

	return watchedSymbolBookings
}

// StoppedMessage is said only when this round is what stopped the bot.
func (bookingDomain StrategyBotRoundBookingDomain) StoppedMessage() (pendingmessage.PendingMessage, bool) {
	if bookingDomain.botHaltReason == StrategyBotHaltNone {
		return pendingmessage.PendingMessage{}, false
	}

	return pendingmessage.NewLifecyclePendingMessageDomain(
		bookingDomain.storedBot.ID, bookingDomain.storedBot.OwnerID,
		NewStrategyBotLifecycleMessageDomain(
			bookingDomain.endedBot.Name, bookingDomain.endedBot.MarketDataKind,
			bookingDomain.endedBot.Symbols(), bookingDomain.botHaltReason).StoppedText(),
		bookingDomain.ranAt).ToEntity(), true
}

// StrategyBotWatchedSymbolRoundBookingDomain is what one round leaves behind for one watched symbol.
type StrategyBotWatchedSymbolRoundBookingDomain struct {
	round      StrategyBotRoundBookingDomain
	outcomeDto StrategyBotWatchedSymbolRoundOutcomeDto
	outcome    StrategyBotWatchedSymbolRoundOutcomeDomain
}

// RunRecord is taken from the outcome because the bot's settings may have changed since the round was decided.
func (bookingDomain StrategyBotWatchedSymbolRoundBookingDomain) RunRecord() StrategyBotRunRecordWriteDto {
	return StrategyBotRunRecordWriteDto{
		StrategyBotID:         bookingDomain.round.storedBot.ID,
		Symbol:                bookingDomain.outcomeDto.Symbol,
		RanAt:                 bookingDomain.round.ranAt,
		Result:                string(bookingDomain.outcome.RecordedResult()),
		PositionPlan:          bookingDomain.outcomeDto.PositionPlan,
		HasPositionPlan:       bookingDomain.outcomeDto.HasPositionPlan,
		ReferencePrice:        bookingDomain.outcomeDto.ReferencePrice,
		JournalLinkIdentifier: bookingDomain.outcomeDto.JournalLinkIdentifier,
	}
}

// RoundMessage is what the round has to say, if anything, naming its place in the bot's history.
func (bookingDomain StrategyBotWatchedSymbolRoundBookingDomain) RoundMessage(
	runNumber int,
) (pendingmessage.PendingMessage, bool) {
	if !bookingDomain.outcomeDto.HasMessage {
		return pendingmessage.PendingMessage{}, false
	}

	round := bookingDomain.outcomeDto.Round
	round.RunNumber = runNumber
	storedBot := bookingDomain.round.storedBot

	return pendingmessage.NewRoundPendingMessageDomain(pendingmessage.RoundMessageDto{
		StrategyBotID:   storedBot.ID,
		RecipientUserID: storedBot.OwnerID,
		Symbol:          bookingDomain.outcomeDto.Symbol,
		RoundDueAt:      bookingDomain.round.dueAt,
		Signal:          bookingDomain.outcome.MessageSignal(),
		Text:            NewStrategyBotMessageDomain(round).Text(),
		TriggerInterval: time.Duration(storedBot.TriggerIntervalMinutes) * time.Minute,
	}, bookingDomain.round.ranAt).ToEntity(), true
}

// AutoOrder is judged on the bot as stored now, not the round's snapshot: a bot stopped, or switched off, while the round ran sends nothing.
// Only a round that decided a new contract signal carries an intent, whether or not its message is wanted.
func (bookingDomain StrategyBotWatchedSymbolRoundBookingDomain) AutoOrder(
	runNumber int,
) (autoorder.ContractAutoOrder, bool) {
	storedBot := bookingDomain.round.storedBot
	if !bookingDomain.outcomeDto.HasAutoOrderIntent || !storedBot.AutoOrderEnabled ||
		!NewStrategyBotRunStateDomain(storedBot).IsRunning() {
		return autoorder.ContractAutoOrder{}, false
	}

	return autoorder.NewQueuedContractAutoOrderDomain(
		storedBot.ToAutoOrderBotVo(bookingDomain.outcomeDto.Symbol), bookingDomain.round.dueAt, runNumber,
		bookingDomain.outcomeDto.AutoOrderIntent, bookingDomain.round.ranAt).ToEntity(), true
}

// HaltedMessage tells a symbol's own halt only while the other symbols carry on: a halted bot says it once for all, and a stopped bot has nothing carrying on.
func (bookingDomain StrategyBotWatchedSymbolRoundBookingDomain) HaltedMessage() (pendingmessage.PendingMessage, bool) {
	storedBot := bookingDomain.round.storedBot
	if !bookingDomain.outcome.HaltsTheWatchedSymbol() || bookingDomain.round.botHaltReason != StrategyBotHaltNone ||
		!NewStrategyBotRunStateDomain(storedBot).IsRunning() {
		return pendingmessage.PendingMessage{}, false
	}

	return pendingmessage.NewLifecyclePendingMessageDomain(
		storedBot.ID, storedBot.OwnerID,
		NewStrategyBotLifecycleMessageDomain(
			storedBot.Name, storedBot.MarketDataKind, []string{bookingDomain.outcomeDto.Symbol},
			bookingDomain.outcome.HaltReason()).WatchedSymbolHaltedText(),
		bookingDomain.round.ranAt).ToEntity(), true
}
