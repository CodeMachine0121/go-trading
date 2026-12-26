package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

const (
	spotTradeListDefaultLimit = 20
	spotTradeListMaximumLimit = 200
)

// SpotTradeJournalService is the application layer's only entry point for the spot trade journal; every trade answers not found to anyone but its owner.
type SpotTradeJournalService struct {
	spotTradeRecordRepository domaininterface.ISpotTradeRecordRepository
	tradeTagRepository        domaininterface.ITradeTagRepository
	tradingStrategyRepository tradingstrategy.ITradingStrategyRepository
	tradingSymbolReader       tradejournal.ITradingSymbolReader
	kCandleRepository         kcandle.IKCandleRepository
	now                       func() time.Time
}

func NewSpotTradeJournalService(
	spotTradeRecordRepository domaininterface.ISpotTradeRecordRepository,
	tradeTagRepository domaininterface.ITradeTagRepository,
	tradingStrategyRepository tradingstrategy.ITradingStrategyRepository,
	tradingSymbolReader tradejournal.ITradingSymbolReader,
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
	executionContext context.Context, viewerID uint, writeDto tradejournal.SpotTradeRecordWriteDto,
	linkRound *tradejournal.JournalLinkRoundDto,
) (tradejournal.SpotTradeRecordDto, error) {
	spotSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(writeDto.Symbol))
	if symbolError != nil {
		return tradejournal.SpotTradeRecordDto{}, fmt.Errorf("%w: %w", tradejournal.ErrSpotTradeValidation, symbolError)
	}

	tradingSymbol, isRegistered, symbolFindError := journalService.tradingSymbolReader.FindBySymbol(
		executionContext, spotSymbol.Value())
	if symbolFindError != nil {
		return tradejournal.SpotTradeRecordDto{}, symbolFindError
	}
	if !isRegistered {
		return tradejournal.SpotTradeRecordDto{}, fmt.Errorf(
			"%w: 找不到這個現貨標的 %s", tradejournal.ErrSpotTradeValidation, spotSymbol.Value())
	}

	if writeDto.TradingStrategyID != nil {
		// Reading only the viewer's strategies answers not found for a missing or foreign one in the same call.
		tradingStrategies, strategyFindError := journalService.tradingStrategyRepository.FindSummariesByOwnerAndIDs(
			executionContext, viewerID, []uint{*writeDto.TradingStrategyID})
		if strategyFindError != nil {
			return tradejournal.SpotTradeRecordDto{}, strategyFindError
		}
		if len(tradingStrategies) == 0 {
			return tradejournal.SpotTradeRecordDto{}, tradingstrategy.TradingStrategyNotFound(*writeDto.TradingStrategyID)
		}
		marketDataKind, _ := market.NewMarketDataKindDomain(tradingStrategies[0].MarketDataKind)
		if marketDataKind.IsContract() {
			return tradejournal.SpotTradeRecordDto{}, fmt.Errorf("%w: 只能指名 K 線（現貨）交易策略", tradejournal.ErrSpotTradeValidation)
		}
	}

	setupTags, tagError := journalService.ownedTags(executionContext, viewerID, writeDto.SetupTagIDs)
	if tagError != nil {
		return tradejournal.SpotTradeRecordDto{}, tagError
	}

	now := journalService.now()
	recordDomain, validationError := tradejournal.NewOpeningSpotTradeRecordDomain(
		viewerID, spotSymbol.Value(), tradingSymbol.Market, writeDto,
		journalService.fillOf(writeDto.FirstBuyFill, now), setupTags, now)
	if validationError != nil {
		return tradejournal.SpotTradeRecordDto{}, validationError
	}

	// The further fills are checked in memory before anything is stored, so a rejected one leaves no trade behind.
	if len(writeDto.AdditionalFills) > 0 {
		additionalFills := make([]tradejournal.SpotTradeFill, 0, len(writeDto.AdditionalFills))
		for _, fillDto := range writeDto.AdditionalFills {
			additionalFills = append(additionalFills, journalService.fillOf(fillDto, now))
		}
		if fillsError := recordDomain.AddFills(additionalFills, now); fillsError != nil {
			return tradejournal.SpotTradeRecordDto{}, fillsError
		}
	}

	if linkRound != nil && journalService.belongsToSpotJournal(*linkRound) {
		recordDomain.WithSource(*linkRound)
	}

	openTrade, hasOpenTrade, openFindError := journalService.spotTradeRecordRepository.FindOpenByOwnerSymbol(
		executionContext, viewerID, spotSymbol.Value())
	if openFindError != nil {
		return tradejournal.SpotTradeRecordDto{}, openFindError
	}
	if hasOpenTrade {
		return tradejournal.SpotTradeRecordDto{}, tradejournal.SpotTradeOpenHoldingExists(spotSymbol.Value(), openTrade.ID)
	}

	createdRecord, createError := journalService.spotTradeRecordRepository.Create(
		executionContext, recordDomain.ToEntity())
	if createError != nil {
		return tradejournal.SpotTradeRecordDto{}, createError
	}

	return journalService.detailOf(executionContext, createdRecord), nil
}

