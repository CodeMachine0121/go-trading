package strategybot

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
)

// watchedSymbolRoundWriter keeps what one round leaves behind for one watched symbol. It is always called inside the transaction that books the round.
type watchedSymbolRoundWriter struct {
	strategyBotRunRecordRepository IStrategyBotRunRecordRepository
	pendingMessageRepository       pendingmessage.IPendingMessageRepository
	// contractAutoOrderRepository queues the auto order in the round's own transaction.
	contractAutoOrderRepository autoorder.IContractAutoOrderRepository
}

// write appends the history first, since its number is what the message and the auto order name.
func (writer watchedSymbolRoundWriter) write(
	transactionContext context.Context, booking StrategyBotWatchedSymbolRoundBookingDomain,
) error {
	runNumber, appendError := writer.strategyBotRunRecordRepository.Append(transactionContext, booking.RunRecord())
	if appendError != nil {
		return appendError
	}

	if roundMessage, speaks := booking.RoundMessage(runNumber); speaks {
		if enqueueError := writer.pendingMessageRepository.Enqueue(transactionContext, roundMessage); enqueueError != nil {
			return enqueueError
		}
	}

	if autoOrder, sendsAutoOrder := booking.AutoOrder(runNumber); sendsAutoOrder {
		if enqueueError := writer.contractAutoOrderRepository.Enqueue(transactionContext, autoOrder); enqueueError != nil {
			return enqueueError
		}
	}

	if haltedMessage, tellsHalt := booking.HaltedMessage(); tellsHalt {
		return writer.pendingMessageRepository.Enqueue(transactionContext, haltedMessage)
	}

	return nil
}
