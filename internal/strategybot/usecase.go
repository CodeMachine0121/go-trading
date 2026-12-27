package strategybot

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// StrategyBotUseCase is what an owner does with their own bots: keep them, start and stop them, let them use real money, and look back at their rounds.
type StrategyBotUseCase struct {
	accessUseCase                           *StrategyBotAccessUseCase
	strategyBotRepository                   IStrategyBotRepository
	strategyBotRunRecordRepository          IStrategyBotRunRecordRepository
	contractTradingSymbolReader             IContractTradingSymbolReader
	contractMaintenanceMarginTierRepository contractmarketdata.IContractMaintenanceMarginTierRepository
	// contractAutoOrderRepository tells what a bot's auto orders have not finished, and what each round's order came to.
	contractAutoOrderRepository autoorder.IContractAutoOrderRepository
	transactionRepository       ITransactionRepository
	tradingStrategyUseCase      *tradingstrategy.TradingStrategyUseCase
	telegramDeliveryUseCase     *telegramdelivery.TelegramDeliveryUseCase
	binanceTradingKeyUseCase    *binancetradingkey.BinanceTradingKeyUseCase
	pendingMessageUseCase       *pendingmessage.PendingMessageUseCase
	now                         func() time.Time
}

func NewStrategyBotUseCase(
	accessUseCase *StrategyBotAccessUseCase,
	strategyBotRepository IStrategyBotRepository,
	strategyBotRunRecordRepository IStrategyBotRunRecordRepository,
	contractTradingSymbolReader IContractTradingSymbolReader,
	contractMaintenanceMarginTierRepository contractmarketdata.IContractMaintenanceMarginTierRepository,
	contractAutoOrderRepository autoorder.IContractAutoOrderRepository,
	transactionRepository ITransactionRepository,
	tradingStrategyUseCase *tradingstrategy.TradingStrategyUseCase,
	telegramDeliveryUseCase *telegramdelivery.TelegramDeliveryUseCase,
	binanceTradingKeyUseCase *binancetradingkey.BinanceTradingKeyUseCase,
	pendingMessageUseCase *pendingmessage.PendingMessageUseCase,
	now func() time.Time,
) *StrategyBotUseCase {
	return &StrategyBotUseCase{
		accessUseCase:                           accessUseCase,
		strategyBotRepository:                   strategyBotRepository,
		strategyBotRunRecordRepository:          strategyBotRunRecordRepository,
		contractTradingSymbolReader:             contractTradingSymbolReader,
		contractMaintenanceMarginTierRepository: contractMaintenanceMarginTierRepository,
		contractAutoOrderRepository:             contractAutoOrderRepository,
		transactionRepository:                   transactionRepository,
		tradingStrategyUseCase:                  tradingStrategyUseCase,
		telegramDeliveryUseCase:                 telegramDeliveryUseCase,
		binanceTradingKeyUseCase:                binanceTradingKeyUseCase,
		pendingMessageUseCase:                   pendingMessageUseCase,
		now:                                     now,
	}
}

// CreateStrategyBot saves a new, stopped bot of the viewer's.
func (botUseCase *StrategyBotUseCase) CreateStrategyBot(
	executionContext context.Context, viewerID uint, writeDto StrategyBotWriteDto,
) (StrategyBotDto, error) {
	followedTradingStrategy, readError := botUseCase.readFollowedTradingStrategy(
		executionContext, viewerID, writeDto.TradingStrategyID)
	if readError != nil {
		return StrategyBotDto{}, readError
	}

	// Clearing the ID stops a create from overwriting an existing (possibly foreign) bot.
	writeDto.ID, writeDto.OwnerID = 0, viewerID

	strategyBotDomain, validationError := botUseCase.settle(executionContext, writeDto, followedTradingStrategy)
	if validationError != nil {
		return StrategyBotDto{}, validationError
	}

	savedBot, saveError := botUseCase.strategyBotRepository.Save(executionContext, strategyBotDomain.ToEntity())
	if saveError != nil {
		return StrategyBotDto{}, saveError
	}

	return savedBot.ToDto(), nil
}

// ListStrategyBots returns the owner's bots, optionally narrowed to one market kind; an unknown kind is refused so it cannot read as "you have none".
func (botUseCase *StrategyBotUseCase) ListStrategyBots(
	executionContext context.Context, ownerID uint, marketDataKind string,
) ([]StrategyBotDto, error) {
	narrowsToKind := strings.TrimSpace(marketDataKind) != ""

	wantedKind, kindError := market.NewMarketDataKindDomain(marketDataKind)
	if kindError != nil {
		return nil, fmt.Errorf("%w: %w", ErrStrategyBotValidation, kindError)
	}

	bots, findError := botUseCase.strategyBotRepository.FindAllByOwner(
		executionContext, ownerID)
	if findError != nil {
		return nil, findError
	}

	botDtos := make([]StrategyBotDto, 0, len(bots))
	for _, bot := range bots {
		botDto := bot.ToDto()
		if narrowsToKind && botDto.MarketDataKind != string(wantedKind.Value()) {
			continue
		}

		botDtos = append(botDtos, botDto)
	}

	return botDtos, nil
}