func (journalService *SpotTradeJournalService) AddFill(
	executionContext context.Context, viewerID uint, id uint, fillDto tradejournal.SpotTradeFillWriteDto,
) (tradejournal.SpotTradeRecordDto, error) {
	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *tradejournal.SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.AddFill(journalService.fillOf(fillDto, now), now)
		})
}

// AddFills stores every fill in one save or none of them.
func (journalService *SpotTradeJournalService) AddFills(
	executionContext context.Context, viewerID uint, id uint, fillDtos []tradejournal.SpotTradeFillWriteDto,
) (tradejournal.SpotTradeRecordDto, error) {
	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *tradejournal.SpotTradeRecordDomain, now time.Time) error {
			fills := make([]tradejournal.SpotTradeFill, 0, len(fillDtos))
			for _, fillDto := range fillDtos {
				fills = append(fills, journalService.fillOf(fillDto, now))
			}

			return recordDomain.AddFills(fills, now)
		})
}

func (journalService *SpotTradeJournalService) AmendFill(
	executionContext context.Context, viewerID uint, id uint, fillID uint, fillDto tradejournal.SpotTradeFillWriteDto,
) (tradejournal.SpotTradeRecordDto, error) {
	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *tradejournal.SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.AmendFill(fillID, journalService.fillOf(fillDto, now), now)
		})
}

func (journalService *SpotTradeJournalService) RemoveFill(
	executionContext context.Context, viewerID uint, id uint, fillID uint,
) (tradejournal.SpotTradeRecordDto, error) {
	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *tradejournal.SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.RemoveFill(fillID, now)
		})
}

func (journalService *SpotTradeJournalService) AmendPlan(
	executionContext context.Context, viewerID uint, id uint, planDto tradejournal.SpotTradePlanWriteDto,
) (tradejournal.SpotTradeRecordDto, error) {
	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *tradejournal.SpotTradeRecordDomain, _ time.Time) error {
			return recordDomain.AmendPlan(planDto)
		})
}

func (journalService *SpotTradeJournalService) AddNote(
	executionContext context.Context, viewerID uint, id uint, content string,
) (tradejournal.SpotTradeRecordDto, error) {
	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *tradejournal.SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.AddNote(content, now)
		})
}

func (journalService *SpotTradeJournalService) WriteReview(
	executionContext context.Context, viewerID uint, id uint, reviewDto tradejournal.SpotTradeReviewWriteDto,
) (tradejournal.SpotTradeRecordDto, error) {
	mistakeTags, tagError := journalService.ownedTags(executionContext, viewerID, reviewDto.MistakeTagIDs)
	if tagError != nil {
		return tradejournal.SpotTradeRecordDto{}, tagError
	}

	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *tradejournal.SpotTradeRecordDomain, now time.Time) error {
			return recordDomain.WriteReview(reviewDto, mistakeTags, now)
		})
}

