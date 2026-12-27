package strategybot

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// It deliberately cannot reach scripts, K candles or Telegram (the application layer joins those); the contract readers are needed only to validate contract bots and plan contract positions.
type StrategyBotService struct {
	accessUseCase                           *StrategyBotAccessUseCase
	strategyBotRepository                   IStrategyBotRepository
	strategyBotRunRecordRepository          IStrategyBotRunRecordRepository
	contractTradingSymbolReader             IContractTradingSymbolReader
	contractMaintenanceMarginTierRepository contractmarketdata.IContractMaintenanceMarginTierRepository
	// contractAutoOrderRepository reads auto orders' results back beside their rounds.
	contractAutoOrderRepository autoorder.IContractAutoOrderRepository
	transactionRepository       ITransactionRepository
	now                         func() time.Time
}

func NewStrategyBotService(
	accessUseCase *StrategyBotAccessUseCase,
	strategyBotRepository IStrategyBotRepository,
	strategyBotRunRecordRepository IStrategyBotRunRecordRepository,
	contractTradingSymbolReader IContractTradingSymbolReader,
	contractMaintenanceMarginTierRepository contractmarketdata.IContractMaintenanceMarginTierRepository,
	contractAutoOrderRepository autoorder.IContractAutoOrderRepository,
	transactionRepository ITransactionRepository,
	now func() time.Time,
) *StrategyBotService {
	return &StrategyBotService{
		accessUseCase:                           accessUseCase,
		strategyBotRepository:                   strategyBotRepository,
		strategyBotRunRecordRepository:          strategyBotRunRecordRepository,
		contractTradingSymbolReader:             contractTradingSymbolReader,
		contractMaintenanceMarginTierRepository: contractMaintenanceMarginTierRepository,
		contractAutoOrderRepository:             contractAutoOrderRepository,
		transactionRepository:                   transactionRepository,
		now:                                     now,
	}
}

// CreateStrategyBot saves a new, stopped bot; the followed trading strategy's ownership is checked by the caller, and here only its market kind must match.
func (strategyBotService *StrategyBotService) CreateStrategyBot(
	executionContext context.Context, writeDto StrategyBotWriteDto,
	followedTradingStrategy tradingstrategy.TradingStrategyDto,
) (StrategyBotDto, error) {
	// Clearing the ID stops a create from overwriting an existing (possibly foreign) bot.
	writeDto.ID = 0

	strategyBotDomain, validationError := strategyBotService.settle(
		executionContext, writeDto, followedTradingStrategy)
	if validationError != nil {
		return StrategyBotDto{}, validationError
	}

	savedBot, saveError := strategyBotService.strategyBotRepository.Save(
		executionContext, strategyBotDomain.ToEntity())
	if saveError != nil {
		return StrategyBotDto{}, saveError
	}

	return savedBot.ToDto(), nil
}

