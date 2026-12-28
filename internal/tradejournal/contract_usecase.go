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
func (u *ContractTradeJournalUseCase) RecordTrade(
	ctx context.Context, viewerID uint, writeDto ContractTradeRecordWriteDto,
) (ContractTradeRecordDto, error) {
	recordDomain, openingError := u.openingUseCase.Open(ctx, viewerID, writeDto)
	if openingError != nil {
		return ContractTradeRecordDto{}, openingError
	}

	openedTrade := recordDomain.ToEntity()
	openTrade, hasOpenTrade, openFindError := u.contractTradeRecordRepository.FindOpenByOwnerSymbolDirection(
		ctx, viewerID, openedTrade.Symbol, openedTrade.Direction)
	if openFindError != nil {
		return ContractTradeRecordDto{}, openFindError
	}
	if hasOpenTrade {
		return ContractTradeRecordDto{}, ContractTradeOpenPositionExists(
			openedTrade.Symbol, recordDomain.DirectionInWords(), openTrade.ID)
	}

	createdRecord, createError := u.contractTradeRecordRepository.Create(ctx, openedTrade)
	if createError != nil {
		return ContractTradeRecordDto{}, createError
	}

	return u.figuresUseCase.DetailOf(ctx, createdRecord), nil
}

func (u *ContractTradeJournalUseCase) AddFill(
	ctx context.Context, viewerID uint, id uint, fillDto ContractTradeFillWriteDto,
) (ContractTradeRecordDto, error) {
	return u.changeTrade(ctx, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, setting TradeJournalSettingDomain, now time.Time) error {
			return recordDomain.AddFill(setting.PricedFill(fillDto, now), now)
		})
}

// AddFills stores every fill in one save or none of them.
func (u *ContractTradeJournalUseCase) AddFills(
	ctx context.Context, viewerID uint, id uint, fillDtos []ContractTradeFillWriteDto,
) (ContractTradeRecordDto, error) {
	return u.changeTrade(ctx, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, setting TradeJournalSettingDomain, now time.Time) error {
			return recordDomain.AddFills(setting.PricedFills(fillDtos, now), now)
		})
}

func (u *ContractTradeJournalUseCase) AmendFill(
	ctx context.Context, viewerID uint, id uint, fillID uint, fillDto ContractTradeFillWriteDto,
) (ContractTradeRecordDto, error) {
	return u.changeTrade(ctx, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, setting TradeJournalSettingDomain, now time.Time) error {
			return recordDomain.AmendFill(fillID, setting.PricedFill(fillDto, now), now)
		})
}

func (u *ContractTradeJournalUseCase) RemoveFill(
	ctx context.Context, viewerID uint, id uint, fillID uint,
) (ContractTradeRecordDto, error) {
	return u.changeTrade(ctx, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, _ TradeJournalSettingDomain, now time.Time) error {
			return recordDomain.RemoveFill(fillID, now)
		})
}

func (u *ContractTradeJournalUseCase) AmendPlan(
	ctx context.Context, viewerID uint, id uint, planDto TradePlanWriteDto,
) (ContractTradeRecordDto, error) {
	return u.changeTrade(ctx, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, _ TradeJournalSettingDomain, _ time.Time) error {
			return recordDomain.AmendPlan(planDto)
		})
}

func (u *ContractTradeJournalUseCase) AddNote(
	ctx context.Context, viewerID uint, id uint, content string,
) (ContractTradeRecordDto, error) {
	return u.changeTrade(ctx, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, _ TradeJournalSettingDomain, now time.Time) error {
			return recordDomain.AddNote(content, now)
		})
}

func (u *ContractTradeJournalUseCase) WriteReview(
	ctx context.Context, viewerID uint, id uint, reviewDto TradeReviewWriteDto,
) (ContractTradeRecordDto, error) {
	mistakeTags, tagError := u.ownedTradeTagUseCase.ListByIDs(ctx, viewerID, reviewDto.MistakeTagIDs)
	if tagError != nil {
		return ContractTradeRecordDto{}, tagError
	}

	return u.changeTrade(ctx, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, _ TradeJournalSettingDomain, now time.Time) error {
			return recordDomain.WriteReview(reviewDto, mistakeTags, now)
		})
}

func (u *ContractTradeJournalUseCase) AssignSetupTags(
	ctx context.Context, viewerID uint, id uint, setupTagIDs []uint,
) (ContractTradeRecordDto, error) {
	setupTags, tagError := u.ownedTradeTagUseCase.ListByIDs(ctx, viewerID, setupTagIDs)
	if tagError != nil {
		return ContractTradeRecordDto{}, tagError
	}

	return u.changeTrade(ctx, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, _ TradeJournalSettingDomain, _ time.Time) error {
			return recordDomain.AssignSetupTags(setupTags)
		})
}

func (u *ContractTradeJournalUseCase) DeleteTrade(
	ctx context.Context, viewerID uint, id uint,
) error {
	if _, findError := u.findOwnedTrade(ctx, viewerID, id); findError != nil {
		return findError
	}

	return u.contractTradeRecordRepository.MarkDeleted(ctx, id, u.now().UTC())
}

func (u *ContractTradeJournalUseCase) GetTrade(
	ctx context.Context, viewerID uint, id uint,
) (ContractTradeRecordDto, error) {
	record, findError := u.findOwnedTrade(ctx, viewerID, id)
	if findError != nil {
		return ContractTradeRecordDto{}, findError
	}

	return u.figuresUseCase.DetailOf(ctx, record), nil
}