func (journalService *SpotTradeJournalService) AssignSetupTags(
	executionContext context.Context, viewerID uint, id uint, setupTagIDs []uint,
) (tradejournal.SpotTradeRecordDto, error) {
	setupTags, tagError := journalService.ownedTags(executionContext, viewerID, setupTagIDs)
	if tagError != nil {
		return tradejournal.SpotTradeRecordDto{}, tagError
	}

	return journalService.changeTrade(executionContext, viewerID, id,
		func(recordDomain *tradejournal.SpotTradeRecordDomain, _ time.Time) error {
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
) (tradejournal.SpotTradeRecordDto, error) {
	record, findError := journalService.findOwnedTrade(executionContext, viewerID, id)
	if findError != nil {
		return tradejournal.SpotTradeRecordDto{}, findError
	}

	return journalService.detailOf(executionContext, record), nil
}

// ListTrades works out each trade's money figures but not its excursions, which only the detail needs.
func (journalService *SpotTradeJournalService) ListTrades(
	executionContext context.Context, viewerID uint, queryDto tradejournal.SpotTradeListQueryDto,
) (tradejournal.SpotTradeRecordPageDto, error) {
	filter := tradejournal.TradeListFilterVo{Status: queryDto.Status, Limit: queryDto.Limit}

	switch tradejournal.SpotTradeStatusVo(queryDto.Status) {
	case "", tradejournal.SpotTradeStatusOpen, tradejournal.SpotTradeStatusClosed, tradejournal.SpotTradeStatusReviewed:
	default:
		return tradejournal.SpotTradeRecordPageDto{}, fmt.Errorf("%w: 狀態只有 open、closed 與 reviewed", tradejournal.ErrSpotTradeValidation)
	}

	switch market.MarketVo(queryDto.Market) {
	case "", market.MarketCrypto, market.MarketTaiwanStock:
		filter.Market = queryDto.Market
	default:
		return tradejournal.SpotTradeRecordPageDto{}, fmt.Errorf("%w: 市場只有 crypto 與 taiwanStock", tradejournal.ErrSpotTradeValidation)
	}

	if strings.TrimSpace(queryDto.Symbol) != "" {
		spotSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(queryDto.Symbol))
		if symbolError != nil {
			return tradejournal.SpotTradeRecordPageDto{}, fmt.Errorf("%w: %w", tradejournal.ErrSpotTradeValidation, symbolError)
		}
		filter.Symbol = spotSymbol.Value()
	}

	if queryDto.Period != "" {
		periodDomain, periodError := tradejournal.NewTradeStatisticsPeriodDomain(queryDto.Period, tradejournal.ErrSpotTradeValidation)
		if periodError != nil {
			return tradejournal.SpotTradeRecordPageDto{}, periodError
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
		return tradejournal.SpotTradeRecordPageDto{}, findError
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

	return tradejournal.SpotTradeRecordPageDto{
		Trades:     journalService.summariesOf(executionContext, records, tradingStrategyNames),
		TotalCount: totalCount,
	}, nil
}

// GetStatistics counts trades by when they closed, one group per market.
func (journalService *SpotTradeJournalService) GetStatistics(
	executionContext context.Context, viewerID uint, period string,
) (tradejournal.SpotTradeStatisticsDto, error) {
	periodDomain, periodError := tradejournal.NewTradeStatisticsPeriodDomain(period, tradejournal.ErrSpotTradeValidation)
	if periodError != nil {
		return tradejournal.SpotTradeStatisticsDto{}, periodError
	}

	records, findError := journalService.spotTradeRecordRepository.FindClosedByOwner(
		executionContext, viewerID, periodDomain.Since(journalService.now()))
	if findError != nil {
		return tradejournal.SpotTradeStatisticsDto{}, findError
	}

	return tradejournal.NewSpotTradeStatisticsDomain(periodDomain.Value(), journalService.summariesOf(executionContext, records, tradingstrategy.NewTradingStrategyNamesDomain(nil, false))).
		Statistics(), nil
}

// PlanLiveComparison groups the person's closed spot trades that followed a strategy by symbol, each with the replay to set beside it.
func (journalService *SpotTradeJournalService) PlanLiveComparison(
	executionContext context.Context, viewerID uint, tradingStrategyID uint,
) (tradejournal.SpotTradeComparisonPlanDto, error) {
	records, findError := journalService.spotTradeRecordRepository.FindClosedByOwnerAndTradingStrategy(
		executionContext, viewerID, tradingStrategyID)
	if findError != nil {
		return tradejournal.SpotTradeComparisonPlanDto{}, findError
	}

	return tradejournal.NewSpotTradeLiveComparisonDomain(journalService.summariesOf(executionContext, records, tradingstrategy.NewTradingStrategyNamesDomain(nil, false))).Plan(), nil
}

// ComposeLiveComparison lines each group up with how its replay went.
func (journalService *SpotTradeJournalService) ComposeLiveComparison(
	groups []tradejournal.SpotTradeComparisonGroupDto, attempts []tradejournal.SpotTradeBacktestAttemptDto,
) []tradejournal.SpotTradeLiveComparisonRowDto {
	return tradejournal.NewSpotTradeLiveComparisonDomain(nil).Compose(groups, attempts)
}

// ComposeLiveComparisonForDeletedTradingStrategy keeps the live figures of a strategy that no longer exists.
func (journalService *SpotTradeJournalService) ComposeLiveComparisonForDeletedTradingStrategy(
	groups []tradejournal.SpotTradeComparisonGroupDto,
) []tradejournal.SpotTradeLiveComparisonRowDto {
	return tradejournal.NewSpotTradeLiveComparisonDomain(nil).ComposeForDeletedTradingStrategy(groups)
}

// PrepareJournalLink reads what a spot bot round's link prefills and records nothing.
func (journalService *SpotTradeJournalService) PrepareJournalLink(
	executionContext context.Context, viewerID uint, linkRound tradejournal.JournalLinkRoundDto,
) (tradejournal.SpotTradePrefillDto, error) {
	if !journalService.belongsToSpotJournal(linkRound) {
		return tradejournal.SpotTradePrefillDto{}, fmt.Errorf("%w: 這條連結屬於合約交易日誌", tradejournal.ErrJournalLinkNotFound)
	}

	tradingSymbol, _, symbolError := journalService.tradingSymbolReader.FindBySymbol(executionContext, linkRound.Symbol)
	if symbolError != nil {
		return tradejournal.SpotTradePrefillDto{}, symbolError
	}

	openTrade, hasOpenTrade, openFindError := journalService.spotTradeRecordRepository.FindOpenByOwnerSymbol(
		executionContext, viewerID, linkRound.Symbol)
	if openFindError != nil {
		return tradejournal.SpotTradePrefillDto{}, openFindError
	}

	return tradejournal.NewSpotTradePrefillDomain(linkRound, tradingSymbol.Market).Prefill(openTrade, hasOpenTrade), nil
}

func (journalService *SpotTradeJournalService) belongsToSpotJournal(linkRound tradejournal.JournalLinkRoundDto) bool {
	marketDataKind, _ := market.NewMarketDataKindDomain(linkRound.MarketDataKind)

	return !marketDataKind.IsContract()
}

// changeTrade is the one path every edit takes: read as the owner, change through the domain, save, and answer with the fresh detail.
func (journalService *SpotTradeJournalService) changeTrade(
	executionContext context.Context, viewerID uint, id uint,
	change func(recordDomain *tradejournal.SpotTradeRecordDomain, now time.Time) error,
) (tradejournal.SpotTradeRecordDto, error) {
	record, findError := journalService.findOwnedTrade(executionContext, viewerID, id)
	if findError != nil {
		return tradejournal.SpotTradeRecordDto{}, findError
	}

	recordDomain := tradejournal.NewSpotTradeRecordDomain(record)
	if changeError := change(&recordDomain, journalService.now()); changeError != nil {
		return tradejournal.SpotTradeRecordDto{}, changeError
	}

	savedRecord, saveError := journalService.spotTradeRecordRepository.Save(executionContext, recordDomain.ToEntity())
	if saveError != nil {
		return tradejournal.SpotTradeRecordDto{}, saveError
	}

	return journalService.detailOf(executionContext, savedRecord), nil
}

// fillOf turns what the person wrote into a buy or sell: a blank time is now and a blank fee is zero, since spot keeps no fee rates.
func (journalService *SpotTradeJournalService) fillOf(fillDto tradejournal.SpotTradeFillWriteDto, now time.Time) tradejournal.SpotTradeFill {
	filledAt := now
	if fillDto.FilledAt != nil {
		filledAt = *fillDto.FilledAt
	}

	return tradejournal.SpotTradeFill{
		Kind:     strings.TrimSpace(fillDto.Kind),
		FilledAt: filledAt.UTC(),
		Price:    fillDto.Price,
		Quantity: fillDto.Quantity,
		Fee:      fillDto.Fee.Decimal,
	}
}

func (journalService *SpotTradeJournalService) findOwnedTrade(
	executionContext context.Context, viewerID uint, id uint,
) (tradejournal.SpotTradeRecord, error) {
	record, findError := journalService.spotTradeRecordRepository.FindOne(executionContext, id)
	if findError != nil {
		return tradejournal.SpotTradeRecord{}, findError
	}
	if record.OwnerID != viewerID {
		return tradejournal.SpotTradeRecord{}, tradejournal.SpotTradeNotFound(id)
	}

	return record, nil
}

// ownedTags answers not found for any tag that is missing or somebody else's; tags are shared by both journals.
func (journalService *SpotTradeJournalService) ownedTags(
	executionContext context.Context, viewerID uint, tagIDs []uint,
) ([]tradejournal.TradeTag, error) {
	foundTags, findError := journalService.tradeTagRepository.FindByIDs(executionContext, tagIDs)
	if findError != nil {
		return nil, findError
	}

	return tradejournal.NewTradeTagSelectionDomain(foundTags, viewerID).Select(tagIDs)
}

// detailOf reads everything one trade's outcome can use; a failed read only leaves its own figure unavailable.
func (journalService *SpotTradeJournalService) detailOf(
	executionContext context.Context, record tradejournal.SpotTradeRecord,
) tradejournal.SpotTradeRecordDto {
	recordDomain := tradejournal.NewSpotTradeRecordDomain(record)
	facts := journalService.latestPricesOf(executionContext, []tradejournal.SpotTradeRecord{record})[record.Symbol]

	extremes, extremesError := journalService.kCandleRepository.FindPriceExtremesInRange(
		executionContext, record.Symbol, recordDomain.Ledger().FirstEntryAt().Truncate(time.Minute),
		journalService.holdingEndOf(record))
	facts.ExtremesRequested = true
	if extremesError == nil {
		facts.PriceExtremes = extremes
	}

	recordDto := journalService.withLedgerFigures(record.ToDto(), recordDomain)
	recordDto.Outcome = tradejournal.NewSpotTradeOutcomeDomain(recordDomain, facts).Outcome()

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
	executionContext context.Context, records []tradejournal.SpotTradeRecord, tradingStrategyNames tradingstrategy.TradingStrategyNamesDomain,
) []tradejournal.SpotTradeRecordDto {
	latestPrices := journalService.latestPricesOf(executionContext, records)

	summaries := make([]tradejournal.SpotTradeRecordDto, 0, len(records))
	for _, record := range records {
		recordDomain := tradejournal.NewSpotTradeRecordDomain(record)
		recordDto := journalService.withLedgerFigures(record.ToDto(), recordDomain)
		recordDto.Outcome = tradejournal.NewSpotTradeOutcomeDomain(recordDomain, latestPrices[record.Symbol]).Outcome()

		recordDto.TradingStrategyName, recordDto.TradingStrategyDeleted = tradingStrategyNames.Describe(record.TradingStrategyID)

		summaries = append(summaries, recordDto)
	}

	return summaries
}

func (journalService *SpotTradeJournalService) withLedgerFigures(
	recordDto tradejournal.SpotTradeRecordDto, recordDomain tradejournal.SpotTradeRecordDomain,
) tradejournal.SpotTradeRecordDto {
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
	executionContext context.Context, records []tradejournal.SpotTradeRecord,
) map[string]tradejournal.SpotTradeMarketFactsVo {
	factsBySymbol := map[string]tradejournal.SpotTradeMarketFactsVo{}
	heldSymbols := []string{}
	for _, record := range records {
		if _, isHeld := factsBySymbol[record.Symbol]; isHeld || record.Status != string(tradejournal.SpotTradeStatusOpen) {
			continue
		}
		factsBySymbol[record.Symbol] = tradejournal.SpotTradeMarketFactsVo{}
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
		factsBySymbol[latestCandle.Symbol] = tradejournal.SpotTradeMarketFactsVo{LatestPrice: latestCandle.Close, HasLatestPrice: true}
	}

	return factsBySymbol
}

// holdingEndOf is when the trade closed, or now while it is still held.
func (journalService *SpotTradeJournalService) holdingEndOf(record tradejournal.SpotTradeRecord) time.Time {
	if record.ClosedAt != nil {
		return record.ClosedAt.UTC()
	}

	return journalService.now().UTC()
}