func (botUseCase *StrategyBotUseCase) GetStrategyBot(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyBotDto, error) {
	return botUseCase.accessUseCase.GetStrategyBot(executionContext, viewerID, id)
}

// UpdateStrategyBot rewrites a stopped bot under the same rules as creation, keeping the market kind it was created with.
func (botUseCase *StrategyBotUseCase) UpdateStrategyBot(
	executionContext context.Context, viewerID uint, writeDto StrategyBotWriteDto,
) (StrategyBotDto, error) {
	followedTradingStrategy, readError := botUseCase.readFollowedTradingStrategy(
		executionContext, viewerID, writeDto.TradingStrategyID)
	if readError != nil {
		return StrategyBotDto{}, readError
	}

	storedBot, findError := botUseCase.accessUseCase.findOwnedBot(executionContext, viewerID, writeDto.ID)
	if findError != nil {
		return StrategyBotDto{}, findError
	}

	retainingWriteDto, retainError := NewStrategyBotRewriteDomain(storedBot).Retaining(writeDto)
	if retainError != nil {
		return StrategyBotDto{}, retainError
	}

	strategyBotDomain, validationError := botUseCase.settle(executionContext, retainingWriteDto, followedTradingStrategy)
	if validationError != nil {
		return StrategyBotDto{}, validationError
	}

	savedBot := StrategyBot{}
	// Locked, so the bot and the symbols checked are the ones the save replaces: a start, an auto order or a position may have come meanwhile.
	transactionError := botUseCase.transactionRepository.Atomically(executionContext,
		func(transactionContext context.Context) error {
			lockedBot, lockError := botUseCase.strategyBotRepository.FindOneLocked(transactionContext, storedBot.ID)
			if lockError != nil {
				return lockError
			}

			rewrite := NewStrategyBotRewriteDomain(lockedBot)
			if refusal := rewrite.RequireAllowing(strategyBotDomain); refusal != nil {
				return refusal
			}

			for _, watchedSymbolRewrite := range rewrite.WatchedSymbolRewrites(strategyBotDomain) {
				hasUnsettledAutoOrder, unsettledError := botUseCase.contractAutoOrderRepository.ExistsUnsettled(
					transactionContext, lockedBot.ID, watchedSymbolRewrite.Symbol())
				if unsettledError != nil {
					return unsettledError
				}
				if refusal := watchedSymbolRewrite.RequireAllowed(hasUnsettledAutoOrder); refusal != nil {
					return refusal
				}
			}

			saved, saveError := botUseCase.strategyBotRepository.Save(transactionContext, strategyBotDomain.ToEntity())
			savedBot = saved

			return saveError
		})
	if transactionError != nil {
		return StrategyBotDto{}, transactionError
	}

	return savedBot.ToDto(), nil
}

// DeleteStrategyBot removes the viewer's bot even while running, since a deleted bot is never picked up again; an entry order still resting at the venue keeps it, since nothing would look after that order once the bot is gone.
func (botUseCase *StrategyBotUseCase) DeleteStrategyBot(
	executionContext context.Context, viewerID uint, id uint,
) error {
	if _, findError := botUseCase.accessUseCase.findOwnedBot(executionContext, viewerID, id); findError != nil {
		return findError
	}

	hasOutstandingEntry, entryError := botUseCase.contractAutoOrderRepository.ExistsOutstandingEntry(
		executionContext, id)
	if entryError != nil {
		return entryError
	}
	if hasOutstandingEntry {
		return StrategyBotAutoOrderEntryOutstanding()
	}

	return botUseCase.strategyBotRepository.Delete(executionContext, id)
}

