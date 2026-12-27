package tradejournal

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// ContractTradeJournalService is the application layer's only entry point for the contract trade journal; every trade answers not found to anyone but its owner.
type ContractTradeJournalService struct {
	contractTradeRecordRepository IContractTradeRecordRepository
	tradeTagRepository            ITradeTagRepository
	tradeJournalSettingRepository ITradeJournalSettingRepository
	followedStrategyUseCase       *FollowedStrategyUseCase
	contractTradingSymbolReader   IContractTradingSymbolReader
	figuresUseCase                *ContractTradeFiguresUseCase
	now                           func() time.Time
}

func NewContractTradeJournalService(
	contractTradeRecordRepository IContractTradeRecordRepository,
	tradeTagRepository ITradeTagRepository,
	tradeJournalSettingRepository ITradeJournalSettingRepository,
	followedStrategyUseCase *FollowedStrategyUseCase,
	contractTradingSymbolReader IContractTradingSymbolReader,
	figuresUseCase *ContractTradeFiguresUseCase,
	now func() time.Time,
) *ContractTradeJournalService {
	return &ContractTradeJournalService{
		contractTradeRecordRepository: contractTradeRecordRepository,
		tradeTagRepository:            tradeTagRepository,
		tradeJournalSettingRepository: tradeJournalSettingRepository,
		followedStrategyUseCase:       followedStrategyUseCase,
		contractTradingSymbolReader:   contractTradingSymbolReader,
		figuresUseCase:                figuresUseCase,
		now:                           now,
	}
}

// RecordTrade copies the round a journal link named onto the trade; a round that is missing or belongs to the spot journal simply leaves no source.
func (journalService *ContractTradeJournalService) RecordTrade(
	executionContext context.Context, viewerID uint, writeDto ContractTradeRecordWriteDto,
	linkRound *JournalLinkRoundDto,
) (ContractTradeRecordDto, error) {
	contractSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(writeDto.Symbol))
	if symbolError != nil {
		return ContractTradeRecordDto{}, fmt.Errorf("%w: %w", ErrContractTradeValidation, symbolError)
	}

	_, isRegistered, symbolFindError := journalService.contractTradingSymbolReader.FindBySymbol(
		executionContext, contractSymbol.Value())
	if symbolFindError != nil {
		return ContractTradeRecordDto{}, symbolFindError
	}
	if !isRegistered {
		return ContractTradeRecordDto{}, fmt.Errorf(
			"%w: 找不到這個合約標的 %s", ErrContractTradeValidation, contractSymbol.Value())
	}

	if writeDto.TradingStrategyID != nil {
		readsContracts, strategyError := journalService.followedStrategyUseCase.ReadsContracts(
			executionContext, viewerID, *writeDto.TradingStrategyID)
		if strategyError != nil {
			return ContractTradeRecordDto{}, strategyError
		}
		if !readsContracts {
			return ContractTradeRecordDto{}, fmt.Errorf("%w: 只能指名合約交易策略", ErrContractTradeValidation)
		}
	}

	setupTags, tagError := journalService.ownedTags(executionContext, viewerID, writeDto.SetupTagIDs)
	if tagError != nil {
		return ContractTradeRecordDto{}, tagError
	}

	setting, settingError := journalService.settingOf(executionContext, viewerID)
	if settingError != nil {
		return ContractTradeRecordDto{}, settingError
	}

	now := journalService.now()
	recordDomain, validationError := NewOpeningContractTradeRecordDomain(
		viewerID, contractSymbol.Value(), writeDto, setting.PricedFill(writeDto.FirstEntryFill, now), setupTags, now)
	if validationError != nil {
		return ContractTradeRecordDto{}, validationError
	}

	// The further fills are checked in memory before anything is stored, so a rejected one leaves no trade behind.
	if len(writeDto.AdditionalFills) > 0 {
		if fillsError := recordDomain.AddFills(setting.PricedFills(writeDto.AdditionalFills, now), now); fillsError != nil {
			return ContractTradeRecordDto{}, fillsError
		}
	}

	if linkRound != nil && linkRound.IsContract() {
		recordDomain.WithSource(*linkRound)
	}

	openTrade, hasOpenTrade, openFindError := journalService.contractTradeRecordRepository.
		FindOpenByOwnerSymbolDirection(
			executionContext, viewerID, contractSymbol.Value(), string(recordDomain.Direction()))
	if openFindError != nil {
		return ContractTradeRecordDto{}, openFindError
	}
	if hasOpenTrade {
		return ContractTradeRecordDto{}, ContractTradeOpenPositionExists(
			contractSymbol.Value(), recordDomain.DirectionInWords(), openTrade.ID)
	}

	createdRecord, createError := journalService.contractTradeRecordRepository.Create(
		executionContext, recordDomain.ToEntity())
	if createError != nil {
		return ContractTradeRecordDto{}, createError
	}

	return journalService.figuresUseCase.DetailOf(executionContext, createdRecord), nil
}

