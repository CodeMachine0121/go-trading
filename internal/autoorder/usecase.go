package autoorder

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// contractAutoOrderReadLimit bounds one look at the queue; each bot contributes only its oldest order.
const contractAutoOrderReadLimit = 200

// ContractAutoOrderService carries out queued auto orders, from any replica, each step at most once at the venue.
type ContractAutoOrderService struct {
	contractAutoOrderRepository     IContractAutoOrderRepository
	autoOrderBotReader              IAutoOrderBotReader
	binanceTradingKeyRepository     binancetradingkey.IBinanceTradingKeyRepository
	contractTradingSymbolRepository tradingsymbol.IContractTradingSymbolRepository
	secretSealProxy                 binancetradingkey.ISecretSealProxy
	contractOrderProxy              IContractOrderProxy
	tradingKeyVerificationProxy     binancetradingkey.ITradingKeyVerificationProxy
	now                             func() time.Time
	replicaName                     string
	// executionTimeout is how long a replica holds an order it is carrying out; past it, another replica resumes it.
	executionTimeout        time.Duration
	maxConcurrentExecutions int
	progressWriter          contractAutoOrderProgressWriter
}

func NewContractAutoOrderService(
	contractAutoOrderRepository IContractAutoOrderRepository,
	autoOrderBotReader IAutoOrderBotReader,
	strategyBotPositionRecorder IStrategyBotPositionRecorder,
	strategyBotAutoOrderDisabler IStrategyBotAutoOrderDisabler,
	binanceTradingKeyRepository binancetradingkey.IBinanceTradingKeyRepository,
	contractTradingSymbolRepository tradingsymbol.IContractTradingSymbolRepository,
	pendingMessageRepository pendingmessage.IPendingMessageRepository,
	transactionRepository ITransactionRepository,
	secretSealProxy binancetradingkey.ISecretSealProxy,
	contractOrderProxy IContractOrderProxy,
	tradingKeyVerificationProxy binancetradingkey.ITradingKeyVerificationProxy,
	now func() time.Time,
	replicaName string,
	executionTimeout time.Duration,
	maxConcurrentExecutions int,
) *ContractAutoOrderService {
	return &ContractAutoOrderService{
		contractAutoOrderRepository:     contractAutoOrderRepository,
		autoOrderBotReader:              autoOrderBotReader,
		binanceTradingKeyRepository:     binanceTradingKeyRepository,
		contractTradingSymbolRepository: contractTradingSymbolRepository,
		secretSealProxy:                 secretSealProxy,
		contractOrderProxy:              contractOrderProxy,
		tradingKeyVerificationProxy:     tradingKeyVerificationProxy,
		now:                             now,
		replicaName:                     replicaName,
		executionTimeout:                executionTimeout,
		maxConcurrentExecutions:         max(maxConcurrentExecutions, 1),
		progressWriter: contractAutoOrderProgressWriter{
			contractAutoOrderRepository:  contractAutoOrderRepository,
			strategyBotPositionRecorder:  strategyBotPositionRecorder,
			strategyBotAutoOrderDisabler: strategyBotAutoOrderDisabler,
			pendingMessageRepository:     pendingMessageRepository,
			transactionRepository:        transactionRepository,
			now:                          now,
			replicaName:                  replicaName,
			writeTimeout:                 executionTimeout,
		},
	}
}

// ExecuteDueAutoOrders carries out each bot's oldest due order and reports how many it settled.
// A failure on one order is logged and left for its claim to run out, so it never stops the others.
func (contractAutoOrderService *ContractAutoOrderService) ExecuteDueAutoOrders(
	executionContext context.Context,
) (int, error) {
	candidates, findError := contractAutoOrderService.contractAutoOrderRepository.FindDispatchCandidates(
		executionContext, contractAutoOrderReadLimit)
	if findError != nil {
		return 0, findError
	}

	lookedAt := contractAutoOrderService.now()
	settledCount := 0
	settledMutex := sync.Mutex{}
	waitGroup := sync.WaitGroup{}
	executionSlots := make(chan struct{}, contractAutoOrderService.maxConcurrentExecutions)

	for _, candidate := range candidates {
		order := NewContractAutoOrderDomain(candidate)
		if !order.IsDispatchableAt(lookedAt) {
			continue
		}

		waitGroup.Add(1)
		executionSlots <- struct{}{}

		go func() {
			defer waitGroup.Done()
			defer func() { <-executionSlots }()

			settled, executeError := contractAutoOrderService.execute(executionContext, order)
			if executeError != nil {
				log.Printf("contract auto order %d stopped for now: %v", order.ID(), executeError)

				return
			}
			if !settled {
				return
			}

			settledMutex.Lock()
			defer settledMutex.Unlock()
			settledCount++
		}()
	}

	waitGroup.Wait()

	return settledCount, nil
}