// StartStrategyBot starts the bot, due immediately; starting a running bot is a no-op that keeps its sent-signal memory and announces nothing.
func (botUseCase *StrategyBotUseCase) StartStrategyBot(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyBotDto, error) {
	deliverySetting, deliveryError := botUseCase.telegramDeliveryUseCase.GetDeliverySetting(executionContext, viewerID)
	if deliveryError != nil {
		return StrategyBotDto{}, deliveryError
	}

	storedBot, findError := botUseCase.accessUseCase.findOwnedBot(executionContext, viewerID, id)
	if findError != nil {
		return StrategyBotDto{}, findError
	}

	runState := NewStrategyBotRunStateDomain(storedBot)
	if runState.IsRunning() {
		return storedBot.ToDto(), nil
	}

	runningBotCount, countError := botUseCase.strategyBotRepository.CountRunningByOwner(executionContext, storedBot.OwnerID)
	if countError != nil {
		return StrategyBotDto{}, countError
	}

	if startableError := runState.RequireStartable(deliverySetting.Configured, runningBotCount); startableError != nil {
		return StrategyBotDto{}, startableError
	}

	startedBot := runState.Start(botUseCase.now())
	if updateError := botUseCase.strategyBotRepository.UpdateRunState(executionContext, startedBot); updateError != nil {
		return StrategyBotDto{}, updateError
	}

	startedBotDto := startedBot.ToDto()
	botUseCase.announce(executionContext, startedBotDto, NewStrategyBotLifecycleMessageDomain(
		startedBotDto.Name, startedBotDto.MarketDataKind, startedBotDto.Symbols(), StrategyBotHaltNone).StartedText())

	return startedBotDto, nil
}

// StopStrategyBot stops the bot; stopping a stopped bot is not a failure, clears why it halted and announces nothing.
func (botUseCase *StrategyBotUseCase) StopStrategyBot(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyBotDto, error) {
	storedBot, findError := botUseCase.accessUseCase.findOwnedBot(executionContext, viewerID, id)
	if findError != nil {
		return StrategyBotDto{}, findError
	}

	runState := NewStrategyBotRunStateDomain(storedBot)
	stoppedBot := runState.Stop()
	if updateError := botUseCase.strategyBotRepository.UpdateRunState(executionContext, stoppedBot); updateError != nil {
		return StrategyBotDto{}, updateError
	}

	stoppedBotDto := stoppedBot.ToDto()
	if runState.IsRunning() {
		botUseCase.announce(executionContext, stoppedBotDto, NewStrategyBotLifecycleMessageDomain(
			stoppedBotDto.Name, stoppedBotDto.MarketDataKind, stoppedBotDto.Symbols(), StrategyBotHaltNone).StoppedText())
	}

	return stoppedBotDto, nil
}

// EnableAutoOrder switches the viewer's bot's auto order on when the viewer's trading key covers its kind; already on is not a failure, and running or stopped makes no difference.
func (botUseCase *StrategyBotUseCase) EnableAutoOrder(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyBotDto, error) {
	binanceTradingKeyStatus, statusError := botUseCase.binanceTradingKeyUseCase.GetTradingKeyStatus(executionContext, viewerID)
	if statusError != nil {
		return StrategyBotDto{}, statusError
	}

	storedBot, findError := botUseCase.accessUseCase.findOwnedBot(executionContext, viewerID, id)
	if findError != nil {
		return StrategyBotDto{}, findError
	}

	autoOrder := NewStrategyBotAutoOrderDomain(storedBot)
	if enableableError := autoOrder.RequireEnableable(binanceTradingKeyStatus); enableableError != nil {
		return StrategyBotDto{}, enableableError
	}
	if autoOrder.IsEnabled() {
		return storedBot.ToDto(), nil
	}

	if enableError := botUseCase.strategyBotRepository.EnableAutoOrder(
		executionContext, id, storedBot.OwnerID, binanceTradingKeyStatus.ConfiguredAt); enableError != nil {
		return StrategyBotDto{}, enableError
	}

	storedBot.AutoOrderEnabled = true

	return storedBot.ToDto(), nil
}

// DisableAutoOrder is the emergency brake, so nothing but ownership is ever checked.
func (botUseCase *StrategyBotUseCase) DisableAutoOrder(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyBotDto, error) {
	storedBot, findError := botUseCase.accessUseCase.findOwnedBot(executionContext, viewerID, id)
	if findError != nil {
		return StrategyBotDto{}, findError
	}

	if disableError := botUseCase.strategyBotRepository.DisableAutoOrder(
		executionContext, id); disableError != nil {
		return StrategyBotDto{}, disableError
	}

	storedBot.AutoOrderEnabled = false

	return storedBot.ToDto(), nil
}

