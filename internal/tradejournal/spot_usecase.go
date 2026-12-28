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
func (u *SpotTradeJournalUseCase) RecordTrade(
	ctx context.Context, viewerID uint, writeDto SpotTradeRecordWriteDto,
) (SpotTradeRecordDto, error) {
	recordDomain, openingError := u.openingUseCase.Open(ctx, viewerID, writeDto)
	if openingError != nil {
		return SpotTradeRecordDto{}, openingError
	}

	openedTrade := recordDomain.ToEntity()
	openTrade, hasOpenTrade, openFindError := u.spotTradeRecordRepository.FindOpenByOwnerSymbol(
		ctx, viewerID, openedTrade.Symbol)
	if openFindError != nil {
		return SpotTradeRecordDto{}, openFindError
	}
	if hasOpenTrade {
		return SpotTradeRecordDto{}, SpotTradeOpenHoldingExists(openedTrade.Symbol, openTrade.ID)
	}

	createdRecord, createError := u.spotTradeRecordRepository.Create(ctx, openedTrade)
	if createError != nil {
		return SpotTradeRecordDto{}, createError
	}

	return u.figuresUseCase.DetailOf(ctx, createdRecord), nil
}

func (u *SpotTradeJournalUseCase) AddFill(
	ctx context.Context, viewerID uint, id uint, fillDto SpotTradeFillWriteDto,
) (SpotTradeRecordDto, error) {
	return u.changeTrade(ctx, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.AddFill(fillDto.ToEntity(now), now)
		})
}

// AddFills stores every fill in one save or none of them.
func (u *SpotTradeJournalUseCase) AddFills(
	ctx context.Context, viewerID uint, id uint, fillDtos []SpotTradeFillWriteDto,
) (SpotTradeRecordDto, error) {
	return u.changeTrade(ctx, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, now time.Time) error {
			fills := make([]SpotTradeFill, 0, len(fillDtos))
			for _, fillDto := range fillDtos {
				fills = append(fills, fillDto.ToEntity(now))
			}

			return recordDomain.AddFills(fills, now)
		})
}

func (u *SpotTradeJournalUseCase) AmendFill(
	ctx context.Context, viewerID uint, id uint, fillID uint, fillDto SpotTradeFillWriteDto,
) (SpotTradeRecordDto, error) {
	return u.changeTrade(ctx, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.AmendFill(fillID, fillDto.ToEntity(now), now)
		})
}

func (u *SpotTradeJournalUseCase) RemoveFill(
	ctx context.Context, viewerID uint, id uint, fillID uint,
) (SpotTradeRecordDto, error) {
	return u.changeTrade(ctx, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.RemoveFill(fillID, now)
		})
}

func (u *SpotTradeJournalUseCase) AmendPlan(
	ctx context.Context, viewerID uint, id uint, planDto TradePlanWriteDto,
) (SpotTradeRecordDto, error) {
	return u.changeTrade(ctx, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, _ time.Time) error {
			return recordDomain.AmendPlan(planDto)
		})
}

func (u *SpotTradeJournalUseCase) AddNote(
	ctx context.Context, viewerID uint, id uint, content string,
) (SpotTradeRecordDto, error) {
	return u.changeTrade(ctx, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.AddNote(content, now)
		})
}

func (u *SpotTradeJournalUseCase) WriteReview(
	ctx context.Context, viewerID uint, id uint, reviewDto TradeReviewWriteDto,
) (SpotTradeRecordDto, error) {
	mistakeTags, tagError := u.ownedTradeTagUseCase.ListByIDs(ctx, viewerID, reviewDto.MistakeTagIDs)
	if tagError != nil {
		return SpotTradeRecordDto{}, tagError
	}

	return u.changeTrade(ctx, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.WriteReview(reviewDto, mistakeTags, now)
		})
}

func (u *SpotTradeJournalUseCase) AssignSetupTags(
	ctx context.Context, viewerID uint, id uint, setupTagIDs []uint,
) (SpotTradeRecordDto, error) {
	setupTags, tagError := u.ownedTradeTagUseCase.ListByIDs(ctx, viewerID, setupTagIDs)
	if tagError != nil {
		return SpotTradeRecordDto{}, tagError
	}

	return u.changeTrade(ctx, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, _ time.Time) error {
			return recordDomain.AssignSetupTags(setupTags)
		})
}

func (u *SpotTradeJournalUseCase) DeleteTrade(ctx context.Context, viewerID uint, id uint) error {
	if _, findError := u.findOwnedTrade(ctx, viewerID, id); findError != nil {
		return findError
	}

	return u.spotTradeRecordRepository.MarkDeleted(ctx, id, u.now().UTC())
}

func (u *SpotTradeJournalUseCase) GetTrade(
	ctx context.Context, viewerID uint, id uint,
) (SpotTradeRecordDto, error) {
	record, findError := u.findOwnedTrade(ctx, viewerID, id)
	if findError != nil {
		return SpotTradeRecordDto{}, findError
	}

	return u.figuresUseCase.DetailOf(ctx, record), nil
}