// ListTrades works out each trade's money figures but not its excursions or liquidation price, which only the detail needs.
func (u *ContractTradeJournalUseCase) ListTrades(
	ctx context.Context, viewerID uint, queryDto TradeListQueryDto,
) (ContractTradeRecordPageDto, error) {
	filter, queryError := NewTradeListQueryDomain(queryDto, ErrContractTradeValidation).Filter(u.now)
	if queryError != nil {
		return ContractTradeRecordPageDto{}, queryError
	}

	records, totalCount, findError := u.contractTradeRecordRepository.ListPageByOwner(
		ctx, viewerID, filter)
	if findError != nil {
		return ContractTradeRecordPageDto{}, findError
	}

	tradingStrategyIDs := make([]*uint, 0, len(records))
	for _, record := range records {
		tradingStrategyIDs = append(tradingStrategyIDs, record.TradingStrategyID)
	}
	tradingStrategyNames := u.followedStrategyUseCase.NamesOf(ctx, viewerID, tradingStrategyIDs)

	return ContractTradeRecordPageDto{
		Trades:     u.figuresUseCase.SummariesOf(ctx, records, tradingStrategyNames),
		TotalCount: totalCount,
	}, nil
}

// GetStatistics counts trades by when they closed, so a trade opened long ago still belongs to the week it was closed.
func (u *ContractTradeJournalUseCase) GetStatistics(
	ctx context.Context, viewerID uint, period string,
) (ContractTradeStatisticsDto, error) {
	periodDomain, periodError := NewTradeStatisticsPeriodDomain(period, ErrContractTradeValidation)
	if periodError != nil {
		return ContractTradeStatisticsDto{}, periodError
	}

	records, findError := u.contractTradeRecordRepository.ListClosedByOwner(
		ctx, viewerID, periodDomain.Since(u.now()))
	if findError != nil {
		return ContractTradeStatisticsDto{}, findError
	}

	closedTrades := u.figuresUseCase.SummariesOf(ctx, records, tradingstrategy.NewTradingStrategyNamesDomain(nil, false))

	return NewContractTradeStatisticsDomain(periodDomain.Value(), closedTrades).Statistics(), nil
}

// PlanLiveComparison groups the person's closed trades that followed a strategy by symbol, each with the replay to set beside it.
func (u *ContractTradeJournalUseCase) PlanLiveComparison(
	ctx context.Context, viewerID uint, tradingStrategyID uint,
) (ContractTradeComparisonPlanDto, error) {
	records, findError := u.contractTradeRecordRepository.ListClosedByOwnerAndTradingStrategy(
		ctx, viewerID, tradingStrategyID)
	if findError != nil {
		return ContractTradeComparisonPlanDto{}, findError
	}

	setting, _, settingError := u.tradeJournalSettingRepository.FindByUser(ctx, viewerID)
	if settingError != nil {
		return ContractTradeComparisonPlanDto{}, settingError
	}

	closedTrades := u.figuresUseCase.SummariesOf(ctx, records, tradingstrategy.NewTradingStrategyNamesDomain(nil, false))

	return NewContractTradeLiveComparisonDomain(closedTrades, setting.ToDomain().TakerFeeRate()).Plan(), nil
}

// PrepareJournalLink reads what a bot round's link prefills and records nothing.
func (u *ContractTradeJournalUseCase) PrepareJournalLink(
	ctx context.Context, viewerID uint, journalLinkIdentifier string,
) (ContractTradePrefillDto, error) {
	linkRound, linkError := u.tradeJournalLinkUseCase.GetOwnedRound(ctx, viewerID, journalLinkIdentifier)
	if linkError != nil {
		return ContractTradePrefillDto{}, linkError
	}
	if !linkRound.IsContract() {
		return ContractTradePrefillDto{}, fmt.Errorf(
			"%w: 這條連結屬於現貨交易日誌", ErrJournalLinkNotFound)
	}

	prefillDomain := NewContractTradePrefillDomain(linkRound)
	openTrade, hasOpenTrade, openFindError := u.contractTradeRecordRepository.
		FindOpenByOwnerSymbolDirection(ctx, viewerID, linkRound.Symbol, prefillDomain.Direction())
	if openFindError != nil {
		return ContractTradePrefillDto{}, openFindError
	}

	return prefillDomain.Prefill(openTrade, hasOpenTrade), nil
}

// changeTrade is the one path every edit takes: read as the owner, change through the domain, save, and answer with the fresh detail.
func (u *ContractTradeJournalUseCase) changeTrade(
	ctx context.Context, viewerID uint, id uint,
	change func(recordDomain *ContractTradeRecordDomain, setting TradeJournalSettingDomain, now time.Time) error,
) (ContractTradeRecordDto, error) {
	record, findError := u.findOwnedTrade(ctx, viewerID, id)
	if findError != nil {
		return ContractTradeRecordDto{}, findError
	}

	setting, _, settingError := u.tradeJournalSettingRepository.FindByUser(ctx, viewerID)
	if settingError != nil {
		return ContractTradeRecordDto{}, settingError
	}

	recordDomain := record.ToDomain()
	if changeError := change(&recordDomain, setting.ToDomain(), u.now()); changeError != nil {
		return ContractTradeRecordDto{}, changeError
	}

	savedRecord, saveError := u.contractTradeRecordRepository.Save(
		ctx, recordDomain.ToEntity())
	if saveError != nil {
		return ContractTradeRecordDto{}, saveError
	}

	return u.figuresUseCase.DetailOf(ctx, savedRecord), nil
}

func (u *ContractTradeJournalUseCase) findOwnedTrade(
	ctx context.Context, viewerID uint, id uint,
) (ContractTradeRecord, error) {
	record, findError := u.contractTradeRecordRepository.FindByID(ctx, id)
	if findError != nil {
		return ContractTradeRecord{}, findError
	}
	if record.OwnerID != viewerID {
		return ContractTradeRecord{}, ContractTradeNotFound(id)
	}

	return record, nil
}
