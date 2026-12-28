package autoorder

import (
	"context"
	"errors"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
)

// errContractAutoOrderClaimLost ends a write when another replica has since taken the order, so nothing of this
// replica's lands.
var errContractAutoOrderClaimLost = errors.New("contract auto order is no longer held by this replica")

// contractAutoOrderProgressWriter writes down how far an order has come, always as the replica that claimed it: once
// the claim is lost, nothing of it lands. Every write has its own deadline, not the venue calls': what the venue has
// carried out must be written even when the calls ran out of time.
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
func (c contractAutoOrderProgressWriter) save(ctx context.Context, order ContractAutoOrderDomain) error {
	writeContext, endWrite := context.WithTimeout(context.WithoutCancel(ctx), c.writeTimeout)
	defer endWrite()

	return c.saveWhileHeld(writeContext, order)
}

// saveWithPosition writes a finished step back with the bot's position in one transaction, so the two never disagree.
func (c contractAutoOrderProgressWriter) saveWithPosition(
	ctx context.Context, order ContractAutoOrderDomain, botPosition AutoOrderPositionVo,
) error {
	writeContext, endWrite := context.WithTimeout(context.WithoutCancel(ctx), c.writeTimeout)
	defer endWrite()

	return c.transactionRepository.Atomically(writeContext, func(transactionContext context.Context) error {
		if err := c.saveWhileHeld(transactionContext, order); err != nil {
			return err
		}

		return c.strategyBotPositionRecorder.UpdateAutoOrderPosition(
			transactionContext, order.StrategyBotID(), order.Symbol(), botPosition)
	})
}

// settle ends the order, switches off what the owner's key can no longer back, and tells the owner what happened, all
// in one transaction.
func (c contractAutoOrderProgressWriter) settle(
	ctx context.Context, settledOrder ContractAutoOrderDomain, botName string, switchOff AutoOrderSwitchOffVo,
) error {
	writeContext, endWrite := context.WithTimeout(context.WithoutCancel(ctx), c.writeTimeout)
	defer endWrite()

	now := c.now()

	return c.transactionRepository.Atomically(writeContext, func(transactionContext context.Context) error {
		if err := c.saveWhileHeld(transactionContext, settledOrder); err != nil {
			return err
		}

		if switchOff.IsNeeded {
			if err := c.strategyBotAutoOrderDisabler.DisableAutoOrderByOwner(
				transactionContext, settledOrder.OwnerUserID(), switchOff.MarketDataKinds); err != nil {
				return err
			}
		}

		return c.pendingMessageRepository.Enqueue(transactionContext, pendingmessage.NewAutoOrderPendingMessageDomain(
			settledOrder.StrategyBotID(), settledOrder.OwnerUserID(),
			NewContractAutoOrderMessageDomain(botName, settledOrder.Symbol(), settledOrder).Text(), now,
		).ToEntity())
	})
}

// saveWhileHeld fails once another replica holds the order, which undoes the transaction it stands in.
func (c contractAutoOrderProgressWriter) saveWhileHeld(ctx context.Context, order ContractAutoOrderDomain) error {
	held, err := c.contractAutoOrderRepository.SaveProgress(ctx, order.ToEntity(), c.replicaName)
	if err != nil {
		return err
	}
	if !held {
		return errContractAutoOrderClaimLost
	}

	return nil
}