// execute claims the order and walks it through its steps until it settles or has to wait; it reports whether it settled.
func (contractAutoOrderService *ContractAutoOrderService) execute(
	executionContext context.Context, order ContractAutoOrderDomain,
) (bool, error) {
	claimedAt := contractAutoOrderService.now()
	claimedUntil := claimedAt.Add(contractAutoOrderService.executionTimeout)

	claimed, claimError := contractAutoOrderService.contractAutoOrderRepository.Claim(
		executionContext, order.ID(), contractAutoOrderService.replicaName, claimedAt, claimedUntil)
	if claimError != nil || !claimed {
		return false, claimError
	}

	// The venue calls stop short of the claim, so this replica never acts on an order another has taken over.
	callContext, endCalls := context.WithDeadline(executionContext, claimedUntil.Add(-time.Second))
	defer endCalls()

	run, prepareError := contractAutoOrderService.prepare(executionContext,
		order.ClaimedBy(contractAutoOrderService.replicaName, claimedUntil))
	if prepareError != nil {
		return false, prepareError
	}

	for {
		outcome := stepSettled
		stepError := error(nil)

		switch run.order.NextStep(run.position) {
		case ContractAutoOrderStepClose:
			outcome, stepError = contractAutoOrderService.close(callContext, &run)
		case ContractAutoOrderStepOpen:
			outcome, stepError = contractAutoOrderService.open(callContext, &run)
		case ContractAutoOrderStepFollowEntry:
			outcome, stepError = contractAutoOrderService.followEntry(callContext, &run)
		case ContractAutoOrderStepProtect:
			outcome, stepError = contractAutoOrderService.protect(callContext, &run)
		default:
			stepError = contractAutoOrderService.progressWriter.settle(executionContext,
				run.order.Settled(run.position, contractAutoOrderService.now()), run.bot.Name, AutoOrderSwitchOffVo{})
		}

		if stepError != nil || outcome != stepContinues {
			return outcome == stepSettled && stepError == nil, stepError
		}
	}
}

// prepare reads everything the steps decide on; a missing bot means it was deleted and its orders with it, so there is nothing left to do.
// The position is the order's own symbol's, so one symbol's orders never touch another's; a symbol no longer watched holds nothing, since one with an unsettled order cannot be removed.
func (contractAutoOrderService *ContractAutoOrderService) prepare(
	executionContext context.Context, order ContractAutoOrderDomain,
) (orderRun, error) {
	bot, findBotError := contractAutoOrderService.autoOrderBotReader.ReadAutoOrderBot(
		executionContext, order.StrategyBotID(), order.Symbol())
	if findBotError != nil {
		return orderRun{}, findBotError
	}

	run := orderRun{
		order:    order,
		position: bot.Position,
		bot:      bot,
		tickSize: decimal.Zero,
	}

	contractTradingSymbol, isRegistered, findSymbolError := contractAutoOrderService.contractTradingSymbolRepository.
		FindBySymbol(executionContext, order.Symbol())
	if findSymbolError == nil && isRegistered && contractTradingSymbol.TickSize.Valid {
		run.tickSize = contractTradingSymbol.TickSize.Decimal
	}

	binanceTradingKey, findKeyError := contractAutoOrderService.binanceTradingKeyRepository.FindOneByUser(
		executionContext, order.OwnerUserID())
	if errors.Is(findKeyError, binancetradingkey.ErrBinanceTradingKeyNotConfigured) {
		return run, nil
	}
	if findKeyError != nil {
		return orderRun{}, findKeyError
	}
	if !binanceTradingKey.ContractTradingEnabled {
		return run, nil
	}

	apiKey, unsealApiKeyError := contractAutoOrderService.secretSealProxy.Unseal(binanceTradingKey.SealedApiKey)
	secretKey, unsealSecretKeyError := contractAutoOrderService.secretSealProxy.Unseal(binanceTradingKey.SealedSecretKey)
	if unsealError := errors.Join(unsealApiKeyError, unsealSecretKeyError); unsealError != nil {
		log.Printf("contract auto order %d: the trading key could not be opened: %v", order.ID(), unsealError)
		run.unsealable = true

		return run, nil
	}

	run.credential = binancetradingkey.TradingKeyCredentialVo{ApiKey: apiKey, SecretKey: secretKey}
	run.hasCredential = true

	return run, nil
}

