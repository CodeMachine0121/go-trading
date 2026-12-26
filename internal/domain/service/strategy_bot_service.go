package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// It deliberately cannot reach scripts, K candles or Telegram (the application layer joins those); the contract readers are needed only to validate contract bots and plan contract positions.
type StrategyBotService struct {
	strategyBotRepository                   domaininterface.IStrategyBotRepository
	strategyBotRunRecordRepository          domaininterface.IStrategyBotRunRecordRepository
	contractTradingSymbolReader             strategybot.IContractTradingSymbolReader
	contractMaintenanceMarginTierRepository contractmarketdata.IContractMaintenanceMarginTierRepository
	contractFundingRateSettlementRepository contractmarketdata.IContractFundingRateSettlementRepository
	pendingMessageRepository                pendingmessage.IPendingMessageRepository
	// contractAutoOrderRepository queues a round's auto order in the round's own transaction and reads results back beside the round.
	contractAutoOrderRepository autoorder.IContractAutoOrderRepository
	transactionRepository       strategybot.ITransactionRepository
	now                         func() time.Time
}

func NewStrategyBotService(
	strategyBotRepository domaininterface.IStrategyBotRepository,
	strategyBotRunRecordRepository domaininterface.IStrategyBotRunRecordRepository,
	contractTradingSymbolReader strategybot.IContractTradingSymbolReader,
	contractMaintenanceMarginTierRepository contractmarketdata.IContractMaintenanceMarginTierRepository,
	contractFundingRateSettlementRepository contractmarketdata.IContractFundingRateSettlementRepository,
	pendingMessageRepository pendingmessage.IPendingMessageRepository,
	contractAutoOrderRepository autoorder.IContractAutoOrderRepository,
	transactionRepository strategybot.ITransactionRepository,
	now func() time.Time,
) *StrategyBotService {
	return &StrategyBotService{
		strategyBotRepository:                   strategyBotRepository,
		strategyBotRunRecordRepository:          strategyBotRunRecordRepository,
		contractTradingSymbolReader:             contractTradingSymbolReader,
		contractMaintenanceMarginTierRepository: contractMaintenanceMarginTierRepository,
		contractFundingRateSettlementRepository: contractFundingRateSettlementRepository,
		pendingMessageRepository:                pendingMessageRepository,
		contractAutoOrderRepository:             contractAutoOrderRepository,
		transactionRepository:                   transactionRepository,
		now:                                     now,
	}
}

// CreateStrategyBot saves a new, stopped bot; the followed trading strategy's ownership is checked by the caller, and here only its market kind must match.
func (strategyBotService *StrategyBotService) CreateStrategyBot(
	executionContext context.Context, writeDto strategybot.StrategyBotWriteDto,
	followedTradingStrategy tradingstrategy.TradingStrategyDto,
) (strategybot.StrategyBotDto, error) {
	// Clearing the ID stops a create from overwriting an existing (possibly foreign) bot.
	writeDto.ID = 0

	strategyBotDomain, validationError := strategyBotService.settle(
		executionContext, writeDto, followedTradingStrategy)
	if validationError != nil {
		return strategybot.StrategyBotDto{}, validationError
	}

	savedBot, saveError := strategyBotService.strategyBotRepository.Save(
		executionContext, strategyBotDomain.ToEntity())
	if saveError != nil {
		return strategybot.StrategyBotDto{}, saveError
	}

	return savedBot.ToDto(), nil
}

// ListStrategyBots returns the owner's bots, optionally narrowed to one market kind; an unknown kind is refused so it cannot read as "you have none".
func (strategyBotService *StrategyBotService) ListStrategyBots(
	executionContext context.Context, ownerID uint, marketDataKind string,
) ([]strategybot.StrategyBotDto, error) {
	narrowsToKind := strings.TrimSpace(marketDataKind) != ""

	wantedKind, kindError := market.NewMarketDataKindDomain(marketDataKind)
	if kindError != nil {
		return nil, fmt.Errorf("%w: %w", strategybot.ErrStrategyBotValidation, kindError)
	}

	bots, findError := strategyBotService.strategyBotRepository.FindAllByOwner(
		executionContext, ownerID)
	if findError != nil {
		return nil, findError
	}

	botDtos := make([]strategybot.StrategyBotDto, 0, len(bots))
	for _, bot := range bots {
		botDto := bot.ToDto()
		if narrowsToKind && botDto.MarketDataKind != string(wantedKind.Value()) {
			continue
		}

		botDtos = append(botDtos, botDto)
	}

	return botDtos, nil
}

