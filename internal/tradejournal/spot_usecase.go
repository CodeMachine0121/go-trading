package tradejournal

import (
	"context"
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// SpotTradeJournalService keeps the spot trade journal; every trade answers not found to anyone but its owner.
type SpotTradeJournalService struct {
	spotTradeRecordRepository ISpotTradeRecordRepository
	openingUseCase            *SpotTradeOpeningUseCase
	figuresUseCase            *SpotTradeFiguresUseCase
	tradingSymbolReader       ITradingSymbolReader
	followedStrategyUseCase   *FollowedStrategyUseCase
	ownedTradeTagUseCase      *OwnedTradeTagUseCase
	tradeJournalLinkService   *TradeJournalLinkService
	now                       func() time.Time
}

func NewSpotTradeJournalService(
	spotTradeRecordRepository ISpotTradeRecordRepository,
	openingUseCase *SpotTradeOpeningUseCase,
	figuresUseCase *SpotTradeFiguresUseCase,
	tradingSymbolReader ITradingSymbolReader,
	followedStrategyUseCase *FollowedStrategyUseCase,
	ownedTradeTagUseCase *OwnedTradeTagUseCase,
	tradeJournalLinkService *TradeJournalLinkService,
	now func() time.Time,
) *SpotTradeJournalService {
	return &SpotTradeJournalService{
		spotTradeRecordRepository: spotTradeRecordRepository,
		openingUseCase:            openingUseCase,
		figuresUseCase:            figuresUseCase,
		tradingSymbolReader:       tradingSymbolReader,
		followedStrategyUseCase:   followedStrategyUseCase,
		ownedTradeTagUseCase:      ownedTradeTagUseCase,
		tradeJournalLinkService:   tradeJournalLinkService,
		now:                       now,
	}
}

// RecordTrade refuses a second open trade of the same symbol.
func (journalService *SpotTradeJournalService) RecordTrade(
	executionContext context.Context, viewerID uint, writeDto SpotTradeRecordWriteDto,
) (SpotTradeRecordDto, error) {
	recordDomain, openingError := journalService.openingUseCase.Open(executionContext, viewerID, writeDto)
	if openingError != nil {
		return SpotTradeRecordDto{}, openingError
	}

	openedTrade := recordDomain.ToEntity()
	openTrade, hasOpenTrade, openFindError := journalService.spotTradeRecordRepository.FindOpenByOwnerSymbol(
		executionContext, viewerID, openedTrade.Symbol)
	if openFindError != nil {
		return SpotTradeRecordDto{}, openFindError
	}
	if hasOpenTrade {
		return SpotTradeRecordDto{}, SpotTradeOpenHoldingExists(openedTrade.Symbol, openTrade.ID)
	}

	createdRecord, createError := journalService.spotTradeRecordRepository.Create(executionContext, openedTrade)
	if createError != nil {
		return SpotTradeRecordDto{}, createError
	}

	return journalService.figuresUseCase.DetailOf(executionContext, createdRecord), nil
}

func (journalService *SpotTradeJournalService) AddFill(
	executionContext context.Context, viewerID uint, id uint, fillDto SpotTradeFillWriteDto,
) (SpotTradeRecordDto, error) {
	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.AddFill(fillDto.ToEntity(now), now)
		})
}

// AddFills stores every fill in one save or none of them.
func (journalService *SpotTradeJournalService) AddFills(
	executionContext context.Context, viewerID uint, id uint, fillDtos []SpotTradeFillWriteDto,
) (SpotTradeRecordDto, error) {
	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, now time.Time) error {
			fills := make([]SpotTradeFill, 0, len(fillDtos))
			for _, fillDto := range fillDtos {
				fills = append(fills, fillDto.ToEntity(now))
			}

			return recordDomain.AddFills(fills, now)
		})
}

func (journalService *SpotTradeJournalService) AmendFill(
	executionContext context.Context, viewerID uint, id uint, fillID uint, fillDto SpotTradeFillWriteDto,
) (SpotTradeRecordDto, error) {
	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.AmendFill(fillID, fillDto.ToEntity(now), now)
		})
}