// close closes what the bot opened, unless the venue already has it closed under this order's id, and only then takes down the orders that guarded it.
// The guards stay up until the position is gone: a close that is refused, waits or runs out of time never leaves an open position unguarded.
func (contractAutoOrderService *ContractAutoOrderService) close(
	callContext context.Context, run *orderRun,
) (contractAutoOrderStepOutcome, error) {
	if run.hasCredential {
		fill, findCall := contractAutoOrderService.contractOrderProxy.FindMarketOrder(
			callContext, run.credential, run.order.Symbol(), run.order.CloseClientOrderID())
		if findCall.Failure == ContractOrderFailureNone {
			closedOrder, closedPosition := run.order.AfterClose(run.position, fill)

			return contractAutoOrderService.takeDownGuards(callContext, run, closedOrder, closedPosition)
		}
		if findCall.Failure != ContractOrderFailureNotFound {
			return contractAutoOrderService.fail(callContext, *run, findCall)
		}
	}

	if outcome, refuseError := contractAutoOrderService.refuseToSend(callContext, run); outcome != stepContinues || refuseError != nil {
		return outcome, refuseError
	}

	exchangePosition, positionCall := contractAutoOrderService.contractOrderProxy.ReadPosition(
		callContext, run.credential, run.order.Symbol())
	if positionCall.Failure != ContractOrderFailureNone {
		return contractAutoOrderService.fail(callContext, *run, positionCall)
	}

	closeOrder, hasSomethingToClose := run.order.CloseOrderFor(run.position, exchangePosition)
	if !hasSomethingToClose {
		closedOrder, closedPosition := run.order.AfterCloseVanished(run.position)

		return contractAutoOrderService.takeDownGuards(callContext, run, closedOrder, closedPosition)
	}

	fill, placeCall := contractAutoOrderService.contractOrderProxy.PlaceMarketOrder(callContext, run.credential, closeOrder)
	if placeCall.Failure != ContractOrderFailureNone {
		return contractAutoOrderService.fail(callContext, *run, placeCall)
	}

	closedOrder, closedPosition := run.order.AfterClose(run.position, fill)

	return contractAutoOrderService.takeDownGuards(callContext, run, closedOrder, closedPosition)
}

// takeDownGuards cancels the orders that guarded a position already gone at the venue, then records the close.
// A cancel that may not have gone through is retried: the close is found again by its id, and a guard left behind could later close a new position on the same side.
// A cancel the venue refuses outright is left to the owner, since the close itself went through and must be recorded.
func (contractAutoOrderService *ContractAutoOrderService) takeDownGuards(
	callContext context.Context, run *orderRun, closedOrder ContractAutoOrderDomain, closedPosition AutoOrderPositionVo,
) (contractAutoOrderStepOutcome, error) {
	for _, clientID := range run.order.ProtectiveClientIDsOf(run.position) {
		cancelCall := contractAutoOrderService.contractOrderProxy.CancelProtectiveOrder(
			callContext, run.credential, run.order.Symbol(), clientID)
		if cancelCall.Failure == ContractOrderFailureUncertain {
			return stepWaits, contractAutoOrderService.reschedule(callContext, *run)
		}
		if cancelCall.Failure != ContractOrderFailureNone {
			log.Printf("contract auto order %d: a guard of the closed position was not taken down: %s %s %s",
				run.order.ID(), clientID, cancelCall.Failure, cancelCall.ExchangeMessage)
		}
	}

	run.order, run.position = closedOrder, closedPosition

	return stepContinues, contractAutoOrderService.progressWriter.saveWithPosition(callContext, run.order, run.position)
}

