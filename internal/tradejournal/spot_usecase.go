package tradejournal

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

const (
	spotTradeListDefaultLimit = 20
	spotTradeListMaximumLimit = 200
)

// SpotTradeJournalService is the application layer's only entry point for the spot trade journal; every trade answers not found to anyone but its owner.
type SpotTradeJournalService struct {
	spotTradeRecordRepository ISpotTradeRecordRepository
	tradeTagRepository        ITradeTagRepository
	tradingStrategyRepository tradingstrategy.ITradingStrategyRepository
	tradingSymbolReader       ITradingSymbolReader
	kCandleRepository         kcandle.IKCandleRepository
	now                       func() time.Time
}

func NewSpotTradeJournalService(
	spotTradeRecordRepository ISpotTradeRecordRepository,
	tradeTagRepository ITradeTagRepository,
	tradingStrategyRepository tradingstrategy.ITradingStrategyRepository,
	tradingSymbolReader ITradingSymbolReader,
	kCandleRepository kcandle.IKCandleRepository,
	now func() time.Time,
) *SpotTradeJournalService {
	return &SpotTradeJournalService{
		spotTradeRecordRepository: spotTradeRecordRepository,
		tradeTagRepository:        tradeTagRepository,
		tradingStrategyRepository: tradingStrategyRepository,
		tradingSymbolReader:       tradingSymbolReader,
		kCandleRepository:         kCandleRepository,
		now:                       now,
	}
}

// RecordTrade copies the round a journal link named onto the trade; a round that is missing or belongs to the contract journal simply leaves no source.
func (journalService *SpotTradeJournalService) RecordTrade(
	executionContext context.Context, viewerID uint, writeDto SpotTradeRecordWriteDto,
	linkRound *JournalLinkRoundDto,
) (SpotTradeRecordDto, error) {
	spotSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(writeDto.Symbol))
	if symbolError != nil {
		return SpotTradeRecordDto{}, fmt.Errorf("%w: %w", ErrSpotTradeValidation, symbolError)
	}

	tradingSymbol, isRegistered, symbolFindError := journalService.tradingSymbolReader.FindBySymbol(
		executionContext, spotSymbol.Value())
	if symbolFindError != nil {
		return SpotTradeRecordDto{}, symbolFindError
	}
	if !isRegistered {
		return SpotTradeRecordDto{}, fmt.Errorf(
			"%w: 找不到這個現貨標的 %s", ErrSpotTradeValidation, spotSymbol.Value())
	}

	if writeDto.TradingStrategyID != nil {
		// Reading only the viewer's strategies answers not found for a missing or foreign one in the same call.
		tradingStrategies, strategyFindError := journalService.tradingStrategyRepository.FindSummariesByOwnerAndIDs(
			executionContext, viewerID, []uint{*writeDto.TradingStrategyID})
		if strategyFindError != nil {
			return SpotTradeRecordDto{}, strategyFindError
		}
		if len(tradingStrategies) == 0 {
			return SpotTradeRecordDto{}, tradingstrategy.TradingStrategyNotFound(*writeDto.TradingStrategyID)
		}
		marketDataKind, _ := market.NewMarketDataKindDomain(tradingStrategies[0].MarketDataKind)
		if marketDataKind.IsContract() {
			return SpotTradeRecordDto{}, fmt.Errorf("%w: 只能指名 K 線（現貨）交易策略", ErrSpotTradeValidation)
		}
	}

	setupTags, tagError := journalService.ownedTags(executionContext, viewerID, writeDto.SetupTagIDs)
	if tagError != nil {
		return SpotTradeRecordDto{}, tagError
	}

	now := journalService.now()
	recordDomain, validationError := NewOpeningSpotTradeRecordDomain(
		viewerID, spotSymbol.Value(), tradingSymbol.Market, writeDto,
		journalService.fillOf(writeDto.FirstBuyFill, now), setupTags, now)
	if validationError != nil {
		return SpotTradeRecordDto{}, validationError
	}

	// The further fills are checked in memory before anything is stored, so a rejected one leaves no trade behind.
	if len(writeDto.AdditionalFills) > 0 {
		additionalFills := make([]SpotTradeFill, 0, len(writeDto.AdditionalFills))
		for _, fillDto := range writeDto.AdditionalFills {
			additionalFills = append(additionalFills, journalService.fillOf(fillDto, now))
		}
		if fillsError := recordDomain.AddFills(additionalFills, now); fillsError != nil {
			return SpotTradeRecordDto{}, fillsError
		}
	}

	if linkRound != nil && journalService.belongsToSpotJournal(*linkRound) {
		recordDomain.WithSource(*linkRound)
	}

	openTrade, hasOpenTrade, openFindError := journalService.spotTradeRecordRepository.FindOpenByOwnerSymbol(
		executionContext, viewerID, spotSymbol.Value())
	if openFindError != nil {
		return SpotTradeRecordDto{}, openFindError
	}
	if hasOpenTrade {
		return SpotTradeRecordDto{}, SpotTradeOpenHoldingExists(spotSymbol.Value(), openTrade.ID)
	}

	createdRecord, createError := journalService.spotTradeRecordRepository.Create(
		executionContext, recordDomain.ToEntity())
	if createError != nil {
		return SpotTradeRecordDto{}, createError
	}

	return journalService.detailOf(executionContext, createdRecord), nil
}