func (journalService *ContractTradeJournalService) AddFill(
	executionContext context.Context, viewerID uint, id uint, fillDto ContractTradeFillWriteDto,
) (ContractTradeRecordDto, error) {
	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, setting TradeJournalSettingDomain, now time.Time) error {
			return recordDomain.AddFill(setting.PricedFill(fillDto, now), now)
		})
}

// AddFills stores every fill in one save or none of them.
func (journalService *ContractTradeJournalService) AddFills(
	executionContext context.Context, viewerID uint, id uint, fillDtos []ContractTradeFillWriteDto,
) (ContractTradeRecordDto, error) {
	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, setting TradeJournalSettingDomain, now time.Time) error {
			return recordDomain.AddFills(setting.PricedFills(fillDtos, now), now)
		})
}

func (journalService *ContractTradeJournalService) AmendFill(
	executionContext context.Context, viewerID uint, id uint, fillID uint, fillDto ContractTradeFillWriteDto,
) (ContractTradeRecordDto, error) {
	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, setting TradeJournalSettingDomain, now time.Time) error {
			return recordDomain.AmendFill(fillID, setting.PricedFill(fillDto, now), now)
		})
}

func (journalService *ContractTradeJournalService) RemoveFill(
	executionContext context.Context, viewerID uint, id uint, fillID uint,
) (ContractTradeRecordDto, error) {
	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, _ TradeJournalSettingDomain, now time.Time) error {
			return recordDomain.RemoveFill(fillID, now)
		})
}

func (journalService *ContractTradeJournalService) AmendPlan(
	executionContext context.Context, viewerID uint, id uint, planDto TradePlanWriteDto,
) (ContractTradeRecordDto, error) {
	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, _ TradeJournalSettingDomain, _ time.Time) error {
			return recordDomain.AmendPlan(planDto)
		})
}

func (journalService *ContractTradeJournalService) AddNote(
	executionContext context.Context, viewerID uint, id uint, content string,
) (ContractTradeRecordDto, error) {
	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, _ TradeJournalSettingDomain, now time.Time) error {
			return recordDomain.AddNote(content, now)
		})
}

func (journalService *ContractTradeJournalService) WriteReview(
	executionContext context.Context, viewerID uint, id uint, reviewDto TradeReviewWriteDto,
) (ContractTradeRecordDto, error) {
	mistakeTags, tagError := journalService.ownedTags(executionContext, viewerID, reviewDto.MistakeTagIDs)
	if tagError != nil {
		return ContractTradeRecordDto{}, tagError
	}

	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, _ TradeJournalSettingDomain, now time.Time) error {
			return recordDomain.WriteReview(reviewDto, mistakeTags, now)
		})
}

func (journalService *ContractTradeJournalService) AssignSetupTags(
	executionContext context.Context, viewerID uint, id uint, setupTagIDs []uint,
) (ContractTradeRecordDto, error) {
	setupTags, tagError := journalService.ownedTags(executionContext, viewerID, setupTagIDs)
	if tagError != nil {
		return ContractTradeRecordDto{}, tagError
	}

	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *ContractTradeRecordDomain, _ TradeJournalSettingDomain, _ time.Time) error {
			return recordDomain.AssignSetupTags(setupTags)
		})
}

func (journalService *ContractTradeJournalService) DeleteTrade(
	executionContext context.Context, viewerID uint, id uint,
) error {
	if _, findError := journalService.findOwnedTrade(executionContext, viewerID, id); findError != nil {
		return findError
	}

	return journalService.contractTradeRecordRepository.MarkDeleted(executionContext, id, journalService.now().UTC())
}