func (strategyBotService *StrategyBotService) GetStrategyBot(
	executionContext context.Context, viewerID uint, id uint,
) (strategybot.StrategyBotDto, error) {
	bot, findError := strategyBotService.findOwnedBot(executionContext, viewerID, id)
	if findError != nil {
		return strategybot.StrategyBotDto{}, findError
	}

	return bot.ToDto(), nil
}

// UpdateStrategyBot rewrites a stopped bot under the same rules as creation, keeping the market kind it was created with.
func (strategyBotService *StrategyBotService) UpdateStrategyBot(
	executionContext context.Context, viewerID uint, writeDto strategybot.StrategyBotWriteDto,
	followedTradingStrategy tradingstrategy.TradingStrategyDto,
) (strategybot.StrategyBotDto, error) {
	storedBot, findError := strategyBotService.findOwnedBot(
		executionContext, viewerID, writeDto.ID)
	if findError != nil {
		return strategybot.StrategyBotDto{}, findError
	}

	if editableError := strategybot.NewStrategyBotRunStateDomain(storedBot).RequireEditable(); editableError != nil {
		return strategybot.StrategyBotDto{}, editableError
	}

	// The owner always comes from storage, so a bot cannot change hands.
	writeDto.OwnerID = storedBot.OwnerID

	// Read through the kind domain so bots stored before the choice existed keep their original kind.
	storedKind, storedKindError := market.NewMarketDataKindDomain(storedBot.MarketDataKind)
	if storedKindError != nil {
		return strategybot.StrategyBotDto{}, fmt.Errorf("%w: %w", strategybot.ErrStrategyBotValidation, storedKindError)
	}

	retainedKind, retainError := strategybot.NewStrategyBotMarketDataKindDomain(storedKind).
		Retaining(writeDto.MarketDataKind)
	if retainError != nil {
		return strategybot.StrategyBotDto{}, retainError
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
		return strategybot.StrategyBotDto{}, validationError
	}

	savedBot := strategybot.StrategyBot{}
	// Locked, so the symbols checked for removal are the ones the save replaces.
	transactionError := strategyBotService.transactionRepository.Atomically(executionContext,
		func(transactionContext context.Context) error {
			lockedBot, lockError := strategyBotService.strategyBotRepository.FindOneLocked(transactionContext, storedBot.ID)
			if lockError != nil {
				return lockError
			}
			// Asked again under the lock, since a start pressed meanwhile would have the symbols change under a running round.
			if editableError := strategybot.NewStrategyBotRunStateDomain(lockedBot).RequireEditable(); editableError != nil {
				return editableError
			}

			// Asked under the lock too, since auto orders may have been switched on or a position opened meanwhile.
			if strategyBotDomain.ChangesTradingDirectionOf(lockedBot) {
				if lockedBot.AutoOrderEnabled {
					return fmt.Errorf("%w: 自動下單開著時不能改交易方向——請先到網頁上這台機器人的詳細頁關掉自動下單",
						strategybot.ErrStrategyBotTradingDirectionAutoOrderOn)
				}

				for _, watchedSymbol := range lockedBot.WatchedSymbols {
					hasUnsettledAutoOrder, unsettledError := strategyBotService.contractAutoOrderRepository.ExistsUnsettled(
						transactionContext, lockedBot.ID, watchedSymbol.Symbol)
					if unsettledError != nil {
						return unsettledError
					}
					if flatError := strategybot.NewStrategyBotWatchedSymbolDomain(watchedSymbol).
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
		return strategybot.StrategyBotDto{}, transactionError
	}

	return savedBot.ToDto(), nil
}

// DeleteStrategyBot removes the viewer's bot even while running, since a deleted bot is never picked up again; an entry order still resting at the venue keeps it, since nothing would look after that order once the bot is gone.
func (strategyBotService *StrategyBotService) DeleteStrategyBot(
	executionContext context.Context, viewerID uint, id uint,
) error {
	if _, findError := strategyBotService.findOwnedBot(executionContext, viewerID, id); findError != nil {
		return findError
	}

	hasOutstandingEntry, entryError := strategyBotService.contractAutoOrderRepository.ExistsOutstandingEntry(
		executionContext, id)
	if entryError != nil {
		return entryError
	}
	if hasOutstandingEntry {
		return strategybot.StrategyBotAutoOrderEntryOutstanding()
	}

	return strategyBotService.strategyBotRepository.Delete(executionContext, id)
}

// ReadReferencesTo counts the bots following a trading strategy and names the running ones, from one read so both refusals see the same moment.
// The caller has already established ownership of the strategy.
func (strategyBotService *StrategyBotService) ReadReferencesTo(
	executionContext context.Context, tradingStrategyID uint,
) (tradingstrategy.TradingStrategyReferencesDto, error) {
	bots, findError := strategyBotService.strategyBotRepository.FindAllByTradingStrategy(
		executionContext, tradingStrategyID)
	if findError != nil {
		return tradingstrategy.TradingStrategyReferencesDto{}, findError
	}

	runningBotNames := make([]string, 0, len(bots))
	for _, bot := range bots {
		if strategybot.StrategyBotRunStateVo(bot.RunState) == strategybot.StrategyBotRunning {
			runningBotNames = append(runningBotNames, bot.Name)
		}
	}

	return tradingstrategy.TradingStrategyReferencesDto{
		TotalCount:      len(bots),
		RunningBotNames: runningBotNames,
	}, nil
}

// ReadReferencesToStrategyScript names only the owner's running bots, since those are the ones the owner can stop; bots only ever run their owner's scripts.
func (strategyBotService *StrategyBotService) ReadReferencesToStrategyScript(
	executionContext context.Context, ownerID uint, strategyScriptID uint,
) (strategyscript.StrategyScriptReferencesDto, error) {
	bots, findError := strategyBotService.strategyBotRepository.FindAllByStrategyScript(
		executionContext, strategyScriptID)
	if findError != nil {
		return strategyscript.StrategyScriptReferencesDto{}, findError
	}

	runningBotNames := make([]string, 0, len(bots))
	for _, bot := range bots {
		if bot.OwnerID == ownerID && strategybot.StrategyBotRunStateVo(bot.RunState) == strategybot.StrategyBotRunning {
			runningBotNames = append(runningBotNames, bot.Name)
		}
	}

	return strategyscript.StrategyScriptReferencesDto{
		TotalCount:      len(bots),
		RunningBotNames: runningBotNames,
	}, nil
}

// StartStrategyBot starts the bot, due immediately, and reports whether this call changed its state so a repeated press does not announce twice.
// The caller answers whether a delivery setting exists; starting a running bot is a no-op that keeps its sent-signal memory.
func (strategyBotService *StrategyBotService) StartStrategyBot(
	executionContext context.Context, viewerID uint, id uint, hasDeliverySetting bool,
) (strategybot.StrategyBotDto, bool, error) {
	storedBot, findError := strategyBotService.findOwnedBot(executionContext, viewerID, id)
	if findError != nil {
		return strategybot.StrategyBotDto{}, false, findError
	}

	runStateDomain := strategybot.NewStrategyBotRunStateDomain(storedBot)
	if runStateDomain.IsRunning() {
		return storedBot.ToDto(), false, nil
	}

	runningBotCount, countError := strategyBotService.strategyBotRepository.CountRunningByOwner(
		executionContext, storedBot.OwnerID)
	if countError != nil {
		return strategybot.StrategyBotDto{}, false, countError
	}

	if startableError := runStateDomain.RequireStartable(
		hasDeliverySetting, runningBotCount); startableError != nil {
		return strategybot.StrategyBotDto{}, false, startableError
	}

	startedBot := runStateDomain.Start(strategyBotService.now())
	if updateError := strategyBotService.strategyBotRepository.UpdateRunState(
		executionContext, startedBot); updateError != nil {
		return strategybot.StrategyBotDto{}, false, updateError
	}

	return startedBot.ToDto(), true, nil
}

// StopStrategyBot stops the bot, reporting whether this call changed its state; stopping a stopped bot is not a failure.
func (strategyBotService *StrategyBotService) StopStrategyBot(
	executionContext context.Context, viewerID uint, id uint,
) (strategybot.StrategyBotDto, bool, error) {
	storedBot, findError := strategyBotService.findOwnedBot(executionContext, viewerID, id)
	if findError != nil {
		return strategybot.StrategyBotDto{}, false, findError
	}

	runStateDomain := strategybot.NewStrategyBotRunStateDomain(storedBot)
	wasRunning := runStateDomain.IsRunning()

	stoppedBot := runStateDomain.Stop()
	if updateError := strategyBotService.strategyBotRepository.UpdateRunState(
		executionContext, stoppedBot); updateError != nil {
		return strategybot.StrategyBotDto{}, false, updateError
	}

	return stoppedBot.ToDto(), wasRunning, nil
}

// EnableAutoOrder switches the viewer's bot's auto order on when the caller-read key covers its kind; already on is not a failure, and running or stopped makes no difference.
func (strategyBotService *StrategyBotService) EnableAutoOrder(
	executionContext context.Context, viewerID uint, id uint,
	binanceTradingKeyStatus binancetradingkey.BinanceTradingKeyStatusDto,
) (strategybot.StrategyBotDto, error) {
	storedBot, findError := strategyBotService.findOwnedBot(executionContext, viewerID, id)
	if findError != nil {
		return strategybot.StrategyBotDto{}, findError
	}

	autoOrder := strategybot.NewStrategyBotAutoOrderDomain(storedBot)
	if enableableError := autoOrder.RequireEnableable(binanceTradingKeyStatus); enableableError != nil {
		return strategybot.StrategyBotDto{}, enableableError
	}
	if autoOrder.IsEnabled() {
		return storedBot.ToDto(), nil
	}

	if enableError := strategyBotService.strategyBotRepository.EnableAutoOrder(
		executionContext, id, storedBot.OwnerID, binanceTradingKeyStatus.ConfiguredAt); enableError != nil {
		return strategybot.StrategyBotDto{}, enableError
	}

	storedBot.AutoOrderEnabled = true

	return storedBot.ToDto(), nil
}

// DisableAutoOrder is the emergency brake, so nothing but ownership is ever checked.
func (strategyBotService *StrategyBotService) DisableAutoOrder(
	executionContext context.Context, viewerID uint, id uint,
) (strategybot.StrategyBotDto, error) {
	storedBot, findError := strategyBotService.findOwnedBot(executionContext, viewerID, id)
	if findError != nil {
		return strategybot.StrategyBotDto{}, findError
	}

	if disableError := strategyBotService.strategyBotRepository.DisableAutoOrder(
		executionContext, id); disableError != nil {
		return strategybot.StrategyBotDto{}, disableError
	}

	storedBot.AutoOrderEnabled = false

	return storedBot.ToDto(), nil
}

// ClaimDueStrategyBots claims for this replica up to limit running bots whose next round has come, oldest first, with no viewer since the clock asked; another replica's live claim keeps a bot out.
func (strategyBotService *StrategyBotService) ClaimDueStrategyBots(
	executionContext context.Context, limit int, claimant string, claimDuration time.Duration,
) ([]strategybot.StrategyBotDto, error) {
	now := strategyBotService.now()

	bots, claimError := strategyBotService.strategyBotRepository.ClaimDue(
		executionContext, now, limit, claimant, now.Add(claimDuration))
	if claimError != nil {
		return nil, claimError
	}

	botDtos := make([]strategybot.StrategyBotDto, 0, len(bots))
	for _, bot := range bots {
		botDtos = append(botDtos, bot.ToDto())
	}

	return botDtos, nil
}

// ReleaseStrategyBotClaim frees claimant's claim on a bot whose round could not be booked in.
func (strategyBotService *StrategyBotService) ReleaseStrategyBotClaim(
	executionContext context.Context, id uint, claimant string,
) error {
	return strategyBotService.strategyBotRepository.ReleaseRoundClaim(executionContext, id, claimant)
}

// ClaimStrategyBot claims one bot for a round asked for by hand; a bot some replica is already running refuses.
func (strategyBotService *StrategyBotService) ClaimStrategyBot(
	executionContext context.Context, id uint, claimant string, claimDuration time.Duration,
) error {
	now := strategyBotService.now()

	claimed, claimError := strategyBotService.strategyBotRepository.ClaimOne(
		executionContext, id, claimant, now, now.Add(claimDuration))
	if claimError != nil {
		return claimError
	}
	if !claimed {
		return strategybot.StrategyBotAlreadyRunningARound()
	}

	return nil
}

// WatchedSymbolsToPlay are the bot's watched symbols a round runs: while running, all but those halted on their own; a round pressed by hand on a stopped bot tries every symbol, so the owner can see whether a fix worked.
func (strategyBotService *StrategyBotService) WatchedSymbolsToPlay(
	botDto strategybot.StrategyBotDto,
) []strategybot.StrategyBotWatchedSymbolDto {
	isRunning := strategybot.StrategyBotRunStateVo(botDto.RunState) == strategybot.StrategyBotRunning
	watchedSymbolsToPlay := make([]strategybot.StrategyBotWatchedSymbolDto, 0, len(botDto.WatchedSymbols))
	for _, watchedSymbolDto := range botDto.WatchedSymbols {
		if !isRunning || strategybot.StrategyBotHaltReasonVo(watchedSymbolDto.HaltReason) == strategybot.StrategyBotHaltNone {
			watchedSymbolsToPlay = append(watchedSymbolsToPlay, watchedSymbolDto)
		}
	}

	return watchedSymbolsToPlay
}

// DecideRound evaluates the buy and sell conditions against one watched symbol's signals this round, with no I/O, so it can be replayed over history.
func (strategyBotService *StrategyBotService) DecideRound(
	watchedSymbolDto strategybot.StrategyBotWatchedSymbolDto, tradingStrategyDto tradingstrategy.TradingStrategyDto,
	signalsByLabel map[string]position.SignalVo, notifications strategybot.StrategyBotNotificationsDto,
) (strategybot.StrategyBotRoundDecisionDto, error) {
	declaredLabels := make([]string, 0, len(tradingStrategyDto.SignalSources))
	for _, signalSource := range tradingStrategyDto.SignalSources {
		declaredLabels = append(declaredLabels, signalSource.Label)
	}

	buyCondition, buyError := tradingstrategy.NewTradingStrategyConditionDomain(
		tradingStrategyDto.BuyCondition, declaredLabels)
	if buyError != nil {
		return strategybot.StrategyBotRoundDecisionDto{}, buyError
	}

	sellCondition, sellError := tradingstrategy.NewTradingStrategyConditionDomain(
		tradingStrategyDto.SellCondition, declaredLabels)
	if sellError != nil {
		return strategybot.StrategyBotRoundDecisionDto{}, sellError
	}

	verdictDomain := tradingstrategy.NewStrategyBotVerdictDomain(
		buyCondition.Holds(signalsByLabel),
		sellCondition.Holds(signalsByLabel),
		watchedSymbolDto.LastSentSignal)
	notificationDomain := strategybot.NewStrategyBotNotificationDomain(notifications)
	signal, hasSignal := verdictDomain.Signal()

	return strategybot.StrategyBotRoundDecisionDto{
		Verdict:            string(verdictDomain.Verdict()),
		ShouldSend:         verdictDomain.ShouldSend(),
		Conflicting:        verdictDomain.IsConflicting(),
		Opinion:            string(verdictDomain.Opinion()),
		SpeaksSignal:       verdictDomain.ShouldSend() && hasSignal && notificationDomain.NotifiesSignal(signal),
		SpeaksReturnToHold: verdictDomain.ReturnsToHoldFrom(watchedSymbolDto.LastOpinion) && notificationDomain.NotifiesHold(),
	}, nil
}

// RequireCurrentMarket refuses a round whose market data has stopped arriving (checked only for contract bots); the failure model reads the refusal as a skipped round.
func (strategyBotService *StrategyBotService) RequireCurrentMarket(
	botDto strategybot.StrategyBotDto, newestCandleOpenTime time.Time, hasNewestCandle bool,
) error {
	return strategybot.NewStrategyBotMarketDomain(botDto.MarketDataKind, "").RequireCurrentMarket(
		newestCandleOpenTime, hasNewestCandle, strategyBotService.now())
}

// ReadRoundFailure decides whether a round failure on a watched symbol halts the bot, halts that symbol or waits for the next round, kept in one place so there is one list of hopeless failures.
func (strategyBotService *StrategyBotService) ReadRoundFailure(
	symbol string, roundError error,
) strategybot.StrategyBotWatchedSymbolRoundOutcomeDto {
	return strategybot.NewStrategyBotRoundFailureDomain(roundError).ToOutcomeDto(symbol)
}

// PlanRoundPosition computes the suggested position once so the message and the history show the same figures.
// Unreadable settings leave the round unchanged; contract venue reads happen only when there is something to suggest, and a failed read is treated as unknown.
func (strategyBotService *StrategyBotService) PlanRoundPosition(
	executionContext context.Context, round strategybot.StrategyBotRoundDto,
) strategybot.StrategyBotRoundDto {
	wholePositionPlan, positionPlanError := strategybot.NewPositionPlanDomain(round.PositionPlanSettings)
	if positionPlanError != nil {
		return round
	}
	positionPlan := wholePositionPlan.AllocatedTo(round.AllocationPercentage)

	// The target holding depends on the account and, for contracts, the trading mode.
	market := strategybot.NewStrategyBotMarketDomain(round.MarketDataKind, round.ContractTradingMode)
	target := market.TargetFor(position.NewSignalDomain(position.SignalVo(round.Verdict)))

	if !market.IsContract() || !positionPlan.NeedsVenue(target, round.HasReference) {
		round.PositionPlan, round.HasPositionPlan = positionPlan.PlanFor(
			target, round.ReferencePrice, round.HasReference)

		return round
	}

	contractTradingSymbol, isRegistered, findSymbolError := strategyBotService.
		contractTradingSymbolReader.FindBySymbol(executionContext, round.Symbol)
	maintenanceMarginTiers, findTiersError := strategyBotService.
		contractMaintenanceMarginTierRepository.FindBySymbol(executionContext, round.Symbol)
	if findTiersError != nil {
		maintenanceMarginTiers = nil
	}
	latestSettlement, hasSettlement, findSettlementError := strategyBotService.
		contractFundingRateSettlementRepository.FindLatest(executionContext, round.Symbol)

	round.PositionPlan, round.HasPositionPlan = positionPlan.PlanOnContractVenue(
		target, round.ReferencePrice, round.ReferenceTime,
		strategybot.NewContractStrategyBotVenueDomain(
			contractTradingSymbol, isRegistered && findSymbolError == nil,
			maintenanceMarginTiers,
			latestSettlement, hasSettlement && findSettlementError == nil))

	return round
}

// PlanAutoOrderIntent works out what a contract round would do with real money from the round already planned, so the order matches the message; false for spot rounds.
func (strategyBotService *StrategyBotService) PlanAutoOrderIntent(
	round strategybot.StrategyBotRoundDto,
) (autoorder.ContractAutoOrderIntentDto, bool) {
	return strategybot.NewContractAutoOrderIntentDomain(round).ToDto()
}

// RecordRound applies a whole round's outcome through one method, so no exit can forget to reschedule the bot and leave it due forever.
// The bot's and its watched symbols' new state, each symbol's history, what the round has to say and the release of claimant's claim land in one transaction, so an owner is never told of a round the bot did not keep, nor kept in the dark about one it did, and no round lands on half its symbols.
// It reports whether the outcome was applied; a bot that moved on meanwhile is left untouched.
func (strategyBotService *StrategyBotService) RecordRound(
	executionContext context.Context, id uint, dueAt time.Time, claimant string,
	outcomeDto strategybot.StrategyBotRoundOutcomeDto,
) (strategybot.StrategyBotDto, bool, error) {
	roundOutcome := strategybot.NewStrategyBotRoundOutcomeDomain(outcomeDto)
	endedBotDto := strategybot.StrategyBotDto{}
	applied := false

	transactionError := strategyBotService.transactionRepository.Atomically(executionContext,
		func(transactionContext context.Context) error {
			// Locked so a halt from a failed send cannot interleave with this write.
			storedBot, findError := strategyBotService.strategyBotRepository.FindOneLocked(transactionContext, id)
			if findError != nil {
				return findError
			}

			// dueAt is the token: a stop-and-restart during the round moves NextRunAt, and writing the round back would silently undo the restart.
			if !storedBot.NextRunAt.UTC().Equal(dueAt.UTC()) {
				endedBotDto = storedBot.ToDto()

				return strategyBotService.strategyBotRepository.ReleaseRoundClaim(transactionContext, id, claimant)
			}

			ranAt := strategyBotService.now()
			endedBot, botHaltReason := roundOutcome.ApplyTo(strategybot.NewStrategyBotRunStateDomain(storedBot), dueAt, ranAt)

			if updateError := strategyBotService.strategyBotRepository.UpdateRunState(
				transactionContext, endedBot); updateError != nil {
				return updateError
			}

			for _, watchedSymbolOutcomeDto := range outcomeDto.WatchedSymbolOutcomes {
				// A symbol dropped from the bot while the round ran has nowhere to land.
				if _, isWatched := storedBot.WatchedSymbol(watchedSymbolOutcomeDto.Symbol); !isWatched {
					continue
				}

				watchedSymbolOutcome := strategybot.NewStrategyBotWatchedSymbolRoundOutcomeDomain(watchedSymbolOutcomeDto)
				runNumber, appendError := strategyBotService.strategyBotRunRecordRepository.Append(
					transactionContext, strategybot.StrategyBotRunRecordWriteDto{
						StrategyBotID: id,
						Symbol:        watchedSymbolOutcomeDto.Symbol,
						RanAt:         ranAt,
						Result:        string(watchedSymbolOutcome.RecordedResult()),
						// Taken from the outcome because the bot's settings may have changed since the round was decided.
						PositionPlan:          watchedSymbolOutcomeDto.PositionPlan,
						HasPositionPlan:       watchedSymbolOutcomeDto.HasPositionPlan,
						ReferencePrice:        watchedSymbolOutcomeDto.ReferencePrice,
						JournalLinkIdentifier: watchedSymbolOutcomeDto.JournalLinkIdentifier,
					})
				if appendError != nil {
					return appendError
				}

				if watchedSymbolOutcomeDto.HasMessage {
					round := watchedSymbolOutcomeDto.Round
					round.RunNumber = runNumber

					if enqueueError := strategyBotService.pendingMessageRepository.Enqueue(transactionContext,
						pendingmessage.NewRoundPendingMessageDomain(
							id, storedBot.OwnerID, watchedSymbolOutcomeDto.Symbol, dueAt,
							watchedSymbolOutcome.MessageSignal(),
							strategybot.NewStrategyBotMessageDomain(round).Text(),
							time.Duration(storedBot.TriggerIntervalMinutes)*time.Minute, ranAt,
						).ToEntity()); enqueueError != nil {
						return enqueueError
					}
				}

				// Judged on the locked row, not the round's snapshot: a bot stopped, or switched off, while the round ran sends nothing.
				// Only a round that decided a new contract signal carries an intent, whether or not its message is wanted.
				if watchedSymbolOutcomeDto.HasAutoOrderIntent &&
					storedBot.AutoOrderEnabled && storedBot.RunState == string(strategybot.StrategyBotRunning) {
					if enqueueError := strategyBotService.contractAutoOrderRepository.Enqueue(transactionContext,
						autoorder.NewQueuedContractAutoOrderDomain(
							storedBot.ToAutoOrderBotVo(watchedSymbolOutcomeDto.Symbol), dueAt, runNumber,
							watchedSymbolOutcomeDto.AutoOrderIntent, ranAt,
						).ToEntity()); enqueueError != nil {
						return enqueueError
					}
				}

				// A symbol's own halt is told only while the other symbols carry on: a halted bot says it once for all, and a stopped bot has nothing carrying on.
				if watchedSymbolOutcome.HaltsTheWatchedSymbol() && botHaltReason == strategybot.StrategyBotHaltNone &&
					storedBot.RunState == string(strategybot.StrategyBotRunning) {
					if enqueueError := strategyBotService.pendingMessageRepository.Enqueue(transactionContext,
						pendingmessage.NewLifecyclePendingMessageDomain(
							id, storedBot.OwnerID,
							strategybot.NewStrategyBotLifecycleMessageDomain(
								storedBot.Name, storedBot.MarketDataKind, []string{watchedSymbolOutcomeDto.Symbol},
								watchedSymbolOutcome.HaltReason()).WatchedSymbolHaltedText(),
							ranAt,
						).ToEntity()); enqueueError != nil {
						return enqueueError
					}
				}
			}

			// Said only when this round is what stopped the bot.
			if botHaltReason != strategybot.StrategyBotHaltNone {
				if enqueueError := strategyBotService.pendingMessageRepository.Enqueue(transactionContext,
					pendingmessage.NewLifecyclePendingMessageDomain(
						id, storedBot.OwnerID,
						strategybot.NewStrategyBotLifecycleMessageDomain(
							endedBot.Name, endedBot.MarketDataKind, endedBot.Symbols(), botHaltReason).StoppedText(),
						ranAt,
					).ToEntity()); enqueueError != nil {
					return enqueueError
				}
			}

			endedBotDto = endedBot.ToDto()
			applied = true

			return strategyBotService.strategyBotRepository.ReleaseRoundClaim(transactionContext, id, claimant)
		})
	if transactionError != nil {
		return strategybot.StrategyBotDto{}, false, transactionError
	}

	return endedBotDto, applied, nil
}

// WriteStartedMessage and WriteStoppedMessage write the bot's lifecycle messages, a domain decision the sending layer cannot make itself.
func (strategyBotService *StrategyBotService) WriteStartedMessage(
	botDto strategybot.StrategyBotDto,
) string {
	return strategybot.NewStrategyBotLifecycleMessageDomain(
		botDto.Name, botDto.MarketDataKind, botDto.Symbols(), strategybot.StrategyBotHaltNone).StartedText()
}

func (strategyBotService *StrategyBotService) WriteStoppedMessage(
	botDto strategybot.StrategyBotDto,
) string {
	return strategybot.NewStrategyBotLifecycleMessageDomain(
		botDto.Name, botDto.MarketDataKind, botDto.Symbols(),
		strategybot.StrategyBotHaltReasonVo(botDto.HaltReason)).StoppedText()
}

// ListRunRecords returns the bot's remembered rounds, newest first, to its owner only; a symbol narrows them to that symbol's, read the way symbols are stored.
func (strategyBotService *StrategyBotService) ListRunRecords(
	executionContext context.Context, viewerID uint, id uint, symbol string,
) ([]strategybot.StrategyBotRunRecordDto, error) {
	if _, findError := strategyBotService.findOwnedBot(executionContext, viewerID, id); findError != nil {
		return nil, findError
	}

	narrowedSymbol := ""
	if strings.TrimSpace(symbol) != "" {
		tradingSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(symbol))
		if symbolError != nil {
			return nil, fmt.Errorf("%w: %w", strategybot.ErrStrategyBotValidation, symbolError)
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

	runRecordDtos := make([]strategybot.StrategyBotRunRecordDto, 0, len(runRecords))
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
	executionContext context.Context, writeDto strategybot.StrategyBotWriteDto,
	followedTradingStrategy tradingstrategy.TradingStrategyDto,
) (strategybot.StrategyBotDomain, error) {
	strategyBotDomain, validationError := strategybot.NewStrategyBotDomain(writeDto)
	if validationError != nil {
		return strategybot.StrategyBotDomain{}, validationError
	}

	if followError := strategyBotDomain.RequireFollowing(
		followedTradingStrategy.MarketDataKind); followError != nil {
		return strategybot.StrategyBotDomain{}, followError
	}

	if !strategyBotDomain.WatchesContracts() {
		return strategyBotDomain, nil
	}

	// Every symbol must pass, since each one trades with the bot's whole plan.
	for _, symbol := range strategyBotDomain.Symbols() {
		contractTradingSymbol, isRegistered, findSymbolError := strategyBotService.
			contractTradingSymbolReader.FindBySymbol(executionContext, symbol)
		if findSymbolError != nil {
			return strategybot.StrategyBotDomain{}, findSymbolError
		}

		maintenanceMarginTiers, findTiersError := strategyBotService.
			contractMaintenanceMarginTierRepository.FindBySymbol(executionContext, symbol)
		if findTiersError != nil {
			return strategybot.StrategyBotDomain{}, findTiersError
		}

		if admitError := strategybot.NewContractStrategyBotMarketDomain(
			symbol, contractTradingSymbol, isRegistered, maintenanceMarginTiers,
		).Admit(strategyBotDomain.Leverage()); admitError != nil {
			return strategybot.StrategyBotDomain{}, admitError
		}
	}

	return strategyBotDomain, nil
}

// findOwnedBot answers a stranger exactly as for a missing bot, so identifiers cannot be probed for existence.
func (strategyBotService *StrategyBotService) findOwnedBot(
	executionContext context.Context, viewerID uint, id uint,
) (strategybot.StrategyBot, error) {
	bot, findError := strategyBotService.strategyBotRepository.FindOne(executionContext, id)
	if findError != nil {
		return strategybot.StrategyBot{}, findError
	}

	if bot.OwnerID != viewerID {
		return strategybot.StrategyBot{}, strategybot.StrategyBotNotFound(id)
	}

	return bot, nil
}

// ReadAutoOrderBot answers for any owner's bot, since auto orders are carried out by the system rather than for a viewer.
func (strategyBotService *StrategyBotService) ReadAutoOrderBot(
	executionContext context.Context, strategyBotID uint, symbol string,
) (autoorder.AutoOrderBotVo, error) {
	bot, findError := strategyBotService.strategyBotRepository.FindOne(executionContext, strategyBotID)
	if findError != nil {
		return autoorder.AutoOrderBotVo{}, findError
	}

	return bot.ToAutoOrderBotVo(symbol), nil
}

// HaltForRefusedMessage halts under the row lock a round being booked also takes, so neither overwrites the other; a bot already stopped or gone is left as it is.
func (strategyBotService *StrategyBotService) HaltForRefusedMessage(
	executionContext context.Context, strategyBotID uint, refusal pendingmessage.PendingMessageAbandonReasonVo, refusedAt time.Time,
) error {
	return strategyBotService.transactionRepository.Atomically(executionContext,
		func(transactionContext context.Context) error {
			bot, findError := strategyBotService.strategyBotRepository.FindOneLocked(transactionContext, strategyBotID)
			if errors.Is(findError, strategybot.ErrStrategyBotNotFound) {
				return nil
			}
			if findError != nil {
				return findError
			}

			runState := strategybot.NewStrategyBotRunStateDomain(bot)
			if !runState.IsRunning() {
				return nil
			}

			haltedBot, haltError := runState.HaltForRefusedMessage(refusal, refusedAt)
			if haltError != nil {
				return haltError
			}

			return strategyBotService.strategyBotRepository.UpdateRunState(transactionContext, haltedBot)
		})
}

func (strategyBotService *StrategyBotService) ForgetSentSignal(
	executionContext context.Context, strategyBotID uint, symbol string, roundDueAt time.Time,
) error {
	return strategyBotService.strategyBotRepository.ForgetSentSignal(executionContext, strategyBotID, symbol, roundDueAt)
}