func (journalService *SpotTradeJournalService) RemoveFill(
	executionContext context.Context, viewerID uint, id uint, fillID uint,
) (SpotTradeRecordDto, error) {
	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.RemoveFill(fillID, now)
		})
}

func (journalService *SpotTradeJournalService) AmendPlan(
	executionContext context.Context, viewerID uint, id uint, planDto TradePlanWriteDto,
) (SpotTradeRecordDto, error) {
	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, _ time.Time) error {
			return recordDomain.AmendPlan(planDto)
		})
}

func (journalService *SpotTradeJournalService) AddNote(
	executionContext context.Context, viewerID uint, id uint, content string,
) (SpotTradeRecordDto, error) {
	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.AddNote(content, now)
		})
}

func (journalService *SpotTradeJournalService) WriteReview(
	executionContext context.Context, viewerID uint, id uint, reviewDto TradeReviewWriteDto,
) (SpotTradeRecordDto, error) {
	mistakeTags, tagError := journalService.ownedTradeTagUseCase.ListByIDs(executionContext, viewerID, reviewDto.MistakeTagIDs)
	if tagError != nil {
		return SpotTradeRecordDto{}, tagError
	}

	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.WriteReview(reviewDto, mistakeTags, now)
		})
}

func (journalService *SpotTradeJournalService) AssignSetupTags(
	executionContext context.Context, viewerID uint, id uint, setupTagIDs []uint,
) (SpotTradeRecordDto, error) {
	setupTags, tagError := journalService.ownedTradeTagUseCase.ListByIDs(executionContext, viewerID, setupTagIDs)
	if tagError != nil {
		return SpotTradeRecordDto{}, tagError
	}

	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, _ time.Time) error {
			return recordDomain.AssignSetupTags(setupTags)
		})
}

func (journalService *SpotTradeJournalService) DeleteTrade(executionContext context.Context, viewerID uint, id uint) error {
	if _, findError := journalService.findOwnedTrade(executionContext, viewerID, id); findError != nil {
		return findError
	}

	return journalService.spotTradeRecordRepository.MarkDeleted(executionContext, id, journalService.now().UTC())
}

func (journalService *SpotTradeJournalService) GetTrade(
	executionContext context.Context, viewerID uint, id uint,
) (SpotTradeRecordDto, error) {
	record, findError := journalService.findOwnedTrade(executionContext, viewerID, id)
	if findError != nil {
		return SpotTradeRecordDto{}, findError
	}

	return journalService.figuresUseCase.DetailOf(executionContext, record), nil
}

// ListTrades works out each trade's money figures but not its excursions, which only the detail needs.
func (journalService *SpotTradeJournalService) ListTrades(
	executionContext context.Context, viewerID uint, queryDto TradeListQueryDto,
) (SpotTradeRecordPageDto, error) {
	filter, queryError := NewTradeListQueryDomain(queryDto, ErrSpotTradeValidation).Filter(journalService.now)
	if queryError != nil {
		return SpotTradeRecordPageDto{}, queryError
	}

	records, totalCount, findError := journalService.spotTradeRecordRepository.FindPageByOwner(
		executionContext, viewerID, filter)
	if findError != nil {
		return SpotTradeRecordPageDto{}, findError
	}

	tradingStrategyIDs := make([]*uint, 0, len(records))
	for _, record := range records {
		tradingStrategyIDs = append(tradingStrategyIDs, record.TradingStrategyID)
	}
	tradingStrategyNames := journalService.followedStrategyUseCase.NamesOf(executionContext, viewerID, tradingStrategyIDs)

	return SpotTradeRecordPageDto{
		Trades:     journalService.figuresUseCase.SummariesOf(executionContext, records, tradingStrategyNames),
		TotalCount: totalCount,
	}, nil
}

