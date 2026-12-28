package autoorder

import (
	"context"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
)

// orderRun is one replica's hold on one order while it carries it out: the order, what it reads to decide, and what it has learnt along the way. It holds no business rule; those stay on ContractAutoOrderDomain.
type orderRun struct {
	useCase       *ContractAutoOrderUseCase
	order         ContractAutoOrderDomain
	position      AutoOrderPositionVo
	bot           AutoOrderBotVo
	credential    binancetradingkey.TradingKeyCredentialVo
	hasCredential bool
	// unsealable is a stored key this system could not open, which no retry fixes.
	unsealable     bool
	tickSize       decimal.Decimal
	accountChecked bool
}

// carryOut claims the order and walks it through its steps until it settles or has to wait; it reports whether it settled.
func (o *orderRun) carryOut(ctx context.Context) (bool, error) {
	claimedAt := o.useCase.now()
	claimedUntil := claimedAt.Add(o.useCase.executionTimeout)

	claimed, claimError := o.useCase.contractAutoOrderRepository.Claim(
		ctx, o.order.ID(), o.useCase.replicaName, claimedAt, claimedUntil)
	if claimError != nil || !claimed {
		return false, claimError
	}
	o.order = o.order.ClaimedBy(o.useCase.replicaName, claimedUntil)

	// The venue calls stop short of the claim, so this replica never acts on an order another has taken over.
	callContext, endCalls := context.WithDeadline(ctx, claimedUntil.Add(-time.Second))
	defer endCalls()

	if prepareError := o.useCase.runPreparer.prepare(ctx, o); prepareError != nil {
		return false, prepareError
	}

	steps := map[ContractAutoOrderStepVo]IContractAutoOrderStep{
		ContractAutoOrderStepClose:       closeStep{run: o},
		ContractAutoOrderStepOpen:        openStep{run: o},
		ContractAutoOrderStepFollowEntry: followEntryStep{run: o},
		ContractAutoOrderStepProtect:     protectStep{run: o},
		ContractAutoOrderStepSettle:      settleStep{run: o},
	}
	for {
		outcome, stepError := steps[o.order.NextStep(o.position)].take(callContext)
		if stepError != nil || outcome != stepContinues {
			return outcome == stepSettled && stepError == nil, stepError
		}
	}
}

// refuseToSend is asked right before a new order the venue has no record of; it settles the order when none may go out, and checks once that the account holds one net position.
func (o *orderRun) refuseToSend(ctx context.Context) (contractAutoOrderStepOutcome, error) {
	now := o.useCase.now()
	if o.unsealable {
		return o.settle(ctx, o.order.SettledUnsealable(now))
	}
	if refused, isRefused := o.order.RefusalToSend(
		now, o.bot.IsRunning, o.bot.AutoOrderEnabled, o.hasCredential); isRefused {
		return o.settle(ctx, refused)
	}

	if o.accountChecked {
		return stepContinues, nil
	}

	isHedgeMode, modeCall := o.useCase.contractOrderProxy.ReadPositionMode(ctx, o.credential)
	if modeCall.Failure != ContractOrderFailureNone {
		return o.fail(ctx, modeCall)
	}
	if isHedgeMode {
		return o.settle(ctx, o.order.SettledInHedgeMode(now))
	}
	o.accountChecked = true

	return stepContinues, nil
}

// fail waits on an answer that may come right and settles on a refusal; a rejected key is asked about once more to tell a dead key from a missing contract permission.
func (o *orderRun) fail(ctx context.Context, call ContractOrderCallVo) (contractAutoOrderStepOutcome, error) {
	if call.Failure == ContractOrderFailureUncertain {
		return o.reschedule(ctx)
	}

	if call.Failure == ContractOrderFailureKeyRejected {
		verification, verifyError := o.useCase.tradingKeyVerificationProxy.VerifyTradingKey(ctx, o.credential)
		switch {
		case verifyError != nil ||
			verification.FailureReason == binancetradingkey.TradingKeyVerificationFailureUnreachable ||
			verification.FailureReason == binancetradingkey.TradingKeyVerificationFailureTimedOut:
			return o.reschedule(ctx)
		case verification.FailureReason == binancetradingkey.TradingKeyVerificationFailureNone && !verification.ContractTradingEnabled:
			call.Failure = ContractOrderFailureNoContractPermission
		case verification.FailureReason == binancetradingkey.TradingKeyVerificationFailureNone:
			// The key works and may trade contracts, so this refusal says nothing about the key; switching every bot off on it would punish a good key.
			call.Failure = ContractOrderFailureOtherRefusal
		}
	}

	settledOrder, switchOff := o.order.SettledByFailure(call, o.useCase.now())

	return stepSettled, o.useCase.progressWriter.settle(ctx, settledOrder, o.bot.Name, switchOff)
}

// reschedule hands the order back to wait, so the next look asks the venue under the same ids before sending anything again.
func (o *orderRun) reschedule(ctx context.Context) (contractAutoOrderStepOutcome, error) {
	return stepWaits, o.useCase.progressWriter.save(ctx, o.order.Rescheduled(o.useCase.now()))
}

// record takes a finished step as where the order and the bot now stand, and writes both down together.
func (o *orderRun) record(
	ctx context.Context, order ContractAutoOrderDomain, botPosition AutoOrderPositionVo,
) (contractAutoOrderStepOutcome, error) {
	o.order, o.position = order, botPosition

	return stepContinues, o.useCase.progressWriter.saveWithPosition(ctx, o.order, o.position)
}

// settle ends the order for a reason that says nothing against the owner's trading key.
func (o *orderRun) settle(
	ctx context.Context, settledOrder ContractAutoOrderDomain,
) (contractAutoOrderStepOutcome, error) {
	return stepSettled, o.useCase.progressWriter.settle(ctx, settledOrder, o.bot.Name, AutoOrderSwitchOffVo{})
}