// ListRunRecords returns the bot's remembered rounds, newest first, to its owner only; a symbol narrows them to that symbol's, read the way symbols are stored.
func (botUseCase *StrategyBotUseCase) ListRunRecords(
	executionContext context.Context, viewerID uint, id uint, symbol string,
) ([]StrategyBotRunRecordDto, error) {
	if _, findError := botUseCase.accessUseCase.findOwnedBot(executionContext, viewerID, id); findError != nil {
		return nil, findError
	}

	narrowedSymbol := ""
	if strings.TrimSpace(symbol) != "" {
		tradingSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(symbol))
		if symbolError != nil {
			return nil, fmt.Errorf("%w: %w", ErrStrategyBotValidation, symbolError)
		}
		narrowedSymbol = tradingSymbol.Value()
	}

	runRecords, listError := botUseCase.strategyBotRunRecordRepository.FindLatestByBot(
		executionContext, id, narrowedSymbol)
	if listError != nil {
		return nil, listError
	}

	runNumbers := make([]int, 0, len(runRecords))
	for _, runRecord := range runRecords {
		runNumbers = append(runNumbers, runRecord.RunNumber)
	}

	contractAutoOrders, findOrdersError := botUseCase.contractAutoOrderRepository.FindByBotRunNumbers(
		executionContext, id, runNumbers)
	if findOrdersError != nil {
		return nil, findOrdersError
	}

	autoOrderResults := map[int]autoorder.ContractAutoOrderResultDto{}
	for _, contractAutoOrder := range contractAutoOrders {
		autoOrderResults[contractAutoOrder.RunNumber] = autoorder.NewContractAutoOrderDomain(contractAutoOrder).ToResultDto()
	}

	runRecordDtos := make([]StrategyBotRunRecordDto, 0, len(runRecords))
	for _, runRecord := range runRecords {
		runRecordDto := runRecord.ToDto()
		if autoOrderResult, hasAutoOrder := autoOrderResults[runRecord.RunNumber]; hasAutoOrder {
			runRecordDto.AutoOrder = &autoOrderResult
		}
		runRecordDtos = append(runRecordDtos, runRecordDto)
	}

	return runRecordDtos, nil
}

// announce queues a bot notification and only logs a failure, since the action it reports has already happened.
func (botUseCase *StrategyBotUseCase) announce(executionContext context.Context, botDto StrategyBotDto, text string) {
	if enqueueError := botUseCase.pendingMessageUseCase.EnqueueLifecycleMessage(
		executionContext, pendingmessage.LifecycleMessageDto{
			StrategyBotID: botDto.ID, RecipientUserID: botDto.OwnerID, Text: text,
		}); enqueueError != nil {
		log.Printf("strategy bot %d: could not queue its notification: %v", botDto.ID, enqueueError)
	}
}

// readFollowedTradingStrategy fails for someone else's strategy with the same error as a missing one, so the field can't probe other users' strategies; naming nothing passes here.
func (botUseCase *StrategyBotUseCase) readFollowedTradingStrategy(
	executionContext context.Context, viewerID uint, tradingStrategyID uint,
) (tradingstrategy.TradingStrategyDto, error) {
	if tradingStrategyID == 0 {
		return tradingstrategy.TradingStrategyDto{}, nil
	}

	return botUseCase.tradingStrategyUseCase.GetTradingStrategy(
		executionContext, viewerID, tradingStrategyID)
}

// settle applies every save rule for both create and update, so a bot cannot be rewritten into something that could never have been created.
func (botUseCase *StrategyBotUseCase) settle(
	executionContext context.Context, writeDto StrategyBotWriteDto,
	followedTradingStrategy tradingstrategy.TradingStrategyDto,
) (StrategyBotDomain, error) {
	strategyBotDomain, validationError := NewStrategyBotDomain(writeDto)
	if validationError != nil {
		return StrategyBotDomain{}, validationError
	}

	if followError := strategyBotDomain.RequireFollowing(
		followedTradingStrategy.MarketDataKind); followError != nil {
		return StrategyBotDomain{}, followError
	}

	if !strategyBotDomain.WatchesContracts() {
		return strategyBotDomain, nil
	}

	// Every symbol must pass, since each one trades with the bot's whole plan.
	for _, symbol := range strategyBotDomain.Symbols() {
		contractTradingSymbol, isRegistered, findSymbolError := botUseCase.
			contractTradingSymbolReader.FindBySymbol(executionContext, symbol)
		if findSymbolError != nil {
			return StrategyBotDomain{}, findSymbolError
		}

		maintenanceMarginTiers, findTiersError := botUseCase.
			contractMaintenanceMarginTierRepository.FindBySymbol(executionContext, symbol)
		if findTiersError != nil {
			return StrategyBotDomain{}, findTiersError
		}

		if admitError := NewContractStrategyBotMarketDomain(
			symbol, contractTradingSymbol, isRegistered, maintenanceMarginTiers,
		).Admit(strategyBotDomain.Leverage()); admitError != nil {
			return StrategyBotDomain{}, admitError
		}
	}

	return strategyBotDomain, nil
}