func (journalService *SpotTradeJournalService) AddFill(
	executionContext context.Context, viewerID uint, id uint, fillDto SpotTradeFillWriteDto,
) (SpotTradeRecordDto, error) {
	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.AddFill(journalService.fillOf(fillDto, now), now)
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
				fills = append(fills, journalService.fillOf(fillDto, now))
			}

			return recordDomain.AddFills(fills, now)
		})
}

func (journalService *SpotTradeJournalService) AmendFill(
	executionContext context.Context, viewerID uint, id uint, fillID uint, fillDto SpotTradeFillWriteDto,
) (SpotTradeRecordDto, error) {
	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.AmendFill(fillID, journalService.fillOf(fillDto, now), now)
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
	executionContext context.Context, viewerID uint, id uint, planDto SpotTradePlanWriteDto,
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
	executionContext context.Context, viewerID uint, id uint, reviewDto SpotTradeReviewWriteDto,
) (SpotTradeRecordDto, error) {
	mistakeTags, tagError := journalService.ownedTags(executionContext, viewerID, reviewDto.MistakeTagIDs)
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
	setupTags, tagError := journalService.ownedTags(executionContext, viewerID, setupTagIDs)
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

	return journalService.detailOf(executionContext, record), nil
}

// ListTrades works out each trade's money figures but not its excursions, which only the detail needs.
func (journalService *SpotTradeJournalService) ListTrades(
	executionContext context.Context, viewerID uint, queryDto SpotTradeListQueryDto,
) (SpotTradeRecordPageDto, error) {
	filter := TradeListFilterVo{Status: queryDto.Status, Limit: queryDto.Limit}

	switch SpotTradeStatusVo(queryDto.Status) {
	case "", SpotTradeStatusOpen, SpotTradeStatusClosed, SpotTradeStatusReviewed:
	default:
		return SpotTradeRecordPageDto{}, fmt.Errorf("%w: 狀態只有 open、closed 與 reviewed", ErrSpotTradeValidation)
	}

	switch market.MarketVo(queryDto.Market) {
	case "", market.MarketCrypto, market.MarketTaiwanStock:
		filter.Market = queryDto.Market
	default:
		return SpotTradeRecordPageDto{}, fmt.Errorf("%w: 市場只有 crypto 與 taiwanStock", ErrSpotTradeValidation)
	}

	if strings.TrimSpace(queryDto.Symbol) != "" {
		spotSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(queryDto.Symbol))
		if symbolError != nil {
			return SpotTradeRecordPageDto{}, fmt.Errorf("%w: %w", ErrSpotTradeValidation, symbolError)
		}
		filter.Symbol = spotSymbol.Value()
	}

	if queryDto.Period != "" {
		periodDomain, periodError := NewTradeStatisticsPeriodDomain(queryDto.Period, ErrSpotTradeValidation)
		if periodError != nil {
			return SpotTradeRecordPageDto{}, periodError
		}
		filter.OpenedSince = periodDomain.Since(journalService.now())
	}

	if filter.Limit <= 0 {
		filter.Limit = spotTradeListDefaultLimit
	}
	filter.Limit = min(filter.Limit, spotTradeListMaximumLimit)

	records, totalCount, findError := journalService.spotTradeRecordRepository.FindPageByOwner(
		executionContext, viewerID, filter)
	if findError != nil {
		return SpotTradeRecordPageDto{}, findError
	}

	followedStrategyIDs := []uint{}
	for _, record := range records {
		if record.TradingStrategyID != nil && !slices.Contains(followedStrategyIDs, *record.TradingStrategyID) {
			followedStrategyIDs = append(followedStrategyIDs, *record.TradingStrategyID)
		}
	}

	// A page following no strategy has no names to read; unreadable names mark nothing deleted, so no trade is wrongly shown as orphaned.
	tradingStrategyNames := tradingstrategy.NewTradingStrategyNamesDomain(nil, true)
	if len(followedStrategyIDs) > 0 {
		tradingStrategies, strategiesFindError := journalService.tradingStrategyRepository.FindSummariesByOwnerAndIDs(
			executionContext, viewerID, followedStrategyIDs)
		tradingStrategyNames = tradingstrategy.NewTradingStrategyNamesDomain(tradingStrategies, strategiesFindError == nil)
	}

	return SpotTradeRecordPageDto{
		Trades:     journalService.summariesOf(executionContext, records, tradingStrategyNames),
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

	return NewSpotTradeStatisticsDomain(periodDomain.Value(), journalService.summariesOf(executionContext, records, tradingstrategy.NewTradingStrategyNamesDomain(nil, false))).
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

	return NewSpotTradeLiveComparisonDomain(journalService.summariesOf(executionContext, records, tradingstrategy.NewTradingStrategyNamesDomain(nil, false))).Plan(), nil
}