// ListTrades works out each trade's money figures but not its excursions, which only the detail needs.
func (u *SpotTradeJournalUseCase) ListTrades(
	ctx context.Context, viewerID uint, queryDto TradeListQueryDto,
) (SpotTradeRecordPageDto, error) {
	filter, queryError := NewTradeListQueryDomain(queryDto, ErrSpotTradeValidation).Filter(u.now)
	if queryError != nil {
		return SpotTradeRecordPageDto{}, queryError
	}

	records, totalCount, findError := u.spotTradeRecordRepository.ListPageByOwner(
		ctx, viewerID, filter)
	if findError != nil {
		return SpotTradeRecordPageDto{}, findError
	}

	tradingStrategyIDs := make([]*uint, 0, len(records))
	for _, record := range records {
		tradingStrategyIDs = append(tradingStrategyIDs, record.TradingStrategyID)
	}
	tradingStrategyNames := u.followedStrategyUseCase.NamesOf(ctx, viewerID, tradingStrategyIDs)

	return SpotTradeRecordPageDto{
		Trades:     u.figuresUseCase.SummariesOf(ctx, records, tradingStrategyNames),
		TotalCount: totalCount,
	}, nil
}

// GetStatistics counts trades by when they closed, one group per market.
func (u *SpotTradeJournalUseCase) GetStatistics(
	ctx context.Context, viewerID uint, period string,
) (SpotTradeStatisticsDto, error) {
	periodDomain, periodError := NewTradeStatisticsPeriodDomain(period, ErrSpotTradeValidation)
	if periodError != nil {
		return SpotTradeStatisticsDto{}, periodError
	}

	records, findError := u.spotTradeRecordRepository.ListClosedByOwner(
		ctx, viewerID, periodDomain.Since(u.now()))
	if findError != nil {
		return SpotTradeStatisticsDto{}, findError
	}

	return NewSpotTradeStatisticsDomain(periodDomain.Value(), u.figuresUseCase.SummariesOf(ctx, records, tradingstrategy.NewTradingStrategyNamesDomain(nil, false))).
		Statistics(), nil
}

// PlanLiveComparison groups the person's closed spot trades that followed a strategy by symbol, each with the replay to set beside it.
func (u *SpotTradeJournalUseCase) PlanLiveComparison(
	ctx context.Context, viewerID uint, tradingStrategyID uint,
) (SpotTradeComparisonPlanDto, error) {
	records, findError := u.spotTradeRecordRepository.ListClosedByOwnerAndTradingStrategy(
		ctx, viewerID, tradingStrategyID)
	if findError != nil {
		return SpotTradeComparisonPlanDto{}, findError
	}

	return NewSpotTradeLiveComparisonDomain(u.figuresUseCase.SummariesOf(ctx, records, tradingstrategy.NewTradingStrategyNamesDomain(nil, false))).Plan(), nil
}

// PrepareJournalLink reads what a spot bot round's link prefills and records nothing.
func (u *SpotTradeJournalUseCase) PrepareJournalLink(
	ctx context.Context, viewerID uint, journalLinkIdentifier string,
) (SpotTradePrefillDto, error) {
	linkRound, linkError := u.tradeJournalLinkUseCase.GetOwnedRound(ctx, viewerID, journalLinkIdentifier)
	if linkError != nil {
		return SpotTradePrefillDto{}, linkError
	}
	if linkRound.IsContract() {
		return SpotTradePrefillDto{}, fmt.Errorf("%w: 這條連結屬於合約交易日誌", ErrJournalLinkNotFound)
	}

	tradingSymbol, _, symbolError := u.tradingSymbolReader.FindBySymbol(ctx, linkRound.Symbol)
	if symbolError != nil {
		return SpotTradePrefillDto{}, symbolError
	}

	openTrade, hasOpenTrade, openFindError := u.spotTradeRecordRepository.FindOpenByOwnerSymbol(
		ctx, viewerID, linkRound.Symbol)
	if openFindError != nil {
		return SpotTradePrefillDto{}, openFindError
	}

	return NewSpotTradePrefillDomain(linkRound, tradingSymbol.Market).Prefill(openTrade, hasOpenTrade), nil
}

// changeTrade is the one path every edit takes: read as the owner, change through the domain, save, and answer with the fresh detail.
func (u *SpotTradeJournalUseCase) changeTrade(
	ctx context.Context, viewerID uint, id uint,
	change func(recordDomain *SpotTradeRecordDomain, now time.Time) error,
) (SpotTradeRecordDto, error) {
	record, findError := u.findOwnedTrade(ctx, viewerID, id)
	if findError != nil {
		return SpotTradeRecordDto{}, findError
	}

	recordDomain := record.ToDomain()
	if changeError := change(&recordDomain, u.now()); changeError != nil {
		return SpotTradeRecordDto{}, changeError
	}

	savedRecord, saveError := u.spotTradeRecordRepository.Save(ctx, recordDomain.ToEntity())
	if saveError != nil {
		return SpotTradeRecordDto{}, saveError
	}

	return u.figuresUseCase.DetailOf(ctx, savedRecord), nil
}

func (u *SpotTradeJournalUseCase) findOwnedTrade(
	ctx context.Context, viewerID uint, id uint,
) (SpotTradeRecord, error) {
	record, findError := u.spotTradeRecordRepository.FindByID(ctx, id)
	if findError != nil {
		return SpotTradeRecord{}, findError
	}
	if record.OwnerID != viewerID {
		return SpotTradeRecord{}, SpotTradeNotFound(id)
	}

	return record, nil
}
