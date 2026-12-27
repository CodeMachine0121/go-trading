package tradejournal

import (
	"context"
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// ContractTradeJournalUseCase keeps the contract trade journal; every trade answers not found to anyone but its owner.
type ContractTradeJournalUseCase struct {
	contractTradeRecordRepository IContractTradeRecordRepository
	openingUseCase                *ContractTradeOpeningUseCase
	figuresUseCase                *ContractTradeFiguresUseCase
	tradeJournalSettingRepository ITradeJournalSettingRepository
	followedStrategyUseCase       *FollowedStrategyUseCase
	ownedTradeTagUseCase          *OwnedTradeTagUseCase
	tradeJournalLinkUseCase       *TradeJournalLinkUseCase
	now                           func() time.Time
}

func NewContractTradeJournalUseCase(
	contractTradeRecordRepository IContractTradeRecordRepository,
	openingUseCase *ContractTradeOpeningUseCase,
	figuresUseCase *ContractTradeFiguresUseCase,
	tradeJournalSettingRepository ITradeJournalSettingRepository,
	followedStrategyUseCase *FollowedStrategyUseCase,
	ownedTradeTagUseCase *OwnedTradeTagUseCase,
	tradeJournalLinkUseCase *TradeJournalLinkUseCase,
	now func() time.Time,
) *ContractTradeJournalUseCase {
	return &ContractTradeJournalUseCase{
		contractTradeRecordRepository: contractTradeRecordRepository,
		openingUseCase:                openingUseCase,
		figuresUseCase:                figuresUseCase,
		tradeJournalSettingRepository: tradeJournalSettingRepository,
		followedStrategyUseCase:       followedStrategyUseCase,
		ownedTradeTagUseCase:          ownedTradeTagUseCase,
		tradeJournalLinkUseCase:       tradeJournalLinkUseCase,
		now:                           now,
	}
}

// RecordTrade refuses a second open trade of the same contract and direction.
func (journalUseCase *ContractTradeJournalUseCase) RecordTrade(
	executionContext context.Context, viewerID uint, writeDto ContractTradeRecordWriteDto,
) (ContractTradeRecordDto, error) {
	recordDomain, openingError := journalUseCase.openingUseCase.Open(executionContext, viewerID, writeDto)
	if openingError != nil {
		return ContractTradeRecordDto{}, openingError
	}

	openedTrade := recordDomain.ToEntity()
	openTrade, hasOpenTrade, openFindError := journalUseCase.contractTradeRecordRepository.FindOpenByOwnerSymbolDirection(
		executionContext, viewerID, openedTrade.Symbol, openedTrade.Direction)
	if openFindError != nil {
		return ContractTradeRecordDto{}, openFindError
	}
	if hasOpenTrade {
		return ContractTradeRecordDto{}, ContractTradeOpenPositionExists(
			openedTrade.Symbol, recordDomain.DirectionInWords(), openTrade.ID)
	}

	createdRecord, createError := journalUseCase.contractTradeRecordRepository.Create(executionContext, openedTrade)
	if createError != nil {
		return ContractTradeRecordDto{}, createError
	}

	return journalUseCase.figuresUseCase.DetailOf(executionContext, createdRecord), nil
}

func (journalUseCase *ContractTradeJournalUseCase) AddFill(
	executionContext context.Context, viewerID uint, id uint, fillDto ContractTradeFillWriteDto,
) (ContractTradeRecordDto, error) {
	return journalUseCase.changeTrade(executionContext, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, setting TradeJournalSettingDomain, now time.Time) error {
			return recordDomain.AddFill(setting.PricedFill(fillDto, now), now)
		})
}

// AddFills stores every fill in one save or none of them.
func (journalUseCase *ContractTradeJournalUseCase) AddFills(
	executionContext context.Context, viewerID uint, id uint, fillDtos []ContractTradeFillWriteDto,
) (ContractTradeRecordDto, error) {
	return journalUseCase.changeTrade(executionContext, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, setting TradeJournalSettingDomain, now time.Time) error {
			return recordDomain.AddFills(setting.PricedFills(fillDtos, now), now)
		})
}

func (journalUseCase *ContractTradeJournalUseCase) AmendFill(
	executionContext context.Context, viewerID uint, id uint, fillID uint, fillDto ContractTradeFillWriteDto,
) (ContractTradeRecordDto, error) {
	return journalUseCase.changeTrade(executionContext, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, setting TradeJournalSettingDomain, now time.Time) error {
			return recordDomain.AmendFill(fillID, setting.PricedFill(fillDto, now), now)
		})
}