func (journalService *ContractTradeJournalService) GetTrade(
	executionContext context.Context, viewerID uint, id uint,
) (ContractTradeRecordDto, error) {
	record, findError := journalService.findOwnedTrade(executionContext, viewerID, id)
	if findError != nil {
		return ContractTradeRecordDto{}, findError
	}

	return journalService.figuresUseCase.DetailOf(executionContext, record), nil
}

// ListTrades works out each trade's money figures but not its excursions or liquidation price, which only the detail needs.
func (journalService *ContractTradeJournalService) ListTrades(
	executionContext context.Context, viewerID uint, queryDto TradeListQueryDto,
) (ContractTradeRecordPageDto, error) {
	filter, queryError := NewTradeListQueryDomain(queryDto, ErrContractTradeValidation).Filter(journalService.now)
	if queryError != nil {
		return ContractTradeRecordPageDto{}, queryError
	}

	records, totalCount, findError := journalService.contractTradeRecordRepository.FindPageByOwner(
		executionContext, viewerID, filter)
	if findError != nil {
		return ContractTradeRecordPageDto{}, findError
	}

	tradingStrategyIDs := make([]*uint, 0, len(records))
	for _, record := range records {
		tradingStrategyIDs = append(tradingStrategyIDs, record.TradingStrategyID)
	}
	tradingStrategyNames := journalService.followedStrategyUseCase.NamesOf(executionContext, viewerID, tradingStrategyIDs)

	return ContractTradeRecordPageDto{
		Trades:     journalService.figuresUseCase.SummariesOf(executionContext, records, tradingStrategyNames),
		TotalCount: totalCount,
	}, nil
}

// GetStatistics counts trades by when they closed, so a trade opened long ago still belongs to the week it was closed.
func (journalService *ContractTradeJournalService) GetStatistics(
	executionContext context.Context, viewerID uint, period string,
) (ContractTradeStatisticsDto, error) {
	periodDomain, periodError := NewTradeStatisticsPeriodDomain(period, ErrContractTradeValidation)
	if periodError != nil {
		return ContractTradeStatisticsDto{}, periodError
	}

	records, findError := journalService.contractTradeRecordRepository.FindClosedByOwner(
		executionContext, viewerID, periodDomain.Since(journalService.now()))
	if findError != nil {
		return ContractTradeStatisticsDto{}, findError
	}

	closedTrades := journalService.figuresUseCase.SummariesOf(executionContext, records, tradingstrategy.NewTradingStrategyNamesDomain(nil, false))

	return NewContractTradeStatisticsDomain(periodDomain.Value(), closedTrades).Statistics(), nil
}

// PlanLiveComparison groups the person's closed trades that followed a strategy by symbol, each with the replay to set beside it.
func (journalService *ContractTradeJournalService) PlanLiveComparison(
	executionContext context.Context, viewerID uint, tradingStrategyID uint,
) (ContractTradeComparisonPlanDto, error) {
	records, findError := journalService.contractTradeRecordRepository.FindClosedByOwnerAndTradingStrategy(
		executionContext, viewerID, tradingStrategyID)
	if findError != nil {
		return ContractTradeComparisonPlanDto{}, findError
	}

	setting, settingError := journalService.settingOf(executionContext, viewerID)
	if settingError != nil {
		return ContractTradeComparisonPlanDto{}, settingError
	}

	closedTrades := journalService.figuresUseCase.SummariesOf(executionContext, records, tradingstrategy.NewTradingStrategyNamesDomain(nil, false))

	return NewContractTradeLiveComparisonDomain(closedTrades, setting.TakerFeeRate()).Plan(), nil
}

// ComposeLiveComparison lines each group up with how its replay went.
func (journalService *ContractTradeJournalService) ComposeLiveComparison(
	groups []ContractTradeComparisonGroupDto, attempts []ContractTradeBacktestAttemptDto,
) []ContractTradeLiveComparisonRowDto {
	return NewContractTradeLiveComparisonDomain(nil, decimal.Zero).Compose(groups, attempts)
}

// ComposeLiveComparisonForDeletedTradingStrategy keeps the live figures of a strategy that no longer exists.
func (journalService *ContractTradeJournalService) ComposeLiveComparisonForDeletedTradingStrategy(
	groups []ContractTradeComparisonGroupDto,
) []ContractTradeLiveComparisonRowDto {
	return NewContractTradeLiveComparisonDomain(nil, decimal.Zero).ComposeForDeletedTradingStrategy(groups)
}

