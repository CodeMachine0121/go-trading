package autoorder

import (
	"context"
	"errors"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
)

// errContractAutoOrderClaimLost ends a write when another replica has since taken the order, so nothing of this replica's lands.
var errContractAutoOrderClaimLost = errors.New("contract auto order is no longer held by this replica")

// contractAutoOrderProgressWriter writes down how far an order has come, always as the replica that claimed it: once the claim is lost, nothing of it lands.
// Every write has its own deadline, not the venue calls': what the venue has carried out must be written even when the calls ran out of time.
type contractAutoOrderProgressWriter struct {
	contractAutoOrderRepository  IContractAutoOrderRepository
	strategyBotPositionRecorder  IStrategyBotPositionRecorder
	strategyBotAutoOrderDisabler IStrategyBotAutoOrderDisabler
	pendingMessageRepository     pendingmessage.IPendingMessageRepository
	transactionRepository        ITransactionRepository
	now                          func() time.Time
	replicaName                  string
	writeTimeout                 time.Duration
}

// save writes the order alone.
func (writer contractAutoOrderProgressWriter) save(callContext context.Context, order ContractAutoOrderDomain) error {
	writeContext, endWrite := context.WithTimeout(context.WithoutCancel(callContext), writer.writeTimeout)
	defer endWrite()

	return writer.saveWhileHeld(writeContext, order)
}

// saveWithPosition writes a finished step back with the bot's position in one transaction, so the two never disagree.
func (writer contractAutoOrderProgressWriter) saveWithPosition(
	callContext context.Context, order ContractAutoOrderDomain, botPosition AutoOrderPositionVo,
) error {
	writeContext, endWrite := context.WithTimeout(context.WithoutCancel(callContext), writer.writeTimeout)
	defer endWrite()

	return writer.transactionRepository.Atomically(writeContext, func(transactionContext context.Context) error {
		if saveError := writer.saveWhileHeld(transactionContext, order); saveError != nil {
			return saveError
		}

		return writer.strategyBotPositionRecorder.UpdateAutoOrderPosition(
			transactionContext, order.StrategyBotID(), order.Symbol(), botPosition)
	})
}

// settle ends the order, switches off what the owner's key can no longer back, and tells the owner what happened, all in one transaction.
func (writer contractAutoOrderProgressWriter) settle(
	callContext context.Context, settledOrder ContractAutoOrderDomain, botName string, switchOff AutoOrderSwitchOffVo,
) error {
	writeContext, endWrite := context.WithTimeout(context.WithoutCancel(callContext), writer.writeTimeout)
	defer endWrite()

	now := writer.now()

	return writer.transactionRepository.Atomically(writeContext, func(transactionContext context.Context) error {
		if saveError := writer.saveWhileHeld(transactionContext, settledOrder); saveError != nil {
			return saveError
		}

		if switchOff.IsNeeded {
			if switchOffError := writer.strategyBotAutoOrderDisabler.DisableAutoOrderByOwner(
				transactionContext, settledOrder.OwnerUserID(), switchOff.MarketDataKinds); switchOffError != nil {
				return switchOffError
			}
		}

		return writer.pendingMessageRepository.Enqueue(transactionContext, pendingmessage.NewAutoOrderPendingMessageDomain(
			settledOrder.StrategyBotID(), settledOrder.OwnerUserID(),
			NewContractAutoOrderMessageDomain(botName, settledOrder.Symbol(), settledOrder).Text(), now,
		).ToEntity())
	})
}

// saveWhileHeld fails once another replica holds the order, which undoes the transaction it stands in.
func (writer contractAutoOrderProgressWriter) saveWhileHeld(writeContext context.Context, order ContractAutoOrderDomain) error {
	held, saveError := writer.contractAutoOrderRepository.SaveProgress(writeContext, order.ToEntity(), writer.replicaName)
	if saveError != nil {
		return saveError
	}
	if !held {
		return errContractAutoOrderClaimLost
	}

	return nil
}