func (journalUseCase *ContractTradeJournalUseCase) RemoveFill(
	executionContext context.Context, viewerID uint, id uint, fillID uint,
) (ContractTradeRecordDto, error) {
	return journalUseCase.changeTrade(executionContext, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, _ TradeJournalSettingDomain, now time.Time) error {
			return recordDomain.RemoveFill(fillID, now)
		})
}

func (journalUseCase *ContractTradeJournalUseCase) AmendPlan(
	executionContext context.Context, viewerID uint, id uint, planDto TradePlanWriteDto,
) (ContractTradeRecordDto, error) {
	return journalUseCase.changeTrade(executionContext, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, _ TradeJournalSettingDomain, _ time.Time) error {
			return recordDomain.AmendPlan(planDto)
		})
}

func (journalUseCase *ContractTradeJournalUseCase) AddNote(
	executionContext context.Context, viewerID uint, id uint, content string,
) (ContractTradeRecordDto, error) {
	return journalUseCase.changeTrade(executionContext, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, _ TradeJournalSettingDomain, now time.Time) error {
			return recordDomain.AddNote(content, now)
		})
}

func (journalUseCase *ContractTradeJournalUseCase) WriteReview(
	executionContext context.Context, viewerID uint, id uint, reviewDto TradeReviewWriteDto,
) (ContractTradeRecordDto, error) {
	mistakeTags, tagError := journalUseCase.ownedTradeTagUseCase.ListByIDs(executionContext, viewerID, reviewDto.MistakeTagIDs)
	if tagError != nil {
		return ContractTradeRecordDto{}, tagError
	}

	return journalUseCase.changeTrade(executionContext, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, _ TradeJournalSettingDomain, now time.Time) error {
			return recordDomain.WriteReview(reviewDto, mistakeTags, now)
		})
}

func (journalUseCase *ContractTradeJournalUseCase) AssignSetupTags(
	executionContext context.Context, viewerID uint, id uint, setupTagIDs []uint,
) (ContractTradeRecordDto, error) {
	setupTags, tagError := journalUseCase.ownedTradeTagUseCase.ListByIDs(executionContext, viewerID, setupTagIDs)
	if tagError != nil {
		return ContractTradeRecordDto{}, tagError
	}

	return journalUseCase.changeTrade(executionContext, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, _ TradeJournalSettingDomain, _ time.Time) error {
			return recordDomain.AssignSetupTags(setupTags)
		})
}

func (journalUseCase *ContractTradeJournalUseCase) DeleteTrade(
	executionContext context.Context, viewerID uint, id uint,
) error {
	if _, findError := journalUseCase.findOwnedTrade(executionContext, viewerID, id); findError != nil {
		return findError
	}

	return journalUseCase.contractTradeRecordRepository.MarkDeleted(executionContext, id, journalUseCase.now().UTC())
}

func (journalUseCase *ContractTradeJournalUseCase) GetTrade(
	executionContext context.Context, viewerID uint, id uint,
) (ContractTradeRecordDto, error) {
	record, findError := journalUseCase.findOwnedTrade(executionContext, viewerID, id)
	if findError != nil {
		return ContractTradeRecordDto{}, findError
	}

	return journalUseCase.figuresUseCase.DetailOf(executionContext, record), nil
}

// ListTrades works out each trade's money figures but not its excursions or liquidation price, which only the detail needs.
func (journalUseCase *ContractTradeJournalUseCase) ListTrades(
	executionContext context.Context, viewerID uint, queryDto TradeListQueryDto,
) (ContractTradeRecordPageDto, error) {
	filter, queryError := NewTradeListQueryDomain(queryDto, ErrContractTradeValidation).Filter(journalUseCase.now)
	if queryError != nil {
		return ContractTradeRecordPageDto{}, queryError
	}

	records, totalCount, findError := journalUseCase.contractTradeRecordRepository.FindPageByOwner(
		executionContext, viewerID, filter)
	if findError != nil {
		return ContractTradeRecordPageDto{}, findError
	}

	tradingStrategyIDs := make([]*uint, 0, len(records))
	for _, record := range records {
		tradingStrategyIDs = append(tradingStrategyIDs, record.TradingStrategyID)
	}
	tradingStrategyNames := journalUseCase.followedStrategyUseCase.NamesOf(executionContext, viewerID, tradingStrategyIDs)

	return ContractTradeRecordPageDto{
		Trades:     journalUseCase.figuresUseCase.SummariesOf(executionContext, records, tradingStrategyNames),
		TotalCount: totalCount,
	}, nil
}