// PrepareJournalLink reads what a bot round's link prefills and records nothing.
func (journalService *ContractTradeJournalService) PrepareJournalLink(
	executionContext context.Context, viewerID uint, linkRound JournalLinkRoundDto,
) (ContractTradePrefillDto, error) {
	if !linkRound.IsContract() {
		return ContractTradePrefillDto{}, fmt.Errorf(
			"%w: 這條連結屬於現貨交易日誌", ErrJournalLinkNotFound)
	}

	prefillDomain := NewContractTradePrefillDomain(linkRound)
	openTrade, hasOpenTrade, openFindError := journalService.contractTradeRecordRepository.
		FindOpenByOwnerSymbolDirection(executionContext, viewerID, linkRound.Symbol, prefillDomain.Direction())
	if openFindError != nil {
		return ContractTradePrefillDto{}, openFindError
	}

	return prefillDomain.Prefill(openTrade, hasOpenTrade), nil
}

// changeTrade is the one path every edit takes: read as the owner, change through the domain, save, and answer with the fresh detail.
func (journalService *ContractTradeJournalService) changeTrade(
	executionContext context.Context, viewerID uint, id uint,
	change func(recordDomain *ContractTradeRecordDomain, setting TradeJournalSettingDomain, now time.Time) error,
) (ContractTradeRecordDto, error) {
	record, findError := journalService.findOwnedTrade(executionContext, viewerID, id)
	if findError != nil {
		return ContractTradeRecordDto{}, findError
	}

	setting, settingError := journalService.settingOf(executionContext, viewerID)
	if settingError != nil {
		return ContractTradeRecordDto{}, settingError
	}

	recordDomain := record.ToDomain()
	if changeError := change(&recordDomain, setting, journalService.now()); changeError != nil {
		return ContractTradeRecordDto{}, changeError
	}

	savedRecord, saveError := journalService.contractTradeRecordRepository.Save(
		executionContext, recordDomain.ToEntity())
	if saveError != nil {
		return ContractTradeRecordDto{}, saveError
	}

	return journalService.figuresUseCase.DetailOf(executionContext, savedRecord), nil
}

func (journalService *ContractTradeJournalService) findOwnedTrade(
	executionContext context.Context, viewerID uint, id uint,
) (ContractTradeRecord, error) {
	record, findError := journalService.contractTradeRecordRepository.FindOne(executionContext, id)
	if findError != nil {
		return ContractTradeRecord{}, findError
	}
	if record.OwnerID != viewerID {
		return ContractTradeRecord{}, ContractTradeNotFound(id)
	}

	return record, nil
}

func (journalService *ContractTradeJournalService) settingOf(
	executionContext context.Context, viewerID uint,
) (TradeJournalSettingDomain, error) {
	setting, _, findError := journalService.tradeJournalSettingRepository.FindOneByUser(executionContext, viewerID)
	if findError != nil {
		return TradeJournalSettingDomain{}, findError
	}

	return NewTradeJournalSettingDomain(setting), nil
}

// ownedTags answers not found for any tag that is missing or somebody else's; tags are shared by both journals.
func (journalService *ContractTradeJournalService) ownedTags(
	executionContext context.Context, viewerID uint, tagIDs []uint,
) ([]TradeTag, error) {
	foundTags, findError := journalService.tradeTagRepository.FindByIDs(executionContext, tagIDs)
	if findError != nil {
		return nil, findError
	}

	return NewTradeTagSelectionDomain(foundTags, viewerID).Select(tagIDs)
}

type ContractTradeJournalApplication struct {
	contractTradeJournalService *ContractTradeJournalService
	tradeJournalLinkService     *TradeJournalLinkService
}

func NewContractTradeJournalApplication(
	contractTradeJournalService *ContractTradeJournalService,
	tradeJournalLinkService *TradeJournalLinkService,
) *ContractTradeJournalApplication {
	return &ContractTradeJournalApplication{
		contractTradeJournalService: contractTradeJournalService,
		tradeJournalLinkService:     tradeJournalLinkService,
	}
}

// RecordTrade still records a trade whose link round was forgotten since the page opened, only without its source.
func (journalApplication *ContractTradeJournalApplication) RecordTrade(
	executionContext context.Context, viewerID uint, writeDto ContractTradeRecordWriteDto,
) (ContractTradeRecordDto, error) {
	linkRound := journalApplication.tradeJournalLinkService.FindOwnedRoundIfRemembered(
		executionContext, viewerID, writeDto.JournalLinkIdentifier)

	return journalApplication.contractTradeJournalService.RecordTrade(executionContext, viewerID, writeDto, linkRound)
}