// open sets the contract to isolated margin at the bot's leverage and places the entry order, unless the venue already has it under this order's id; either way the entry is then followed.
func (contractAutoOrderService *ContractAutoOrderService) open(
	callContext context.Context, run *orderRun,
) (contractAutoOrderStepOutcome, error) {
	entryOrder, hasTickSize := run.order.EntryOrder(run.tickSize)

	if run.hasCredential && hasTickSize {
		state, findCall := contractAutoOrderService.contractOrderProxy.FindOrder(
			callContext, run.credential, run.order.Symbol(), run.order.OpenClientOrderID())
		if findCall.Failure == ContractOrderFailureNone {
			return contractAutoOrderService.recordEntryPlaced(callContext, run, entryOrder, state)
		}
		if findCall.Failure != ContractOrderFailureNotFound {
			return contractAutoOrderService.fail(callContext, *run, findCall)
		}
	}

	if outcome, refuseError := contractAutoOrderService.refuseToSend(callContext, run); outcome != stepContinues || refuseError != nil {
		return outcome, refuseError
	}
	if !hasTickSize {
		return stepSettled, contractAutoOrderService.progressWriter.settle(
			callContext, run.order.SettledWithoutTickSize(contractAutoOrderService.now()), run.bot.Name, AutoOrderSwitchOffVo{})
	}

	prepareCall := contractAutoOrderService.contractOrderProxy.PrepareIsolatedLeverage(
		callContext, run.credential, run.order.Symbol(), run.order.OpenLeverage())
	if prepareCall.Failure != ContractOrderFailureNone {
		return contractAutoOrderService.fail(callContext, *run, prepareCall)
	}

	state, placeCall := contractAutoOrderService.contractOrderProxy.PlaceLimitOrder(callContext, run.credential, entryOrder)
	if placeCall.Failure != ContractOrderFailureNone {
		return contractAutoOrderService.fail(callContext, *run, placeCall)
	}

	return contractAutoOrderService.recordEntryPlaced(callContext, run, entryOrder, state)
}

// recordEntryPlaced writes the entry order down before anything else is asked of it, so a replica taking over follows it rather than looks for it.
func (contractAutoOrderService *ContractAutoOrderService) recordEntryPlaced(
	callContext context.Context, run *orderRun, entryOrder ContractLimitOrderVo, state ContractOrderStateVo,
) (contractAutoOrderStepOutcome, error) {
	run.order = run.order.AfterEntryPlaced(entryOrder, state, contractAutoOrderService.now())
	if saveError := contractAutoOrderService.progressWriter.save(callContext, run.order); saveError != nil {
		return stepWaits, saveError
	}

	return contractAutoOrderService.actOnEntry(callContext, run, state)
}

// followEntry asks the venue how the entry order stands and acts on it.
func (contractAutoOrderService *ContractAutoOrderService) followEntry(
	callContext context.Context, run *orderRun,
) (contractAutoOrderStepOutcome, error) {
	now := contractAutoOrderService.now()
	if run.unsealable {
		return stepSettled, contractAutoOrderService.progressWriter.settle(
			callContext, run.order.SettledUnsealable(now), run.bot.Name, AutoOrderSwitchOffVo{})
	}
	if !run.hasCredential {
		return stepSettled, contractAutoOrderService.progressWriter.settle(
			callContext, run.order.SettledWithoutKey(now), run.bot.Name, AutoOrderSwitchOffVo{})
	}

	state, findCall := contractAutoOrderService.contractOrderProxy.FindOrder(
		callContext, run.credential, run.order.Symbol(), run.order.OpenClientOrderID())
	if findCall.Failure != ContractOrderFailureNone {
		return contractAutoOrderService.fail(callContext, *run, findCall)
	}

	return contractAutoOrderService.actOnEntry(callContext, run, state)
}