// GetStatistics counts trades by when they closed, so a trade opened long ago still belongs to the week it was closed.
func (journalUseCase *ContractTradeJournalUseCase) GetStatistics(
	executionContext context.Context, viewerID uint, period string,
) (ContractTradeStatisticsDto, error) {
	periodDomain, periodError := NewTradeStatisticsPeriodDomain(period, ErrContractTradeValidation)
	if periodError != nil {
		return ContractTradeStatisticsDto{}, periodError
	}

	records, findError := journalUseCase.contractTradeRecordRepository.FindClosedByOwner(
		executionContext, viewerID, periodDomain.Since(journalUseCase.now()))
	if findError != nil {
		return ContractTradeStatisticsDto{}, findError
	}

	closedTrades := journalUseCase.figuresUseCase.SummariesOf(executionContext, records, tradingstrategy.NewTradingStrategyNamesDomain(nil, false))

	return NewContractTradeStatisticsDomain(periodDomain.Value(), closedTrades).Statistics(), nil
}

// PlanLiveComparison groups the person's closed trades that followed a strategy by symbol, each with the replay to set beside it.
func (journalUseCase *ContractTradeJournalUseCase) PlanLiveComparison(
	executionContext context.Context, viewerID uint, tradingStrategyID uint,
) (ContractTradeComparisonPlanDto, error) {
	records, findError := journalUseCase.contractTradeRecordRepository.FindClosedByOwnerAndTradingStrategy(
		executionContext, viewerID, tradingStrategyID)
	if findError != nil {
		return ContractTradeComparisonPlanDto{}, findError
	}

	setting, _, settingError := journalUseCase.tradeJournalSettingRepository.FindOneByUser(executionContext, viewerID)
	if settingError != nil {
		return ContractTradeComparisonPlanDto{}, settingError
	}

	closedTrades := journalUseCase.figuresUseCase.SummariesOf(executionContext, records, tradingstrategy.NewTradingStrategyNamesDomain(nil, false))

	return NewContractTradeLiveComparisonDomain(closedTrades, setting.ToDomain().TakerFeeRate()).Plan(), nil
}

// PrepareJournalLink reads what a bot round's link prefills and records nothing.
func (journalUseCase *ContractTradeJournalUseCase) PrepareJournalLink(
	executionContext context.Context, viewerID uint, journalLinkIdentifier string,
) (ContractTradePrefillDto, error) {
	linkRound, linkError := journalUseCase.tradeJournalLinkUseCase.FindOwnedRound(executionContext, viewerID, journalLinkIdentifier)
	if linkError != nil {
		return ContractTradePrefillDto{}, linkError
	}
	if !linkRound.IsContract() {
		return ContractTradePrefillDto{}, fmt.Errorf(
			"%w: 這條連結屬於現貨交易日誌", ErrJournalLinkNotFound)
	}

	prefillDomain := NewContractTradePrefillDomain(linkRound)
	openTrade, hasOpenTrade, openFindError := journalUseCase.contractTradeRecordRepository.
		FindOpenByOwnerSymbolDirection(executionContext, viewerID, linkRound.Symbol, prefillDomain.Direction())
	if openFindError != nil {
		return ContractTradePrefillDto{}, openFindError
	}

	return prefillDomain.Prefill(openTrade, hasOpenTrade), nil
}

// changeTrade is the one path every edit takes: read as the owner, change through the domain, save, and answer with the fresh detail.
func (journalUseCase *ContractTradeJournalUseCase) changeTrade(
	executionContext context.Context, viewerID uint, id uint,
	change func(recordDomain *ContractTradeRecordDomain, setting TradeJournalSettingDomain, now time.Time) error,
) (ContractTradeRecordDto, error) {
	record, findError := journalUseCase.findOwnedTrade(executionContext, viewerID, id)
	if findError != nil {
		return ContractTradeRecordDto{}, findError
	}

	setting, _, settingError := journalUseCase.tradeJournalSettingRepository.FindOneByUser(executionContext, viewerID)
	if settingError != nil {
		return ContractTradeRecordDto{}, settingError
	}

	recordDomain := record.ToDomain()
	if changeError := change(&recordDomain, setting.ToDomain(), journalUseCase.now()); changeError != nil {
		return ContractTradeRecordDto{}, changeError
	}

	savedRecord, saveError := journalUseCase.contractTradeRecordRepository.Save(
		executionContext, recordDomain.ToEntity())
	if saveError != nil {
		return ContractTradeRecordDto{}, saveError
	}

	return journalUseCase.figuresUseCase.DetailOf(executionContext, savedRecord), nil
}

func (journalUseCase *ContractTradeJournalUseCase) findOwnedTrade(
	executionContext context.Context, viewerID uint, id uint,
) (ContractTradeRecord, error) {
	record, findError := journalUseCase.contractTradeRecordRepository.FindOne(executionContext, id)
	if findError != nil {
		return ContractTradeRecord{}, findError
	}
	if record.OwnerID != viewerID {
		return ContractTradeRecord{}, ContractTradeNotFound(id)
	}

	return record, nil
}