func (journalApplication *ContractTradeJournalApplication) AddFill(
	executionContext context.Context, viewerID uint, id uint, fillDto ContractTradeFillWriteDto,
) (ContractTradeRecordDto, error) {
	return journalApplication.contractTradeJournalService.AddFill(executionContext, viewerID, id, fillDto)
}

func (journalApplication *ContractTradeJournalApplication) AddFills(
	executionContext context.Context, viewerID uint, id uint, fillDtos []ContractTradeFillWriteDto,
) (ContractTradeRecordDto, error) {
	return journalApplication.contractTradeJournalService.AddFills(executionContext, viewerID, id, fillDtos)
}

func (journalApplication *ContractTradeJournalApplication) AmendFill(
	executionContext context.Context, viewerID uint, id uint, fillID uint, fillDto ContractTradeFillWriteDto,
) (ContractTradeRecordDto, error) {
	return journalApplication.contractTradeJournalService.AmendFill(executionContext, viewerID, id, fillID, fillDto)
}

func (journalApplication *ContractTradeJournalApplication) RemoveFill(
	executionContext context.Context, viewerID uint, id uint, fillID uint,
) (ContractTradeRecordDto, error) {
	return journalApplication.contractTradeJournalService.RemoveFill(executionContext, viewerID, id, fillID)
}

func (journalApplication *ContractTradeJournalApplication) AmendPlan(
	executionContext context.Context, viewerID uint, id uint, planDto TradePlanWriteDto,
) (ContractTradeRecordDto, error) {
	return journalApplication.contractTradeJournalService.AmendPlan(executionContext, viewerID, id, planDto)
}

func (journalApplication *ContractTradeJournalApplication) AddNote(
	executionContext context.Context, viewerID uint, id uint, content string,
) (ContractTradeRecordDto, error) {
	return journalApplication.contractTradeJournalService.AddNote(executionContext, viewerID, id, content)
}

func (journalApplication *ContractTradeJournalApplication) WriteReview(
	executionContext context.Context, viewerID uint, id uint, reviewDto TradeReviewWriteDto,
) (ContractTradeRecordDto, error) {
	return journalApplication.contractTradeJournalService.WriteReview(executionContext, viewerID, id, reviewDto)
}

func (journalApplication *ContractTradeJournalApplication) AssignSetupTags(
	executionContext context.Context, viewerID uint, id uint, setupTagIDs []uint,
) (ContractTradeRecordDto, error) {
	return journalApplication.contractTradeJournalService.AssignSetupTags(executionContext, viewerID, id, setupTagIDs)
}

func (journalApplication *ContractTradeJournalApplication) DeleteTrade(
	executionContext context.Context, viewerID uint, id uint,
) error {
	return journalApplication.contractTradeJournalService.DeleteTrade(executionContext, viewerID, id)
}

func (journalApplication *ContractTradeJournalApplication) GetTrade(
	executionContext context.Context, viewerID uint, id uint,
) (ContractTradeRecordDto, error) {
	return journalApplication.contractTradeJournalService.GetTrade(executionContext, viewerID, id)
}

func (journalApplication *ContractTradeJournalApplication) ListTrades(
	executionContext context.Context, viewerID uint, queryDto TradeListQueryDto,
) (ContractTradeRecordPageDto, error) {
	return journalApplication.contractTradeJournalService.ListTrades(executionContext, viewerID, queryDto)
}

func (journalApplication *ContractTradeJournalApplication) GetStatistics(
	executionContext context.Context, viewerID uint, period string,
) (ContractTradeStatisticsDto, error) {
	return journalApplication.contractTradeJournalService.GetStatistics(executionContext, viewerID, period)
}

func (journalApplication *ContractTradeJournalApplication) PrepareJournalLink(
	executionContext context.Context, viewerID uint, journalLinkIdentifier string,
) (ContractTradePrefillDto, error) {
	linkRound, linkError := journalApplication.tradeJournalLinkService.FindOwnedRound(
		executionContext, viewerID, journalLinkIdentifier)
	if linkError != nil {
		return ContractTradePrefillDto{}, linkError
	}

	return journalApplication.contractTradeJournalService.PrepareJournalLink(executionContext, viewerID, linkRound)
}