// ComposeLiveComparison lines each group up with how its replay went.
func (journalService *SpotTradeJournalService) ComposeLiveComparison(
	groups []SpotTradeComparisonGroupDto, attempts []SpotTradeBacktestAttemptDto,
) []SpotTradeLiveComparisonRowDto {
	return NewSpotTradeLiveComparisonDomain(nil).Compose(groups, attempts)
}

// ComposeLiveComparisonForDeletedTradingStrategy keeps the live figures of a strategy that no longer exists.
func (journalService *SpotTradeJournalService) ComposeLiveComparisonForDeletedTradingStrategy(
	groups []SpotTradeComparisonGroupDto,
) []SpotTradeLiveComparisonRowDto {
	return NewSpotTradeLiveComparisonDomain(nil).ComposeForDeletedTradingStrategy(groups)
}

// PrepareJournalLink reads what a spot bot round's link prefills and records nothing.
func (journalService *SpotTradeJournalService) PrepareJournalLink(
	executionContext context.Context, viewerID uint, linkRound JournalLinkRoundDto,
) (SpotTradePrefillDto, error) {
	if !journalService.belongsToSpotJournal(linkRound) {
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

func (journalService *SpotTradeJournalService) belongsToSpotJournal(linkRound JournalLinkRoundDto) bool {
	marketDataKind, _ := market.NewMarketDataKindDomain(linkRound.MarketDataKind)

	return !marketDataKind.IsContract()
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

	recordDomain := NewSpotTradeRecordDomain(record)
	if changeError := change(&recordDomain, journalService.now()); changeError != nil {
		return SpotTradeRecordDto{}, changeError
	}

	savedRecord, saveError := journalService.spotTradeRecordRepository.Save(executionContext, recordDomain.ToEntity())
	if saveError != nil {
		return SpotTradeRecordDto{}, saveError
	}

	return journalService.detailOf(executionContext, savedRecord), nil
}

// fillOf turns what the person wrote into a buy or sell: a blank time is now and a blank fee is zero, since spot keeps no fee rates.
func (journalService *SpotTradeJournalService) fillOf(fillDto SpotTradeFillWriteDto, now time.Time) SpotTradeFill {
	filledAt := now
	if fillDto.FilledAt != nil {
		filledAt = *fillDto.FilledAt
	}

	return SpotTradeFill{
		Kind:     strings.TrimSpace(fillDto.Kind),
		FilledAt: filledAt.UTC(),
		Price:    fillDto.Price,
		Quantity: fillDto.Quantity,
		Fee:      fillDto.Fee.Decimal,
	}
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

// ownedTags answers not found for any tag that is missing or somebody else's; tags are shared by both journals.
func (journalService *SpotTradeJournalService) ownedTags(
	executionContext context.Context, viewerID uint, tagIDs []uint,
) ([]TradeTag, error) {
	foundTags, findError := journalService.tradeTagRepository.FindByIDs(executionContext, tagIDs)
	if findError != nil {
		return nil, findError
	}

	return NewTradeTagSelectionDomain(foundTags, viewerID).Select(tagIDs)
}

// detailOf reads everything one trade's outcome can use; a failed read only leaves its own figure unavailable.
func (journalService *SpotTradeJournalService) detailOf(
	executionContext context.Context, record SpotTradeRecord,
) SpotTradeRecordDto {
	recordDomain := NewSpotTradeRecordDomain(record)
	facts := journalService.latestPricesOf(executionContext, []SpotTradeRecord{record})[record.Symbol]

	extremes, extremesError := journalService.kCandleRepository.FindPriceExtremesInRange(
		executionContext, record.Symbol, recordDomain.Ledger().FirstEntryAt().Truncate(time.Minute),
		journalService.holdingEndOf(record))
	facts.ExtremesRequested = true
	if extremesError == nil {
		facts.PriceExtremes = extremes
	}

	recordDto := journalService.withLedgerFigures(record.ToDto(), recordDomain)
	recordDto.Outcome = NewSpotTradeOutcomeDomain(recordDomain, facts).Outcome()

	if record.TradingStrategyID != nil {
		followedStrategies, findError := journalService.tradingStrategyRepository.FindSummariesByOwnerAndIDs(
			executionContext, record.OwnerID, []uint{*record.TradingStrategyID})
		recordDto.TradingStrategyName, recordDto.TradingStrategyDeleted = tradingstrategy.NewTradingStrategyNamesDomain(
			followedStrategies, findError == nil,
		).Describe(record.TradingStrategyID)
	}

	return recordDto
}

func (journalService *SpotTradeJournalService) summariesOf(
	executionContext context.Context, records []SpotTradeRecord, tradingStrategyNames tradingstrategy.TradingStrategyNamesDomain,
) []SpotTradeRecordDto {
	latestPrices := journalService.latestPricesOf(executionContext, records)

	summaries := make([]SpotTradeRecordDto, 0, len(records))
	for _, record := range records {
		recordDomain := NewSpotTradeRecordDomain(record)
		recordDto := journalService.withLedgerFigures(record.ToDto(), recordDomain)
		recordDto.Outcome = NewSpotTradeOutcomeDomain(recordDomain, latestPrices[record.Symbol]).Outcome()

		recordDto.TradingStrategyName, recordDto.TradingStrategyDeleted = tradingStrategyNames.Describe(record.TradingStrategyID)

		summaries = append(summaries, recordDto)
	}

	return summaries
}

func (journalService *SpotTradeJournalService) withLedgerFigures(
	recordDto SpotTradeRecordDto, recordDomain SpotTradeRecordDomain,
) SpotTradeRecordDto {
	ledger := recordDomain.Ledger()
	recordDto.Currency = recordDomain.MarketDomain().Currency()
	recordDto.AverageBuyPrice = ledger.AverageEntryPrice()
	recordDto.BoughtQuantity = ledger.EnteredQuantity()
	recordDto.Holding = ledger.Position()
	if averageSellPrice, hasSold := ledger.AverageExitPrice(); hasSold {
		recordDto.AverageSellPrice.Decimal = averageSellPrice
		recordDto.AverageSellPrice.Valid = true
	}

	return recordDto
}

// latestPricesOf reads every held symbol's latest price in one call; a failed read leaves each held symbol without one, never at zero.
func (journalService *SpotTradeJournalService) latestPricesOf(
	executionContext context.Context, records []SpotTradeRecord,
) map[string]SpotTradeMarketFactsVo {
	factsBySymbol := map[string]SpotTradeMarketFactsVo{}
	heldSymbols := []string{}
	for _, record := range records {
		if _, isHeld := factsBySymbol[record.Symbol]; isHeld || record.Status != string(SpotTradeStatusOpen) {
			continue
		}
		factsBySymbol[record.Symbol] = SpotTradeMarketFactsVo{}
		heldSymbols = append(heldSymbols, record.Symbol)
	}
	if len(heldSymbols) == 0 {
		return factsBySymbol
	}

	latestCandles, latestError := journalService.kCandleRepository.FindLatestBySymbols(executionContext, heldSymbols)
	if latestError != nil {
		return factsBySymbol
	}
	for _, latestCandle := range latestCandles {
		factsBySymbol[latestCandle.Symbol] = SpotTradeMarketFactsVo{LatestPrice: latestCandle.Close, HasLatestPrice: true}
	}

	return factsBySymbol
}

// holdingEndOf is when the trade closed, or now while it is still held.
func (journalService *SpotTradeJournalService) holdingEndOf(record SpotTradeRecord) time.Time {
	if record.ClosedAt != nil {
		return record.ClosedAt.UTC()
	}

	return journalService.now().UTC()
}

type SpotTradeJournalApplication struct {
	spotTradeJournalService *SpotTradeJournalService
	tradeJournalLinkService *TradeJournalLinkService
}

func NewSpotTradeJournalApplication(
	spotTradeJournalService *SpotTradeJournalService,
	tradeJournalLinkService *TradeJournalLinkService,
) *SpotTradeJournalApplication {
	return &SpotTradeJournalApplication{
		spotTradeJournalService: spotTradeJournalService,
		tradeJournalLinkService: tradeJournalLinkService,
	}
}

// RecordTrade still records a trade whose link round was forgotten since the page opened, only without its source.
func (journalApplication *SpotTradeJournalApplication) RecordTrade(
	executionContext context.Context, viewerID uint, writeDto SpotTradeRecordWriteDto,
) (SpotTradeRecordDto, error) {
	linkRound := journalApplication.tradeJournalLinkService.FindOwnedRoundIfRemembered(
		executionContext, viewerID, writeDto.JournalLinkIdentifier)

	return journalApplication.spotTradeJournalService.RecordTrade(executionContext, viewerID, writeDto, linkRound)
}

func (journalApplication *SpotTradeJournalApplication) AddFill(
	executionContext context.Context, viewerID uint, id uint, fillDto SpotTradeFillWriteDto,
) (SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.AddFill(executionContext, viewerID, id, fillDto)
}

func (journalApplication *SpotTradeJournalApplication) AddFills(
	executionContext context.Context, viewerID uint, id uint, fillDtos []SpotTradeFillWriteDto,
) (SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.AddFills(executionContext, viewerID, id, fillDtos)
}

func (journalApplication *SpotTradeJournalApplication) AmendFill(
	executionContext context.Context, viewerID uint, id uint, fillID uint, fillDto SpotTradeFillWriteDto,
) (SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.AmendFill(executionContext, viewerID, id, fillID, fillDto)
}

func (journalApplication *SpotTradeJournalApplication) RemoveFill(
	executionContext context.Context, viewerID uint, id uint, fillID uint,
) (SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.RemoveFill(executionContext, viewerID, id, fillID)
}

func (journalApplication *SpotTradeJournalApplication) AmendPlan(
	executionContext context.Context, viewerID uint, id uint, planDto SpotTradePlanWriteDto,
) (SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.AmendPlan(executionContext, viewerID, id, planDto)
}

func (journalApplication *SpotTradeJournalApplication) AddNote(
	executionContext context.Context, viewerID uint, id uint, content string,
) (SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.AddNote(executionContext, viewerID, id, content)
}

func (journalApplication *SpotTradeJournalApplication) WriteReview(
	executionContext context.Context, viewerID uint, id uint, reviewDto SpotTradeReviewWriteDto,
) (SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.WriteReview(executionContext, viewerID, id, reviewDto)
}

func (journalApplication *SpotTradeJournalApplication) AssignSetupTags(
	executionContext context.Context, viewerID uint, id uint, setupTagIDs []uint,
) (SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.AssignSetupTags(executionContext, viewerID, id, setupTagIDs)
}

func (journalApplication *SpotTradeJournalApplication) DeleteTrade(
	executionContext context.Context, viewerID uint, id uint,
) error {
	return journalApplication.spotTradeJournalService.DeleteTrade(executionContext, viewerID, id)
}

func (journalApplication *SpotTradeJournalApplication) GetTrade(
	executionContext context.Context, viewerID uint, id uint,
) (SpotTradeRecordDto, error) {
	return journalApplication.spotTradeJournalService.GetTrade(executionContext, viewerID, id)
}

func (journalApplication *SpotTradeJournalApplication) ListTrades(
	executionContext context.Context, viewerID uint, queryDto SpotTradeListQueryDto,
) (SpotTradeRecordPageDto, error) {
	return journalApplication.spotTradeJournalService.ListTrades(executionContext, viewerID, queryDto)
}

func (journalApplication *SpotTradeJournalApplication) GetStatistics(
	executionContext context.Context, viewerID uint, period string,
) (SpotTradeStatisticsDto, error) {
	return journalApplication.spotTradeJournalService.GetStatistics(executionContext, viewerID, period)
}

func (journalApplication *SpotTradeJournalApplication) PrepareJournalLink(
	executionContext context.Context, viewerID uint, journalLinkIdentifier string,
) (SpotTradePrefillDto, error) {
	linkRound, linkError := journalApplication.tradeJournalLinkService.FindOwnedRound(
		executionContext, viewerID, journalLinkIdentifier)
	if linkError != nil {
		return SpotTradePrefillDto{}, linkError
	}

	return journalApplication.spotTradeJournalService.PrepareJournalLink(executionContext, viewerID, linkRound)
}
