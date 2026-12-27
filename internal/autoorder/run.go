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
func (run *orderRun) carryOut(executionContext context.Context) (bool, error) {
	claimedAt := run.useCase.now()
	claimedUntil := claimedAt.Add(run.useCase.executionTimeout)

	claimed, claimError := run.useCase.contractAutoOrderRepository.Claim(
		executionContext, run.order.ID(), run.useCase.replicaName, claimedAt, claimedUntil)
	if claimError != nil || !claimed {
		return false, claimError
	}
	run.order = run.order.ClaimedBy(run.useCase.replicaName, claimedUntil)

	// The venue calls stop short of the claim, so this replica never acts on an order another has taken over.
	callContext, endCalls := context.WithDeadline(executionContext, claimedUntil.Add(-time.Second))
	defer endCalls()

	if prepareError := run.useCase.runPreparer.prepare(executionContext, run); prepareError != nil {
		return false, prepareError
	}

	steps := map[ContractAutoOrderStepVo]IContractAutoOrderStep{
		ContractAutoOrderStepClose:       closeStep{run: run},
		ContractAutoOrderStepOpen:        openStep{run: run},
		ContractAutoOrderStepFollowEntry: followEntryStep{run: run},
		ContractAutoOrderStepProtect:     protectStep{run: run},
		ContractAutoOrderStepSettle:      settleStep{run: run},
	}
	for {
		outcome, stepError := steps[run.order.NextStep(run.position)].take(callContext)
		if stepError != nil || outcome != stepContinues {
			return outcome == stepSettled && stepError == nil, stepError
		}
	}
}

// refuseToSend is asked right before a new order the venue has no record of; it settles the order when none may go out, and checks once that the account holds one net position.
func (run *orderRun) refuseToSend(callContext context.Context) (contractAutoOrderStepOutcome, error) {
	now := run.useCase.now()
	if run.unsealable {
		return run.settle(callContext, run.order.SettledUnsealable(now))
	}
	if refused, isRefused := run.order.RefusalToSend(
		now, run.bot.IsRunning, run.bot.AutoOrderEnabled, run.hasCredential); isRefused {
		return run.settle(callContext, refused)
	}

	if run.accountChecked {
		return stepContinues, nil
	}

	isHedgeMode, modeCall := run.useCase.contractOrderProxy.ReadPositionMode(callContext, run.credential)
	if modeCall.Failure != ContractOrderFailureNone {
		return run.fail(callContext, modeCall)
	}
	if isHedgeMode {
		return run.settle(callContext, run.order.SettledInHedgeMode(now))
	}
	run.accountChecked = true

	return stepContinues, nil
}

// fail waits on an answer that may come right and settles on a refusal; a rejected key is asked about once more to tell a dead key from a missing contract permission.
func (run *orderRun) fail(callContext context.Context, call ContractOrderCallVo) (contractAutoOrderStepOutcome, error) {
	if call.Failure == ContractOrderFailureUncertain {
		return run.reschedule(callContext)
	}

	if call.Failure == ContractOrderFailureKeyRejected {
		verification, verifyError := run.useCase.tradingKeyVerificationProxy.VerifyTradingKey(callContext, run.credential)
		switch {
		case verifyError != nil ||
			verification.FailureReason == binancetradingkey.TradingKeyVerificationFailureUnreachable ||
			verification.FailureReason == binancetradingkey.TradingKeyVerificationFailureTimedOut:
			return run.reschedule(callContext)
		case verification.FailureReason == binancetradingkey.TradingKeyVerificationFailureNone && !verification.ContractTradingEnabled:
			call.Failure = ContractOrderFailureNoContractPermission
		case verification.FailureReason == binancetradingkey.TradingKeyVerificationFailureNone:
			// The key works and may trade contracts, so this refusal says nothing about the key; switching every bot off on it would punish a good key.
			call.Failure = ContractOrderFailureOtherRefusal
		}
	}

	settledOrder, switchOff := run.order.SettledByFailure(call, run.useCase.now())

	return stepSettled, run.useCase.progressWriter.settle(callContext, settledOrder, run.bot.Name, switchOff)
}

// reschedule hands the order back to wait, so the next look asks the venue under the same ids before sending anything again.
func (run *orderRun) reschedule(callContext context.Context) (contractAutoOrderStepOutcome, error) {
	return stepWaits, run.useCase.progressWriter.save(callContext, run.order.Rescheduled(run.useCase.now()))
}

// record takes a finished step as where the order and the bot now stand, and writes both down together.
func (run *orderRun) record(
	callContext context.Context, order ContractAutoOrderDomain, botPosition AutoOrderPositionVo,
) (contractAutoOrderStepOutcome, error) {
	run.order, run.position = order, botPosition

	return stepContinues, run.useCase.progressWriter.saveWithPosition(callContext, run.order, run.position)
}

// settle ends the order for a reason that says nothing against the owner's trading key.
func (run *orderRun) settle(
	callContext context.Context, settledOrder ContractAutoOrderDomain,
) (contractAutoOrderStepOutcome, error) {
	return stepSettled, run.useCase.progressWriter.settle(callContext, settledOrder, run.bot.Name, AutoOrderSwitchOffVo{})
}