// GetStatistics counts trades by when they closed, one group per market.
func (journalService *SpotTradeJournalService) GetStatistics(
	executionContext context.Context, viewerID uint, period string,
) (SpotTradeStatisticsDto, error) {
	periodDomain, periodError := NewTradeStatisticsPeriodDomain(period, ErrSpotTradeValidation)
	if periodError != nil {
		return SpotTradeStatisticsDto{}, periodError
	}

	records, findError := journalService.spotTradeRecordRepository.FindClosedByOwner(
		executionContext, viewerID, periodDomain.Since(journalService.now()))
	if findError != nil {
		return SpotTradeStatisticsDto{}, findError
	}

	return NewSpotTradeStatisticsDomain(periodDomain.Value(), journalService.figuresUseCase.SummariesOf(executionContext, records, tradingstrategy.NewTradingStrategyNamesDomain(nil, false))).
		Statistics(), nil
}

// PlanLiveComparison groups the person's closed spot trades that followed a strategy by symbol, each with the replay to set beside it.
func (journalService *SpotTradeJournalService) PlanLiveComparison(
	executionContext context.Context, viewerID uint, tradingStrategyID uint,
) (SpotTradeComparisonPlanDto, error) {
	records, findError := journalService.spotTradeRecordRepository.FindClosedByOwnerAndTradingStrategy(
		executionContext, viewerID, tradingStrategyID)
	if findError != nil {
		return SpotTradeComparisonPlanDto{}, findError
	}

	return NewSpotTradeLiveComparisonDomain(journalService.figuresUseCase.SummariesOf(executionContext, records, tradingstrategy.NewTradingStrategyNamesDomain(nil, false))).Plan(), nil
}

// PrepareJournalLink reads what a spot bot round's link prefills and records nothing.
func (journalService *SpotTradeJournalService) PrepareJournalLink(
	executionContext context.Context, viewerID uint, journalLinkIdentifier string,
) (SpotTradePrefillDto, error) {
	linkRound, linkError := journalService.tradeJournalLinkService.FindOwnedRound(executionContext, viewerID, journalLinkIdentifier)
	if linkError != nil {
		return SpotTradePrefillDto{}, linkError
	}
	if linkRound.IsContract() {
		return SpotTradePrefillDto{}, fmt.Errorf("%w: 這條連結屬於合約交易日誌", ErrJournalLinkNotFound)
	}

	tradingSymbol, _, symbolError := journalService.tradingSymbolReader.FindBySymbol(executionContext, linkRound.Symbol)
	if symbolError != nil {
		return SpotTradePrefillDto{}, symbolError
	}

	openTrade, hasOpenTrade, openFindError := journalService.spotTradeRecordRepository.FindOpenByOwnerSymbol(
		executionContext, viewerID, linkRound.Symbol)
	if openFindError != nil {
		return SpotTradePrefillDto{}, openFindError
	}

	return NewSpotTradePrefillDomain(linkRound, tradingSymbol.Market).Prefill(openTrade, hasOpenTrade), nil
}

// changeTrade is the one path every edit takes: read as the owner, change through the domain, save, and answer with the fresh detail.
func (journalService *SpotTradeJournalService) changeTrade(
	executionContext context.Context, viewerID uint, id uint,
	change func(recordDomain *SpotTradeRecordDomain, now time.Time) error,
) (SpotTradeRecordDto, error) {
	record, findError := journalService.findOwnedTrade(executionContext, viewerID, id)
	if findError != nil {
		return SpotTradeRecordDto{}, findError
	}

	recordDomain := record.ToDomain()
	if changeError := change(&recordDomain, journalService.now()); changeError != nil {
		return SpotTradeRecordDto{}, changeError
	}

	savedRecord, saveError := journalService.spotTradeRecordRepository.Save(executionContext, recordDomain.ToEntity())
	if saveError != nil {
		return SpotTradeRecordDto{}, saveError
	}

	return journalService.figuresUseCase.DetailOf(executionContext, savedRecord), nil
}

func (journalService *SpotTradeJournalService) findOwnedTrade(
	executionContext context.Context, viewerID uint, id uint,
) (SpotTradeRecord, error) {
	record, findError := journalService.spotTradeRecordRepository.FindOne(executionContext, id)
	if findError != nil {
		return SpotTradeRecord{}, findError
	}
	if record.OwnerID != viewerID {
		return SpotTradeRecord{}, SpotTradeNotFound(id)
	}

	return record, nil
}
