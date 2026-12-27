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

func (accessUseCase *StrategyBotAccessUseCase) GetStrategyBot(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyBotDto, error) {
	bot, findError := accessUseCase.findOwnedBot(executionContext, viewerID, id)
	if findError != nil {
		return StrategyBotDto{}, findError
	}

	return bot.ToDto(), nil
}

// ReadReferencesTo counts the bots following a trading strategy and names the running ones, from one read so both refusals see the same moment.
// The caller has already established ownership of the strategy.
func (accessUseCase *StrategyBotAccessUseCase) ReadReferencesTo(
	executionContext context.Context, tradingStrategyID uint,
) (tradingstrategy.TradingStrategyReferencesDto, error) {
	bots, findError := accessUseCase.strategyBotRepository.FindAllByTradingStrategy(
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

// ReadReferencesToStrategyScript names only the owner's running bots, since those are the ones the owner can stop; bots only ever run their owner's scripts.
func (accessUseCase *StrategyBotAccessUseCase) ReadReferencesToStrategyScript(
	executionContext context.Context, ownerID uint, strategyScriptID uint,
) (strategyscript.StrategyScriptReferencesDto, error) {
	bots, findError := accessUseCase.strategyBotRepository.FindAllByStrategyScript(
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

// ReadAutoOrderBot answers for any owner's bot, since auto orders are carried out by the system rather than for a viewer.
func (accessUseCase *StrategyBotAccessUseCase) ReadAutoOrderBot(
	executionContext context.Context, strategyBotID uint, symbol string,
) (autoorder.AutoOrderBotVo, error) {
	bot, findError := accessUseCase.strategyBotRepository.FindOne(executionContext, strategyBotID)
	if findError != nil {
		return autoorder.AutoOrderBotVo{}, findError
	}

	return bot.ToAutoOrderBotVo(symbol), nil
}

// HaltForRefusedMessage halts under the row lock a round being booked also takes, so neither overwrites the other; a bot already stopped or gone is left as it is.
func (accessUseCase *StrategyBotAccessUseCase) HaltForRefusedMessage(
	executionContext context.Context, strategyBotID uint, refusal pendingmessage.PendingMessageAbandonReasonVo, refusedAt time.Time,
) error {
	return accessUseCase.transactionRepository.Atomically(executionContext,
		func(transactionContext context.Context) error {
			bot, findError := accessUseCase.strategyBotRepository.FindOneLocked(transactionContext, strategyBotID)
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

			return accessUseCase.strategyBotRepository.UpdateRunState(transactionContext, haltedBot)
		})
}

func (accessUseCase *StrategyBotAccessUseCase) ForgetSentSignal(
	executionContext context.Context, strategyBotID uint, symbol string, roundDueAt time.Time,
) error {
	return accessUseCase.strategyBotRepository.ForgetSentSignal(executionContext, strategyBotID, symbol, roundDueAt)
}

// findOwnedBot answers a stranger exactly as for a missing bot, so identifiers cannot be probed for existence.
func (accessUseCase *StrategyBotAccessUseCase) findOwnedBot(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyBot, error) {
	bot, findError := accessUseCase.strategyBotRepository.FindOne(executionContext, id)
	if findError != nil {
		return StrategyBot{}, findError
	}

	if bot.OwnerID != viewerID {
		return StrategyBot{}, StrategyBotNotFound(id)
	}

	return bot, nil
}