// actOnEntry resolves an entry order that will execute no more; a working one either waits for the next look or, once it must come down, is cancelled and resolved by what it filled.
// A cancel the venue cannot place means the order is no longer open, so it is looked up again; a cancel with no clear answer waits and is tried again.
func (contractAutoOrderService *ContractAutoOrderService) actOnEntry(
	callContext context.Context, run *orderRun, state ContractOrderStateVo,
) (contractAutoOrderStepOutcome, error) {
	if state.Progress != ContractOrderWorking {
		return contractAutoOrderService.resolveEntry(callContext, run, state)
	}

	now := contractAutoOrderService.now()
	laterOrderQueued, laterError := contractAutoOrderService.contractAutoOrderRepository.ExistsUnsettledAfter(
		callContext, run.order.StrategyBotID(), run.order.Symbol(), run.order.ID())
	if laterError != nil {
		return stepWaits, laterError
	}
	if !run.order.ShouldWithdrawEntryAt(now, laterOrderQueued, run.bot.IsRunning, run.bot.AutoOrderEnabled) {
		return stepWaits, contractAutoOrderService.progressWriter.save(callContext, run.order.AwaitingEntry(state, now))
	}

	cancelledState, cancelCall := contractAutoOrderService.contractOrderProxy.CancelOrder(
		callContext, run.credential, run.order.Symbol(), run.order.OpenClientOrderID())
	if cancelCall.Failure == ContractOrderFailureNotFound {
		cancelledState, cancelCall = contractAutoOrderService.contractOrderProxy.FindOrder(
			callContext, run.credential, run.order.Symbol(), run.order.OpenClientOrderID())
	}
	if cancelCall.Failure != ContractOrderFailureNone {
		return contractAutoOrderService.fail(callContext, *run, cancelCall)
	}
	if cancelledState.Progress == ContractOrderWorking {
		return stepWaits, contractAutoOrderService.progressWriter.save(callContext, run.order.AwaitingEntry(cancelledState, now))
	}

	return contractAutoOrderService.resolveEntry(callContext, run, cancelledState)
}

// resolveEntry records what an entry order that will execute no more filled as the bot's position, or settles the order as unfilled.
func (contractAutoOrderService *ContractAutoOrderService) resolveEntry(
	callContext context.Context, run *orderRun, state ContractOrderStateVo,
) (contractAutoOrderStepOutcome, error) {
	resolvedOrder, resolvedPosition, settled := run.order.ResolveEntry(
		run.position, state, run.tickSize, contractAutoOrderService.now())
	if settled {
		return stepSettled, contractAutoOrderService.progressWriter.settle(
			callContext, resolvedOrder, run.bot.Name, AutoOrderSwitchOffVo{})
	}

	run.order, run.position = resolvedOrder, resolvedPosition

	return stepContinues, contractAutoOrderService.progressWriter.saveWithPosition(callContext, run.order, run.position)
}

// protect places whichever protective orders the venue has no record of; one that cannot get through is retried for a while, then left to the owner.
// The brakes are not consulted here: the position is already open, and leaving it unguarded is never what pulling a brake means.
func (contractAutoOrderService *ContractAutoOrderService) protect(
	callContext context.Context, run *orderRun,
) (contractAutoOrderStepOutcome, error) {
	placed := map[ContractProtectiveOrderKindVo]bool{}
	unconfirmed := map[ContractProtectiveOrderKindVo]bool{}

	for _, protectiveOrder := range run.order.ProtectiveOrders() {
		if !run.hasCredential {
			continue
		}

		findCall := contractAutoOrderService.contractOrderProxy.FindProtectiveOrder(
			callContext, run.credential, protectiveOrder.Symbol, protectiveOrder.ClientOrderID)
		call := findCall
		if findCall.Failure == ContractOrderFailureNotFound {
			call = contractAutoOrderService.contractOrderProxy.PlaceProtectiveOrder(
				callContext, run.credential, protectiveOrder)
		}

		switch {
		case call.Failure == ContractOrderFailureNone:
			placed[protectiveOrder.Kind] = true
		case call.Failure == ContractOrderFailureUncertain &&
			run.order.MayKeepTryingProtectionAt(contractAutoOrderService.now()):
			return stepWaits, contractAutoOrderService.reschedule(callContext, *run)
		default:
			unconfirmed[protectiveOrder.Kind] = call.Failure == ContractOrderFailureUncertain
			log.Printf("contract auto order %d: a protective order was not placed: %s %s",
				run.order.ID(), call.Failure, call.ExchangeMessage)
		}
	}

	run.order, run.position = run.order.AfterProtection(run.position, placed, unconfirmed)

	return stepContinues, contractAutoOrderService.progressWriter.saveWithPosition(callContext, run.order, run.position)
}