// ListStrategyBots returns the owner's bots, optionally narrowed to one market kind; an unknown kind is refused so it cannot read as "you have none".
func (strategyBotService *StrategyBotService) ListStrategyBots(
	executionContext context.Context, ownerID uint, marketDataKind string,
) ([]StrategyBotDto, error) {
	narrowsToKind := strings.TrimSpace(marketDataKind) != ""

	wantedKind, kindError := market.NewMarketDataKindDomain(marketDataKind)
	if kindError != nil {
		return nil, fmt.Errorf("%w: %w", ErrStrategyBotValidation, kindError)
	}

	bots, findError := strategyBotService.strategyBotRepository.FindAllByOwner(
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

// UpdateStrategyBot rewrites a stopped bot under the same rules as creation, keeping the market kind it was created with.
func (strategyBotService *StrategyBotService) UpdateStrategyBot(
	executionContext context.Context, viewerID uint, writeDto StrategyBotWriteDto,
	followedTradingStrategy tradingstrategy.TradingStrategyDto,
) (StrategyBotDto, error) {
	storedBot, findError := strategyBotService.accessUseCase.findOwnedBot(
		executionContext, viewerID, writeDto.ID)
	if findError != nil {
		return StrategyBotDto{}, findError
	}

	if editableError := NewStrategyBotRunStateDomain(storedBot).RequireEditable(); editableError != nil {
		return StrategyBotDto{}, editableError
	}

	// The owner always comes from storage, so a bot cannot change hands.
	writeDto.OwnerID = storedBot.OwnerID

	// Read through the kind domain so bots stored before the choice existed keep their original kind.
	storedKind, storedKindError := market.NewMarketDataKindDomain(storedBot.MarketDataKind)
	if storedKindError != nil {
		return StrategyBotDto{}, fmt.Errorf("%w: %w", ErrStrategyBotValidation, storedKindError)
	}

	retainedKind, retainError := NewStrategyBotMarketDataKindDomain(storedKind).
		Retaining(writeDto.MarketDataKind)
	if retainError != nil {
		return StrategyBotDto{}, retainError
	}
	writeDto.MarketDataKind = string(retainedKind.Value())

	writeDto.RetainedCapitalAllocations = storedBot.CapitalAllocationDtos()

	if !writeDto.AutoOrderEntrySlippageTolerancePercentage.Valid {
		writeDto.AutoOrderEntrySlippageTolerancePercentage = decimal.NewNullDecimal(
			storedBot.AutoOrderEntrySlippageTolerancePercentage)
	}

	// What a rewrite leaves out keeps what is stored, so renaming a bot never turns it around or silences it.
	writeDto.RetainedContractTradingMode = storedBot.ContractTradingMode
	retainedNotifications := storedBot.NotificationsDto()
	writeDto.RetainedNotifications = &retainedNotifications

	strategyBotDomain, validationError := strategyBotService.settle(
		executionContext, writeDto, followedTradingStrategy)
	if validationError != nil {
		return StrategyBotDto{}, validationError
	}

	savedBot := StrategyBot{}
	// Locked, so the symbols checked for removal are the ones the save replaces.
	transactionError := strategyBotService.transactionRepository.Atomically(executionContext,
		func(transactionContext context.Context) error {
			lockedBot, lockError := strategyBotService.strategyBotRepository.FindOneLocked(transactionContext, storedBot.ID)
			if lockError != nil {
				return lockError
			}
			// Asked again under the lock, since a start pressed meanwhile would have the symbols change under a running round.
			if editableError := NewStrategyBotRunStateDomain(lockedBot).RequireEditable(); editableError != nil {
				return editableError
			}

			// Asked under the lock too, since auto orders may have been switched on or a position opened meanwhile.
			if strategyBotDomain.ChangesTradingDirectionOf(lockedBot) {
				if lockedBot.AutoOrderEnabled {
					return fmt.Errorf("%w: 自動下單開著時不能改交易方向——請先到網頁上這台機器人的詳細頁關掉自動下單",
						ErrStrategyBotTradingDirectionAutoOrderOn)
				}

				for _, watchedSymbol := range lockedBot.WatchedSymbols {
					hasUnsettledAutoOrder, unsettledError := strategyBotService.contractAutoOrderRepository.ExistsUnsettled(
						transactionContext, lockedBot.ID, watchedSymbol.Symbol)
					if unsettledError != nil {
						return unsettledError
					}
					if flatError := NewStrategyBotWatchedSymbolDomain(watchedSymbol).
						RequireFlatForDirectionChange(hasUnsettledAutoOrder); flatError != nil {
						return flatError
					}
				}
			}

			for _, droppedSymbol := range strategyBotDomain.WatchedSymbolsDroppedFrom(lockedBot) {
				hasUnsettledAutoOrder, unsettledError := strategyBotService.contractAutoOrderRepository.ExistsUnsettled(
					transactionContext, lockedBot.ID, droppedSymbol.Symbol())
				if unsettledError != nil {
					return unsettledError
				}
				if removableError := droppedSymbol.RequireRemovable(hasUnsettledAutoOrder); removableError != nil {
					return removableError
				}
			}

			saved, saveError := strategyBotService.strategyBotRepository.Save(
				transactionContext, strategyBotDomain.ToEntity())
			savedBot = saved

			return saveError
		})
	if transactionError != nil {
		return StrategyBotDto{}, transactionError
	}

	return savedBot.ToDto(), nil
}

// DeleteStrategyBot removes the viewer's bot even while running, since a deleted bot is never picked up again; an entry order still resting at the venue keeps it, since nothing would look after that order once the bot is gone.
func (strategyBotService *StrategyBotService) DeleteStrategyBot(
	executionContext context.Context, viewerID uint, id uint,
) error {
	if _, findError := strategyBotService.accessUseCase.findOwnedBot(executionContext, viewerID, id); findError != nil {
		return findError
	}

	hasOutstandingEntry, entryError := strategyBotService.contractAutoOrderRepository.ExistsOutstandingEntry(
		executionContext, id)
	if entryError != nil {
		return entryError
	}
	if hasOutstandingEntry {
		return StrategyBotAutoOrderEntryOutstanding()
	}

	return strategyBotService.strategyBotRepository.Delete(executionContext, id)
}

// StartStrategyBot starts the bot, due immediately, and reports whether this call changed its state so a repeated press does not announce twice.
// The caller answers whether a delivery setting exists; starting a running bot is a no-op that keeps its sent-signal memory.
func (strategyBotService *StrategyBotService) StartStrategyBot(
	executionContext context.Context, viewerID uint, id uint, hasDeliverySetting bool,
) (StrategyBotDto, bool, error) {
	storedBot, findError := strategyBotService.accessUseCase.findOwnedBot(executionContext, viewerID, id)
	if findError != nil {
		return StrategyBotDto{}, false, findError
	}

	runStateDomain := NewStrategyBotRunStateDomain(storedBot)
	if runStateDomain.IsRunning() {
		return storedBot.ToDto(), false, nil
	}

	runningBotCount, countError := strategyBotService.strategyBotRepository.CountRunningByOwner(
		executionContext, storedBot.OwnerID)
	if countError != nil {
		return StrategyBotDto{}, false, countError
	}

	if startableError := runStateDomain.RequireStartable(
		hasDeliverySetting, runningBotCount); startableError != nil {
		return StrategyBotDto{}, false, startableError
	}

	startedBot := runStateDomain.Start(strategyBotService.now())
	if updateError := strategyBotService.strategyBotRepository.UpdateRunState(
		executionContext, startedBot); updateError != nil {
		return StrategyBotDto{}, false, updateError
	}

	return startedBot.ToDto(), true, nil
}

// StopStrategyBot stops the bot, reporting whether this call changed its state; stopping a stopped bot is not a failure.
func (strategyBotService *StrategyBotService) StopStrategyBot(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyBotDto, bool, error) {
	storedBot, findError := strategyBotService.accessUseCase.findOwnedBot(executionContext, viewerID, id)
	if findError != nil {
		return StrategyBotDto{}, false, findError
	}

	runStateDomain := NewStrategyBotRunStateDomain(storedBot)
	wasRunning := runStateDomain.IsRunning()

	stoppedBot := runStateDomain.Stop()
	if updateError := strategyBotService.strategyBotRepository.UpdateRunState(
		executionContext, stoppedBot); updateError != nil {
		return StrategyBotDto{}, false, updateError
	}

	return stoppedBot.ToDto(), wasRunning, nil
}

// EnableAutoOrder switches the viewer's bot's auto order on when the caller-read key covers its kind; already on is not a failure, and running or stopped makes no difference.
func (strategyBotService *StrategyBotService) EnableAutoOrder(
	executionContext context.Context, viewerID uint, id uint,
	binanceTradingKeyStatus binancetradingkey.BinanceTradingKeyStatusDto,
) (StrategyBotDto, error) {
	storedBot, findError := strategyBotService.accessUseCase.findOwnedBot(executionContext, viewerID, id)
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

	if enableError := strategyBotService.strategyBotRepository.EnableAutoOrder(
		executionContext, id, storedBot.OwnerID, binanceTradingKeyStatus.ConfiguredAt); enableError != nil {
		return StrategyBotDto{}, enableError
	}

	storedBot.AutoOrderEnabled = true

	return storedBot.ToDto(), nil
}

// DisableAutoOrder is the emergency brake, so nothing but ownership is ever checked.
func (strategyBotService *StrategyBotService) DisableAutoOrder(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyBotDto, error) {
	storedBot, findError := strategyBotService.accessUseCase.findOwnedBot(executionContext, viewerID, id)
	if findError != nil {
		return StrategyBotDto{}, findError
	}

	if disableError := strategyBotService.strategyBotRepository.DisableAutoOrder(
		executionContext, id); disableError != nil {
		return StrategyBotDto{}, disableError
	}

	storedBot.AutoOrderEnabled = false

	return storedBot.ToDto(), nil
}

// WriteStartedMessage and WriteStoppedMessage write the bot's lifecycle messages, a domain decision the sending layer cannot make itself.
func (strategyBotService *StrategyBotService) WriteStartedMessage(
	botDto StrategyBotDto,
) string {
	return NewStrategyBotLifecycleMessageDomain(
		botDto.Name, botDto.MarketDataKind, botDto.Symbols(), StrategyBotHaltNone).StartedText()
}

func (strategyBotService *StrategyBotService) WriteStoppedMessage(
	botDto StrategyBotDto,
) string {
	return NewStrategyBotLifecycleMessageDomain(
		botDto.Name, botDto.MarketDataKind, botDto.Symbols(),
		StrategyBotHaltReasonVo(botDto.HaltReason)).StoppedText()
}

// ListRunRecords returns the bot's remembered rounds, newest first, to its owner only; a symbol narrows them to that symbol's, read the way symbols are stored.
func (strategyBotService *StrategyBotService) ListRunRecords(
	executionContext context.Context, viewerID uint, id uint, symbol string,
) ([]StrategyBotRunRecordDto, error) {
	if _, findError := strategyBotService.accessUseCase.findOwnedBot(executionContext, viewerID, id); findError != nil {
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

	runRecords, listError := strategyBotService.strategyBotRunRecordRepository.FindLatestByBot(
		executionContext, id, narrowedSymbol)
	if listError != nil {
		return nil, listError
	}

	runNumbers := make([]int, 0, len(runRecords))
	for _, runRecord := range runRecords {
		runNumbers = append(runNumbers, runRecord.RunNumber)
	}

	contractAutoOrders, findOrdersError := strategyBotService.contractAutoOrderRepository.FindByBotRunNumbers(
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

// settle applies every save rule for both create and update, so a bot cannot be rewritten into something that could never have been created.
func (strategyBotService *StrategyBotService) settle(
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
		contractTradingSymbol, isRegistered, findSymbolError := strategyBotService.
			contractTradingSymbolReader.FindBySymbol(executionContext, symbol)
		if findSymbolError != nil {
			return StrategyBotDomain{}, findSymbolError
		}

		maintenanceMarginTiers, findTiersError := strategyBotService.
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

// StrategyBotApplication joins the bot, trading strategy, delivery, trading key and pending message services for the bot's own use cases.
type StrategyBotApplication struct {
	strategyBotService       *StrategyBotService
	tradingStrategyUseCase   *tradingstrategy.TradingStrategyUseCase
	telegramDeliveryUseCase  *telegramdelivery.TelegramDeliveryUseCase
	binanceTradingKeyUseCase *binancetradingkey.BinanceTradingKeyUseCase
	pendingMessageUseCase    *pendingmessage.PendingMessageUseCase
}

func NewStrategyBotApplication(
	strategyBotService *StrategyBotService,
	tradingStrategyUseCase *tradingstrategy.TradingStrategyUseCase,
	telegramDeliveryUseCase *telegramdelivery.TelegramDeliveryUseCase,
	binanceTradingKeyUseCase *binancetradingkey.BinanceTradingKeyUseCase,
	pendingMessageUseCase *pendingmessage.PendingMessageUseCase,
) *StrategyBotApplication {
	return &StrategyBotApplication{
		strategyBotService:       strategyBotService,
		tradingStrategyUseCase:   tradingStrategyUseCase,
		telegramDeliveryUseCase:  telegramDeliveryUseCase,
		binanceTradingKeyUseCase: binanceTradingKeyUseCase,
		pendingMessageUseCase:    pendingMessageUseCase,
	}
}

func (strategyBotApplication *StrategyBotApplication) CreateStrategyBot(
	executionContext context.Context, viewerID uint, writeDto StrategyBotWriteDto,
) (StrategyBotDto, error) {
	writeDto.OwnerID = viewerID

	followedTradingStrategy, readError := strategyBotApplication.readFollowedTradingStrategy(
		executionContext, viewerID, writeDto.TradingStrategyID)
	if readError != nil {
		return StrategyBotDto{}, readError
	}

	return strategyBotApplication.strategyBotService.CreateStrategyBot(
		executionContext, writeDto, followedTradingStrategy)
}

func (strategyBotApplication *StrategyBotApplication) UpdateStrategyBot(
	executionContext context.Context, viewerID uint, writeDto StrategyBotWriteDto,
) (StrategyBotDto, error) {
	followedTradingStrategy, readError := strategyBotApplication.readFollowedTradingStrategy(
		executionContext, viewerID, writeDto.TradingStrategyID)
	if readError != nil {
		return StrategyBotDto{}, readError
	}

	return strategyBotApplication.strategyBotService.UpdateStrategyBot(
		executionContext, viewerID, writeDto, followedTradingStrategy)
}

func (strategyBotApplication *StrategyBotApplication) ListStrategyBots(
	executionContext context.Context, viewerID uint, marketDataKind string,
) ([]StrategyBotDto, error) {
	return strategyBotApplication.strategyBotService.ListStrategyBots(
		executionContext, viewerID, marketDataKind)
}

func (strategyBotApplication *StrategyBotApplication) GetStrategyBot(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyBotDto, error) {
	return strategyBotApplication.strategyBotService.accessUseCase.GetStrategyBot(executionContext, viewerID, id)
}

func (strategyBotApplication *StrategyBotApplication) DeleteStrategyBot(
	executionContext context.Context, viewerID uint, id uint,
) error {
	return strategyBotApplication.strategyBotService.DeleteStrategyBot(
		executionContext, viewerID, id)
}

func (strategyBotApplication *StrategyBotApplication) StartStrategyBot(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyBotDto, error) {
	deliverySetting, deliveryError := strategyBotApplication.telegramDeliveryUseCase.GetDeliverySetting(
		executionContext, viewerID)
	if deliveryError != nil {
		return StrategyBotDto{}, deliveryError
	}

	startedBot, justStarted, startError := strategyBotApplication.strategyBotService.StartStrategyBot(
		executionContext, viewerID, id, deliverySetting.Configured)
	if startError != nil {
		return StrategyBotDto{}, startError
	}

	if justStarted {
		strategyBotApplication.announce(
			executionContext, startedBot,
			strategyBotApplication.strategyBotService.WriteStartedMessage(startedBot))
	}

	return startedBot, nil
}

func (strategyBotApplication *StrategyBotApplication) StopStrategyBot(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyBotDto, error) {
	stoppedBot, justStopped, stopError := strategyBotApplication.strategyBotService.StopStrategyBot(
		executionContext, viewerID, id)
	if stopError != nil {
		return StrategyBotDto{}, stopError
	}

	if justStopped {
		strategyBotApplication.announce(
			executionContext, stoppedBot,
			strategyBotApplication.strategyBotService.WriteStoppedMessage(stoppedBot))
	}

	return stoppedBot, nil
}

func (strategyBotApplication *StrategyBotApplication) EnableAutoOrder(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyBotDto, error) {
	binanceTradingKeyStatus, statusError := strategyBotApplication.binanceTradingKeyUseCase.
		GetTradingKeyStatus(executionContext, viewerID)
	if statusError != nil {
		return StrategyBotDto{}, statusError
	}

	return strategyBotApplication.strategyBotService.EnableAutoOrder(
		executionContext, viewerID, id, binanceTradingKeyStatus)
}

func (strategyBotApplication *StrategyBotApplication) DisableAutoOrder(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyBotDto, error) {
	return strategyBotApplication.strategyBotService.DisableAutoOrder(executionContext, viewerID, id)
}

func (strategyBotApplication *StrategyBotApplication) ListRunRecords(
	executionContext context.Context, viewerID uint, id uint, symbol string,
) ([]StrategyBotRunRecordDto, error) {
	return strategyBotApplication.strategyBotService.ListRunRecords(
		executionContext, viewerID, id, symbol)
}

// announce queues a bot notification and only logs a failure, since the action it reports has already happened.
func (strategyBotApplication *StrategyBotApplication) announce(
	executionContext context.Context, botDto StrategyBotDto, message string,
) {
	if enqueueError := strategyBotApplication.pendingMessageUseCase.EnqueueLifecycleMessage(
		executionContext, pendingmessage.LifecycleMessageDto{
			StrategyBotID: botDto.ID, RecipientUserID: botDto.OwnerID, Text: message,
		}); enqueueError != nil {
		log.Printf("strategy bot %d: could not queue its notification: %v", botDto.ID, enqueueError)
	}
}

// readFollowedTradingStrategy fails for someone else's strategy with the same error as a missing one, so the field can't probe other users' strategies; naming nothing passes here.
func (strategyBotApplication *StrategyBotApplication) readFollowedTradingStrategy(
	executionContext context.Context, viewerID uint, tradingStrategyID uint,
) (tradingstrategy.TradingStrategyDto, error) {
	if tradingStrategyID == 0 {
		return tradingstrategy.TradingStrategyDto{}, nil
	}

	return strategyBotApplication.tradingStrategyUseCase.GetTradingStrategy(
		executionContext, viewerID, tradingStrategyID)
}
