package tradejournal

import (
	"context"
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// SpotTradeJournalUseCase keeps the spot trade journal; every trade answers not found to anyone but its owner.
type SpotTradeJournalUseCase struct {
	spotTradeRecordRepository ISpotTradeRecordRepository
	openingUseCase            *SpotTradeOpeningUseCase
	figuresUseCase            *SpotTradeFiguresUseCase
	tradingSymbolReader       ITradingSymbolReader
	followedStrategyUseCase   *FollowedStrategyUseCase
	ownedTradeTagUseCase      *OwnedTradeTagUseCase
	tradeJournalLinkUseCase   *TradeJournalLinkUseCase
	now                       func() time.Time
}

func NewSpotTradeJournalUseCase(
	spotTradeRecordRepository ISpotTradeRecordRepository,
	openingUseCase *SpotTradeOpeningUseCase,
	figuresUseCase *SpotTradeFiguresUseCase,
	tradingSymbolReader ITradingSymbolReader,
	followedStrategyUseCase *FollowedStrategyUseCase,
	ownedTradeTagUseCase *OwnedTradeTagUseCase,
	tradeJournalLinkUseCase *TradeJournalLinkUseCase,
	now func() time.Time,
) *SpotTradeJournalUseCase {
	return &SpotTradeJournalUseCase{
		spotTradeRecordRepository: spotTradeRecordRepository,
		openingUseCase:            openingUseCase,
		figuresUseCase:            figuresUseCase,
		tradingSymbolReader:       tradingSymbolReader,
		followedStrategyUseCase:   followedStrategyUseCase,
		ownedTradeTagUseCase:      ownedTradeTagUseCase,
		tradeJournalLinkUseCase:   tradeJournalLinkUseCase,
		now:                       now,
	}
}

// RecordTrade refuses a second open trade of the same symbol.
func (journalUseCase *SpotTradeJournalUseCase) RecordTrade(
	executionContext context.Context, viewerID uint, writeDto SpotTradeRecordWriteDto,
) (SpotTradeRecordDto, error) {
	recordDomain, openingError := journalUseCase.openingUseCase.Open(executionContext, viewerID, writeDto)
	if openingError != nil {
		return SpotTradeRecordDto{}, openingError
	}

	openedTrade := recordDomain.ToEntity()
	openTrade, hasOpenTrade, openFindError := journalUseCase.spotTradeRecordRepository.FindOpenByOwnerSymbol(
		executionContext, viewerID, openedTrade.Symbol)
	if openFindError != nil {
		return SpotTradeRecordDto{}, openFindError
	}
	if hasOpenTrade {
		return SpotTradeRecordDto{}, SpotTradeOpenHoldingExists(openedTrade.Symbol, openTrade.ID)
	}

	createdRecord, createError := journalUseCase.spotTradeRecordRepository.Create(executionContext, openedTrade)
	if createError != nil {
		return SpotTradeRecordDto{}, createError
	}

	return journalUseCase.figuresUseCase.DetailOf(executionContext, createdRecord), nil
}

func (journalUseCase *SpotTradeJournalUseCase) AddFill(
	executionContext context.Context, viewerID uint, id uint, fillDto SpotTradeFillWriteDto,
) (SpotTradeRecordDto, error) {
	return journalUseCase.changeTrade(executionContext, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.AddFill(fillDto.ToEntity(now), now)
		})
}

// AddFills stores every fill in one save or none of them.
func (journalUseCase *SpotTradeJournalUseCase) AddFills(
	executionContext context.Context, viewerID uint, id uint, fillDtos []SpotTradeFillWriteDto,
) (SpotTradeRecordDto, error) {
	return journalUseCase.changeTrade(executionContext, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, now time.Time) error {
			fills := make([]SpotTradeFill, 0, len(fillDtos))
			for _, fillDto := range fillDtos {
				fills = append(fills, fillDto.ToEntity(now))
			}

			return recordDomain.AddFills(fills, now)
		})
}

func (journalUseCase *SpotTradeJournalUseCase) AmendFill(
	executionContext context.Context, viewerID uint, id uint, fillID uint, fillDto SpotTradeFillWriteDto,
) (SpotTradeRecordDto, error) {
	return journalUseCase.changeTrade(executionContext, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.AmendFill(fillID, fillDto.ToEntity(now), now)
		})
}