// refuseToSend is asked right before a market order the venue has no record of; it settles the order when none may go out, and checks once that the account holds one net position.
func (contractAutoOrderService *ContractAutoOrderService) refuseToSend(
	callContext context.Context, run *orderRun,
) (contractAutoOrderStepOutcome, error) {
	now := contractAutoOrderService.now()
	if run.unsealable {
		return stepSettled, contractAutoOrderService.progressWriter.settle(
			callContext, run.order.SettledUnsealable(now), run.bot.Name, AutoOrderSwitchOffVo{})
	}
	if refused, isRefused := run.order.RefusalToSend(
		now, run.bot.IsRunning, run.bot.AutoOrderEnabled, run.hasCredential); isRefused {
		return stepSettled, contractAutoOrderService.progressWriter.settle(
			callContext, refused, run.bot.Name, AutoOrderSwitchOffVo{})
	}

	if run.accountChecked {
		return stepContinues, nil
	}

	isHedgeMode, modeCall := contractAutoOrderService.contractOrderProxy.ReadPositionMode(callContext, run.credential)
	if modeCall.Failure != ContractOrderFailureNone {
		return contractAutoOrderService.fail(callContext, *run, modeCall)
	}
	if isHedgeMode {
		return stepSettled, contractAutoOrderService.progressWriter.settle(
			callContext, run.order.SettledInHedgeMode(now), run.bot.Name, AutoOrderSwitchOffVo{})
	}
	run.accountChecked = true

	return stepContinues, nil
}

// fail waits on an answer that may come right and settles on a refusal; a rejected key is asked about once more to tell a dead key from a missing contract permission.
func (contractAutoOrderService *ContractAutoOrderService) fail(
	callContext context.Context, run orderRun, call ContractOrderCallVo,
) (contractAutoOrderStepOutcome, error) {
	if call.Failure == ContractOrderFailureUncertain {
		return stepWaits, contractAutoOrderService.reschedule(callContext, run)
	}

	if call.Failure == ContractOrderFailureKeyRejected {
		verification, verifyError := contractAutoOrderService.tradingKeyVerificationProxy.VerifyTradingKey(
			callContext, run.credential)
		switch {
		case verifyError != nil ||
			verification.FailureReason == binancetradingkey.TradingKeyVerificationFailureUnreachable ||
			verification.FailureReason == binancetradingkey.TradingKeyVerificationFailureTimedOut:
			return stepWaits, contractAutoOrderService.reschedule(callContext, run)
		case verification.FailureReason == binancetradingkey.TradingKeyVerificationFailureNone && !verification.ContractTradingEnabled:
			call.Failure = ContractOrderFailureNoContractPermission
		case verification.FailureReason == binancetradingkey.TradingKeyVerificationFailureNone:
			// The key works and may trade contracts, so this refusal says nothing about the key; switching every bot off on it would punish a good key.
			call.Failure = ContractOrderFailureOtherRefusal
		}
	}

	settledOrder, switchOff := run.order.SettledByFailure(call, contractAutoOrderService.now())

	return stepSettled, contractAutoOrderService.progressWriter.settle(callContext, settledOrder, run.bot.Name, switchOff)
}

func (contractAutoOrderService *ContractAutoOrderService) reschedule(
	callContext context.Context, run orderRun,
) error {
	return contractAutoOrderService.progressWriter.save(callContext,
		run.order.Rescheduled(contractAutoOrderService.now()))
}

// ContractAutoOrderExecutionApplication carries out queued auto orders; every replica runs it, and the queue makes sure each order is held by one at a time.
type ContractAutoOrderExecutionApplication struct {
	contractAutoOrderService *ContractAutoOrderService
}

func NewContractAutoOrderExecutionApplication(
	contractAutoOrderService *ContractAutoOrderService,
) *ContractAutoOrderExecutionApplication {
	return &ContractAutoOrderExecutionApplication{contractAutoOrderService: contractAutoOrderService}
}

func (contractAutoOrderExecutionApplication *ContractAutoOrderExecutionApplication) ExecuteDueAutoOrders(
	executionContext context.Context,
) (int, error) {
	return contractAutoOrderExecutionApplication.contractAutoOrderService.ExecuteDueAutoOrders(executionContext)
}
