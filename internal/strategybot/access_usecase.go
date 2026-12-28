package strategybot

import (
	"context"
	"errors"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// StrategyBotAccessUseCase answers what the other features ask of the stored bots, and finds a viewer's own. It needs nothing
// but storage, so it can be built before the features that ask it.
type StrategyBotAccessUseCase struct {
	strategyBotRepository IStrategyBotRepository
	transactionRepository ITransactionRepository
}

func NewStrategyBotAccessUseCase(
	strategyBotRepository IStrategyBotRepository, transactionRepository ITransactionRepository,
) *StrategyBotAccessUseCase {
	return &StrategyBotAccessUseCase{
		strategyBotRepository: strategyBotRepository, transactionRepository: transactionRepository,
	}
}

func (u *StrategyBotAccessUseCase) Get(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyBotDto, error) {
	bot, findError := u.findOwnedBot(executionContext, viewerID, id)
	if findError != nil {
		return StrategyBotDto{}, findError
	}

	return bot.ToDto(), nil
}

// GetReferencesTo counts the bots following a trading strategy and names the running ones, from one read so both refusals see the same moment.
// The caller has already established ownership of the strategy.
func (u *StrategyBotAccessUseCase) GetReferencesTo(
	executionContext context.Context, tradingStrategyID uint,
) (tradingstrategy.TradingStrategyReferencesDto, error) {
	bots, findError := u.strategyBotRepository.ListByTradingStrategy(
		executionContext, tradingStrategyID)
	if findError != nil {
		return tradingstrategy.TradingStrategyReferencesDto{}, findError
	}

	runningBotNames := make([]string, 0, len(bots))
	for _, bot := range bots {
		if StrategyBotRunStateVo(bot.RunState) == StrategyBotRunning {
			runningBotNames = append(runningBotNames, bot.Name)
		}
	}

	return tradingstrategy.TradingStrategyReferencesDto{
		TotalCount:      len(bots),
		RunningBotNames: runningBotNames,
	}, nil
}

// GetReferencesToStrategyScript names only the owner's running bots, since those are the ones the owner can stop; bots only ever run their owner's scripts.
func (u *StrategyBotAccessUseCase) GetReferencesToStrategyScript(
	executionContext context.Context, ownerID uint, strategyScriptID uint,
) (strategyscript.StrategyScriptReferencesDto, error) {
	bots, findError := u.strategyBotRepository.ListByStrategyScript(
		executionContext, strategyScriptID)
	if findError != nil {
		return strategyscript.StrategyScriptReferencesDto{}, findError
	}

	runningBotNames := make([]string, 0, len(bots))
	for _, bot := range bots {
		if bot.OwnerID == ownerID && StrategyBotRunStateVo(bot.RunState) == StrategyBotRunning {
			runningBotNames = append(runningBotNames, bot.Name)
		}
	}

	return strategyscript.StrategyScriptReferencesDto{
		TotalCount:      len(bots),
		RunningBotNames: runningBotNames,
	}, nil
}

// GetAutoOrderBot answers for any owner's bot, since auto orders are carried out by the system rather than for a viewer.
func (u *StrategyBotAccessUseCase) GetAutoOrderBot(
	executionContext context.Context, strategyBotID uint, symbol string,
) (autoorder.AutoOrderBotVo, error) {
	bot, findError := u.strategyBotRepository.FindByID(executionContext, strategyBotID)
	if findError != nil {
		return autoorder.AutoOrderBotVo{}, findError
	}

	return bot.ToAutoOrderBotVo(symbol), nil
}

// HaltForRefusedMessage halts under the row lock a round being booked also takes, so neither overwrites the other; a bot already stopped or gone is left as it is.
func (u *StrategyBotAccessUseCase) HaltForRefusedMessage(
	executionContext context.Context, strategyBotID uint, refusal pendingmessage.PendingMessageAbandonReasonVo, refusedAt time.Time,
) error {
	return u.transactionRepository.Atomically(executionContext,
		func(transactionContext context.Context) error {
			bot, findError := u.strategyBotRepository.FindByIDLocked(transactionContext, strategyBotID)
			if errors.Is(findError, ErrStrategyBotNotFound) {
				return nil
			}
			if findError != nil {
				return findError
			}

			runState := NewStrategyBotRunStateDomain(bot)
			if !runState.IsRunning() {
				return nil
			}

			haltedBot, haltError := runState.HaltForRefusedMessage(refusal, refusedAt)
			if haltError != nil {
				return haltError
			}

			return u.strategyBotRepository.UpdateRunState(transactionContext, haltedBot)
		})
}

func (u *StrategyBotAccessUseCase) ForgetSentSignal(
	executionContext context.Context, strategyBotID uint, symbol string, roundDueAt time.Time,
) error {
	return u.strategyBotRepository.ForgetSentSignal(executionContext, strategyBotID, symbol, roundDueAt)
}

// findOwnedBot answers a stranger exactly as for a missing bot, so identifiers cannot be probed for existence.
func (u *StrategyBotAccessUseCase) findOwnedBot(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyBot, error) {
	bot, findError := u.strategyBotRepository.FindByID(executionContext, id)
	if findError != nil {
		return StrategyBot{}, findError
	}

	if bot.OwnerID != viewerID {
		return StrategyBot{}, StrategyBotNotFound(id)
	}

	return bot, nil
}