func (journalUseCase *SpotTradeJournalUseCase) RemoveFill(
	executionContext context.Context, viewerID uint, id uint, fillID uint,
) (SpotTradeRecordDto, error) {
	return journalUseCase.changeTrade(executionContext, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.RemoveFill(fillID, now)
		})
}

func (journalUseCase *SpotTradeJournalUseCase) AmendPlan(
	executionContext context.Context, viewerID uint, id uint, planDto TradePlanWriteDto,
) (SpotTradeRecordDto, error) {
	return journalUseCase.changeTrade(executionContext, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, _ time.Time) error {
			return recordDomain.AmendPlan(planDto)
		})
}

func (journalUseCase *SpotTradeJournalUseCase) AddNote(
	executionContext context.Context, viewerID uint, id uint, content string,
) (SpotTradeRecordDto, error) {
	return journalUseCase.changeTrade(executionContext, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.AddNote(content, now)
		})
}

func (journalUseCase *SpotTradeJournalUseCase) WriteReview(
	executionContext context.Context, viewerID uint, id uint, reviewDto TradeReviewWriteDto,
) (SpotTradeRecordDto, error) {
	mistakeTags, tagError := journalUseCase.ownedTradeTagUseCase.ListByIDs(executionContext, viewerID, reviewDto.MistakeTagIDs)
	if tagError != nil {
		return SpotTradeRecordDto{}, tagError
	}

	return journalUseCase.changeTrade(executionContext, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.WriteReview(reviewDto, mistakeTags, now)
		})
}

func (journalUseCase *SpotTradeJournalUseCase) AssignSetupTags(
	executionContext context.Context, viewerID uint, id uint, setupTagIDs []uint,
) (SpotTradeRecordDto, error) {
	setupTags, tagError := journalUseCase.ownedTradeTagUseCase.ListByIDs(executionContext, viewerID, setupTagIDs)
	if tagError != nil {
		return SpotTradeRecordDto{}, tagError
	}

	return journalUseCase.changeTrade(executionContext, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, _ time.Time) error {
			return recordDomain.AssignSetupTags(setupTags)
		})
}

func (journalUseCase *SpotTradeJournalUseCase) DeleteTrade(executionContext context.Context, viewerID uint, id uint) error {
	if _, findError := journalUseCase.findOwnedTrade(executionContext, viewerID, id); findError != nil {
		return findError
	}

	return journalUseCase.spotTradeRecordRepository.MarkDeleted(executionContext, id, journalUseCase.now().UTC())
}

func (journalUseCase *SpotTradeJournalUseCase) GetTrade(
	executionContext context.Context, viewerID uint, id uint,
) (SpotTradeRecordDto, error) {
	record, findError := journalUseCase.findOwnedTrade(executionContext, viewerID, id)
	if findError != nil {
		return SpotTradeRecordDto{}, findError
	}

	return journalUseCase.figuresUseCase.DetailOf(executionContext, record), nil
}

// ListTrades works out each trade's money figures but not its excursions, which only the detail needs.
func (journalUseCase *SpotTradeJournalUseCase) ListTrades(
	executionContext context.Context, viewerID uint, queryDto TradeListQueryDto,
) (SpotTradeRecordPageDto, error) {
	filter, queryError := NewTradeListQueryDomain(queryDto, ErrSpotTradeValidation).Filter(journalUseCase.now)
	if queryError != nil {
		return SpotTradeRecordPageDto{}, queryError
	}

	records, totalCount, findError := journalUseCase.spotTradeRecordRepository.ListPageByOwner(
		executionContext, viewerID, filter)
	if findError != nil {
		return SpotTradeRecordPageDto{}, findError
	}

	tradingStrategyIDs := make([]*uint, 0, len(records))
	for _, record := range records {
		tradingStrategyIDs = append(tradingStrategyIDs, record.TradingStrategyID)
	}
	tradingStrategyNames := journalUseCase.followedStrategyUseCase.NamesOf(executionContext, viewerID, tradingStrategyIDs)

	return SpotTradeRecordPageDto{
		Trades:     journalUseCase.figuresUseCase.SummariesOf(executionContext, records, tradingStrategyNames),
		TotalCount: totalCount,
	}, nil
}

