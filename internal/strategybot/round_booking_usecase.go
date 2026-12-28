package strategybot

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
)

// StrategyBotRoundBookingUseCase claims bots for their rounds, and books what a round came to.
type StrategyBotRoundBookingUseCase struct {
	strategyBotRepository    IStrategyBotRepository
	pendingMessageRepository pendingmessage.IPendingMessageRepository
	transactionRepository    ITransactionRepository
	watchedSymbolRoundWriter watchedSymbolRoundWriter
	now                      func() time.Time
}

func NewStrategyBotRoundBookingUseCase(
	strategyBotRepository IStrategyBotRepository,
	strategyBotRunRecordRepository IStrategyBotRunRecordRepository,
	pendingMessageRepository pendingmessage.IPendingMessageRepository,
	contractAutoOrderRepository autoorder.IContractAutoOrderRepository,
	transactionRepository ITransactionRepository,
	now func() time.Time,
) *StrategyBotRoundBookingUseCase {
	return &StrategyBotRoundBookingUseCase{
		strategyBotRepository:    strategyBotRepository,
		pendingMessageRepository: pendingMessageRepository,
		transactionRepository:    transactionRepository,
		now:                      now,
		watchedSymbolRoundWriter: watchedSymbolRoundWriter{
			strategyBotRunRecordRepository: strategyBotRunRecordRepository,
			pendingMessageRepository:       pendingMessageRepository,
			contractAutoOrderRepository:    contractAutoOrderRepository,
		},
	}
}

// ClaimDueStrategyBots claims for this replica up to limit running bots whose next round has come, oldest first, with no viewer since the clock asked; another replica's live claim keeps a bot out.
func (bookingUseCase *StrategyBotRoundBookingUseCase) ClaimDueStrategyBots(
	executionContext context.Context, limit int, claimant string, claimDuration time.Duration,
) ([]StrategyBotDto, error) {
	now := bookingUseCase.now()

	bots, claimError := bookingUseCase.strategyBotRepository.ClaimDue(
		executionContext, now, limit, claimant, now.Add(claimDuration))
	if claimError != nil {
		return nil, claimError
	}

	botDtos := make([]StrategyBotDto, 0, len(bots))
	for _, bot := range bots {
		botDtos = append(botDtos, bot.ToDto())
	}

	return botDtos, nil
}

// ClaimStrategyBot claims one bot for a round asked for by hand; a bot some replica is already running refuses.
func (bookingUseCase *StrategyBotRoundBookingUseCase) ClaimStrategyBot(
	executionContext context.Context, id uint, claimant string, claimDuration time.Duration,
) error {
	now := bookingUseCase.now()

	claimed, claimError := bookingUseCase.strategyBotRepository.ClaimOne(
		executionContext, id, claimant, now, now.Add(claimDuration))
	if claimError != nil {
		return claimError
	}
	if !claimed {
		return StrategyBotAlreadyRunningARound()
	}

	return nil
}

// ReleaseStrategyBotClaim frees claimant's claim on a bot whose round could not be booked in.
func (bookingUseCase *StrategyBotRoundBookingUseCase) ReleaseStrategyBotClaim(
	executionContext context.Context, id uint, claimant string,
) error {
	return bookingUseCase.strategyBotRepository.ReleaseRoundClaim(executionContext, id, claimant)
}

// RecordRound applies a whole round's outcome through one method, so no exit can forget to reschedule the bot and leave it due forever.
// The bot's and its watched symbols' new state, each symbol's history, what the round has to say and the release of claimant's claim land in one transaction, so an owner is never told of a round the bot did not keep, nor kept in the dark about one it did, and no round lands on half its symbols.
// It reports whether the outcome was applied; a bot that moved on meanwhile is left untouched.
func (bookingUseCase *StrategyBotRoundBookingUseCase) RecordRound(
	executionContext context.Context, id uint, dueAt time.Time, claimant string, outcomeDto StrategyBotRoundOutcomeDto,
) (bool, error) {
	applied := false
	transactionError := bookingUseCase.transactionRepository.Atomically(executionContext,
		func(transactionContext context.Context) error {
			// Locked so a halt from a failed send cannot interleave with this write.
			storedBot, findError := bookingUseCase.strategyBotRepository.FindByIDLocked(transactionContext, id)
			if findError != nil {
				return findError
			}

			if !NewStrategyBotRunStateDomain(storedBot).IsDueAt(dueAt) {
				return bookingUseCase.strategyBotRepository.ReleaseRoundClaim(transactionContext, id, claimant)
			}

			booking := NewStrategyBotRoundBookingDomain(storedBot, outcomeDto, dueAt, bookingUseCase.now())
			if updateError := bookingUseCase.strategyBotRepository.UpdateRunState(
				transactionContext, booking.EndedBot()); updateError != nil {
				return updateError
			}

			for _, watchedSymbolBooking := range booking.WatchedSymbolBookings() {
				if writeError := bookingUseCase.watchedSymbolRoundWriter.write(
					transactionContext, watchedSymbolBooking); writeError != nil {
					return writeError
				}
			}

			if stoppedMessage, isStopped := booking.StoppedMessage(); isStopped {
				if enqueueError := bookingUseCase.pendingMessageRepository.Enqueue(
					transactionContext, stoppedMessage); enqueueError != nil {
					return enqueueError
				}
			}

			applied = true

			return bookingUseCase.strategyBotRepository.ReleaseRoundClaim(transactionContext, id, claimant)
		})

	return applied && transactionError == nil, transactionError
}