// GetStatistics counts trades by when they closed, one group per market.
func (journalUseCase *SpotTradeJournalUseCase) GetStatistics(
	executionContext context.Context, viewerID uint, period string,
) (SpotTradeStatisticsDto, error) {
	periodDomain, periodError := NewTradeStatisticsPeriodDomain(period, ErrSpotTradeValidation)
	if periodError != nil {
		return SpotTradeStatisticsDto{}, periodError
	}

	records, findError := journalUseCase.spotTradeRecordRepository.ListClosedByOwner(
		executionContext, viewerID, periodDomain.Since(journalUseCase.now()))
	if findError != nil {
		return SpotTradeStatisticsDto{}, findError
	}

	return NewSpotTradeStatisticsDomain(periodDomain.Value(), journalUseCase.figuresUseCase.SummariesOf(executionContext, records, tradingstrategy.NewTradingStrategyNamesDomain(nil, false))).
		Statistics(), nil
}

// PlanLiveComparison groups the person's closed spot trades that followed a strategy by symbol, each with the replay to set beside it.
func (journalUseCase *SpotTradeJournalUseCase) PlanLiveComparison(
	executionContext context.Context, viewerID uint, tradingStrategyID uint,
) (SpotTradeComparisonPlanDto, error) {
	records, findError := journalUseCase.spotTradeRecordRepository.ListClosedByOwnerAndTradingStrategy(
		executionContext, viewerID, tradingStrategyID)
	if findError != nil {
		return SpotTradeComparisonPlanDto{}, findError
	}

	return NewSpotTradeLiveComparisonDomain(journalUseCase.figuresUseCase.SummariesOf(executionContext, records, tradingstrategy.NewTradingStrategyNamesDomain(nil, false))).Plan(), nil
}

// PrepareJournalLink reads what a spot bot round's link prefills and records nothing.
func (journalUseCase *SpotTradeJournalUseCase) PrepareJournalLink(
	executionContext context.Context, viewerID uint, journalLinkIdentifier string,
) (SpotTradePrefillDto, error) {
	linkRound, linkError := journalUseCase.tradeJournalLinkUseCase.FindOwnedRound(executionContext, viewerID, journalLinkIdentifier)
	if linkError != nil {
		return SpotTradePrefillDto{}, linkError
	}
	if linkRound.IsContract() {
		return SpotTradePrefillDto{}, fmt.Errorf("%w: 這條連結屬於合約交易日誌", ErrJournalLinkNotFound)
	}

	tradingSymbol, _, symbolError := journalUseCase.tradingSymbolReader.FindBySymbol(executionContext, linkRound.Symbol)
	if symbolError != nil {
		return SpotTradePrefillDto{}, symbolError
	}

	openTrade, hasOpenTrade, openFindError := journalUseCase.spotTradeRecordRepository.FindOpenByOwnerSymbol(
		executionContext, viewerID, linkRound.Symbol)
	if openFindError != nil {
		return SpotTradePrefillDto{}, openFindError
	}

	return NewSpotTradePrefillDomain(linkRound, tradingSymbol.Market).Prefill(openTrade, hasOpenTrade), nil
}

// changeTrade is the one path every edit takes: read as the owner, change through the domain, save, and answer with the fresh detail.
func (journalUseCase *SpotTradeJournalUseCase) changeTrade(
	executionContext context.Context, viewerID uint, id uint,
	change func(recordDomain *SpotTradeRecordDomain, now time.Time) error,
) (SpotTradeRecordDto, error) {
	record, findError := journalUseCase.findOwnedTrade(executionContext, viewerID, id)
	if findError != nil {
		return SpotTradeRecordDto{}, findError
	}

	recordDomain := record.ToDomain()
	if changeError := change(&recordDomain, journalUseCase.now()); changeError != nil {
		return SpotTradeRecordDto{}, changeError
	}

	savedRecord, saveError := journalUseCase.spotTradeRecordRepository.Save(executionContext, recordDomain.ToEntity())
	if saveError != nil {
		return SpotTradeRecordDto{}, saveError
	}

	return journalUseCase.figuresUseCase.DetailOf(executionContext, savedRecord), nil
}

func (journalUseCase *SpotTradeJournalUseCase) findOwnedTrade(
	executionContext context.Context, viewerID uint, id uint,
) (SpotTradeRecord, error) {
	record, findError := journalUseCase.spotTradeRecordRepository.FindByID(executionContext, id)
	if findError != nil {
		return SpotTradeRecord{}, findError
	}
	if record.OwnerID != viewerID {
		return SpotTradeRecord{}, SpotTradeNotFound(id)
	}

	return record, nil
}
