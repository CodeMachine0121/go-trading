package tradejournal

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const (
	contractTradeListDefaultLimit = 20
	contractTradeListMaximumLimit = 200
)

// ContractTradeJournalService is the application layer's only entry point for the contract trade journal; every trade answers not found to anyone but its owner.
type ContractTradeJournalService struct {
	contractTradeRecordRepository           IContractTradeRecordRepository
	tradeTagRepository                      ITradeTagRepository
	tradeJournalSettingRepository           ITradeJournalSettingRepository
	tradingStrategyRepository               tradingstrategy.ITradingStrategyRepository
	contractTradingSymbolReader             IContractTradingSymbolReader
	contractMaintenanceMarginTierRepository contractmarketdata.IContractMaintenanceMarginTierRepository
	contractFundingRateSettlementRepository contractmarketdata.IContractFundingRateSettlementRepository
	kCandleContractRepository               contractkcandle.IKCandleContractRepository
	now                                     func() time.Time
}

func NewContractTradeJournalService(
	contractTradeRecordRepository IContractTradeRecordRepository,
	tradeTagRepository ITradeTagRepository,
	tradeJournalSettingRepository ITradeJournalSettingRepository,
	tradingStrategyRepository tradingstrategy.ITradingStrategyRepository,
	contractTradingSymbolReader IContractTradingSymbolReader,
	contractMaintenanceMarginTierRepository contractmarketdata.IContractMaintenanceMarginTierRepository,
	contractFundingRateSettlementRepository contractmarketdata.IContractFundingRateSettlementRepository,
	kCandleContractRepository contractkcandle.IKCandleContractRepository,
	now func() time.Time,
) *ContractTradeJournalService {
	return &ContractTradeJournalService{
		contractTradeRecordRepository:           contractTradeRecordRepository,
		tradeTagRepository:                      tradeTagRepository,
		tradeJournalSettingRepository:           tradeJournalSettingRepository,
		tradingStrategyRepository:               tradingStrategyRepository,
		contractTradingSymbolReader:             contractTradingSymbolReader,
		contractMaintenanceMarginTierRepository: contractMaintenanceMarginTierRepository,
		contractFundingRateSettlementRepository: contractFundingRateSettlementRepository,
		kCandleContractRepository:               kCandleContractRepository,
		now:                                     now,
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
		// Reading only the viewer's strategies answers not found for a missing or foreign one in the same call.
		tradingStrategies, strategyFindError := journalService.tradingStrategyRepository.FindSummariesByOwnerAndIDs(
			executionContext, viewerID, []uint{*writeDto.TradingStrategyID})
		if strategyFindError != nil {
			return ContractTradeRecordDto{}, strategyFindError
		}
		if len(tradingStrategies) == 0 {
			return ContractTradeRecordDto{}, tradingstrategy.TradingStrategyNotFound(*writeDto.TradingStrategyID)
		}
		marketDataKind, _ := market.NewMarketDataKindDomain(tradingStrategies[0].MarketDataKind)
		if !marketDataKind.IsContract() {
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
	firstEntryFill := setting.PricedFill(writeDto.FirstEntryFill, now)

	recordDomain, validationError := NewOpeningContractTradeRecordDomain(
		viewerID, contractSymbol.Value(), writeDto, firstEntryFill, setupTags, now)
	if validationError != nil {
		return ContractTradeRecordDto{}, validationError
	}

	// The further fills are checked in memory before anything is stored, so a rejected one leaves no trade behind.
	if len(writeDto.AdditionalFills) > 0 {
		additionalFills := make([]ContractTradeFill, 0, len(writeDto.AdditionalFills))
		for _, fillDto := range writeDto.AdditionalFills {
			additionalFills = append(additionalFills, setting.PricedFill(fillDto, now))
		}
		if fillsError := recordDomain.AddFills(additionalFills, now); fillsError != nil {
			return ContractTradeRecordDto{}, fillsError
		}
	}

	if linkRound != nil && journalService.belongsToContractJournal(*linkRound) {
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

	return journalService.detailOf(executionContext, createdRecord), nil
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
			fills := make([]ContractTradeFill, 0, len(fillDtos))
			for _, fillDto := range fillDtos {
				fills = append(fills, setting.PricedFill(fillDto, now))
			}

			return recordDomain.AddFills(fills, now)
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
	executionContext context.Context, viewerID uint, id uint, planDto ContractTradePlanWriteDto,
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
	executionContext context.Context, viewerID uint, id uint, reviewDto ContractTradeReviewWriteDto,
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

	return journalService.detailOf(executionContext, record), nil
}

// ListTrades works out each trade's money figures but not its excursions or liquidation price, which only the detail needs.
func (journalService *ContractTradeJournalService) ListTrades(
	executionContext context.Context, viewerID uint, queryDto ContractTradeListQueryDto,
) (ContractTradeRecordPageDto, error) {
	filter := TradeListFilterVo{Status: queryDto.Status, Limit: queryDto.Limit}

	switch ContractTradeStatusVo(queryDto.Status) {
	case "", ContractTradeStatusOpen, ContractTradeStatusClosed, ContractTradeStatusReviewed:
	default:
		return ContractTradeRecordPageDto{}, fmt.Errorf(
			"%w: 狀態只有 open、closed 與 reviewed", ErrContractTradeValidation)
	}

	if strings.TrimSpace(queryDto.Symbol) != "" {
		contractSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(queryDto.Symbol))
		if symbolError != nil {
			return ContractTradeRecordPageDto{}, fmt.Errorf("%w: %w", ErrContractTradeValidation, symbolError)
		}
		filter.Symbol = contractSymbol.Value()
	}

	if queryDto.Period != "" {
		periodDomain, periodError := NewTradeStatisticsPeriodDomain(queryDto.Period, ErrContractTradeValidation)
		if periodError != nil {
			return ContractTradeRecordPageDto{}, periodError
		}
		filter.OpenedSince = periodDomain.Since(journalService.now())
	}

	if filter.Limit <= 0 {
		filter.Limit = contractTradeListDefaultLimit
	}
	filter.Limit = min(filter.Limit, contractTradeListMaximumLimit)

	records, totalCount, findError := journalService.contractTradeRecordRepository.FindPageByOwner(
		executionContext, viewerID, filter)
	if findError != nil {
		return ContractTradeRecordPageDto{}, findError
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

	return ContractTradeRecordPageDto{
		Trades:     journalService.summariesOf(executionContext, records, tradingStrategyNames),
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

	closedTrades := journalService.summariesOf(executionContext, records, tradingstrategy.NewTradingStrategyNamesDomain(nil, false))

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

	closedTrades := journalService.summariesOf(executionContext, records, tradingstrategy.NewTradingStrategyNamesDomain(nil, false))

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
	if !journalService.belongsToContractJournal(linkRound) {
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

func (journalService *ContractTradeJournalService) belongsToContractJournal(linkRound JournalLinkRoundDto) bool {
	marketDataKind, _ := market.NewMarketDataKindDomain(linkRound.MarketDataKind)

	return marketDataKind.IsContract()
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

	recordDomain := NewContractTradeRecordDomain(record)
	if changeError := change(&recordDomain, setting, journalService.now()); changeError != nil {
		return ContractTradeRecordDto{}, changeError
	}

	savedRecord, saveError := journalService.contractTradeRecordRepository.Save(
		executionContext, recordDomain.ToEntity())
	if saveError != nil {
		return ContractTradeRecordDto{}, saveError
	}

	return journalService.detailOf(executionContext, savedRecord), nil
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

// detailOf reads everything one trade's outcome can use; a failed read only leaves its own figure unavailable.
func (journalService *ContractTradeJournalService) detailOf(
	executionContext context.Context, record ContractTradeRecord,
) ContractTradeRecordDto {
	recordDomain := NewContractTradeRecordDomain(record)
	contractSymbols, symbolsError := journalService.contractSymbolsOf(executionContext, []string{record.Symbol})
	facts := journalService.marketFactsOf(executionContext, []ContractTradeRecord{record}, contractSymbols)[record.ID]

	holdingEnd := journalService.holdingEndOf(record)
	extremes, extremesError := journalService.kCandleContractRepository.FindPriceExtremesInRange(
		executionContext, record.Symbol, recordDomain.Ledger().FirstEntryAt().Truncate(time.Minute), holdingEnd)
	facts.ExtremesRequested = true
	if extremesError == nil {
		facts.PriceExtremes = extremes
	}

	outcomeDomain := NewContractTradeOutcomeDomain(recordDomain, facts)
	if recordDomain.IsOpen() {
		// The contract already read for the market facts is reused; an unreadable contract or tier list leaves the rules unavailable.
		maintenanceMarginTiers, tierError := journalService.contractMaintenanceMarginTierRepository.FindBySymbol(
			executionContext, record.Symbol)
		contractTradingSymbol, isRegistered := contractSymbols[record.Symbol]
		tradingRules, rulesError := position.NewContractTradingRulesDomain(
			contractTradingSymbol, isRegistered, maintenanceMarginTiers)
		outcomeDomain = outcomeDomain.WithTradingRules(
			tradingRules, symbolsError == nil && tierError == nil && rulesError == nil)
	}

	recordDto := journalService.withLedgerFigures(record.ToDto(), recordDomain)
	recordDto.Outcome = outcomeDomain.Outcome()

	if record.TradingStrategyID != nil {
		followedStrategies, findError := journalService.tradingStrategyRepository.FindSummariesByOwnerAndIDs(
			executionContext, record.OwnerID, []uint{*record.TradingStrategyID})
		recordDto.TradingStrategyName, recordDto.TradingStrategyDeleted = tradingstrategy.NewTradingStrategyNamesDomain(
			followedStrategies, findError == nil,
		).Describe(record.TradingStrategyID)
	}

	return recordDto
}

func (journalService *ContractTradeJournalService) summariesOf(
	executionContext context.Context, records []ContractTradeRecord, tradingStrategyNames tradingstrategy.TradingStrategyNamesDomain,
) []ContractTradeRecordDto {
	symbols := []string{}
	for _, record := range records {
		if !slices.Contains(symbols, record.Symbol) {
			symbols = append(symbols, record.Symbol)
		}
	}
	// An unreadable contract list only leaves each funding schedule unknown, as the market facts already allow.
	contractSymbols, _ := journalService.contractSymbolsOf(executionContext, symbols)
	factsByRecord := journalService.marketFactsOf(executionContext, records, contractSymbols)

	summaries := make([]ContractTradeRecordDto, 0, len(records))
	for _, record := range records {
		recordDomain := NewContractTradeRecordDomain(record)
		recordDto := journalService.withLedgerFigures(record.ToDto(), recordDomain)
		recordDto.Outcome = NewContractTradeOutcomeDomain(recordDomain, factsByRecord[record.ID]).Outcome()

		recordDto.TradingStrategyName, recordDto.TradingStrategyDeleted = tradingStrategyNames.Describe(record.TradingStrategyID)

		summaries = append(summaries, recordDto)
	}

	return summaries
}

func (journalService *ContractTradeJournalService) withLedgerFigures(
	recordDto ContractTradeRecordDto, recordDomain ContractTradeRecordDomain,
) ContractTradeRecordDto {
	ledger := recordDomain.Ledger()
	recordDto.AverageEntryPrice = ledger.AverageEntryPrice()
	recordDto.EnteredQuantity = ledger.EnteredQuantity()
	recordDto.Position = ledger.Position()
	if averageExitPrice, hasExited := ledger.AverageExitPrice(); hasExited {
		recordDto.AverageExitPrice.Decimal = averageExitPrice
		recordDto.AverageExitPrice.Valid = true
	}

	return recordDto
}

// contractSymbolsOf reads every named contract in one call, keyed by symbol; an unregistered symbol is simply absent.
func (journalService *ContractTradeJournalService) contractSymbolsOf(
	executionContext context.Context, symbols []string,
) (map[string]tradingsymbol.ContractTradingSymbol, error) {
	contractTradingSymbols, findError := journalService.contractTradingSymbolReader.FindBySymbols(executionContext, symbols)
	if findError != nil {
		return map[string]tradingsymbol.ContractTradingSymbol{}, findError
	}

	contractSymbols := make(map[string]tradingsymbol.ContractTradingSymbol, len(contractTradingSymbols))
	for _, contractTradingSymbol := range contractTradingSymbols {
		contractSymbols[contractTradingSymbol.Symbol] = contractTradingSymbol
	}

	return contractSymbols, nil
}

// marketFactsOf reads every symbol's settlements and latest prices in one call each, rather than once per symbol;
// a failed read leaves only its own facts unavailable, which the outcome reports as missing data rather than zero.
func (journalService *ContractTradeJournalService) marketFactsOf(
	executionContext context.Context, records []ContractTradeRecord,
	contractSymbols map[string]tradingsymbol.ContractTradingSymbol,
) map[uint]ContractTradeMarketFactsVo {
	recordsBySymbol := map[string][]ContractTradeRecord{}
	symbols := []string{}
	for _, record := range records {
		if _, seen := recordsBySymbol[record.Symbol]; !seen {
			symbols = append(symbols, record.Symbol)
		}
		recordsBySymbol[record.Symbol] = append(recordsBySymbol[record.Symbol], record)
	}

	// Each window runs from the symbol's earliest opening to its latest holding end, so a trade opened before a statistics period still gets its whole holding.
	windows := make([]kcandle.SymbolTimeWindowVo, 0, len(symbols))
	openSymbols := []string{}
	for _, symbol := range symbols {
		symbolRecords := recordsBySymbol[symbol]
		window := kcandle.SymbolTimeWindowVo{
			Symbol: symbol, StartTime: symbolRecords[0].OpenedAt, EndTime: journalService.holdingEndOf(symbolRecords[0]),
		}
		hasOpenTrade := false
		for _, record := range symbolRecords {
			if record.OpenedAt.Before(window.StartTime) {
				window.StartTime = record.OpenedAt
			}
			if holdingEnd := journalService.holdingEndOf(record); holdingEnd.After(window.EndTime) {
				window.EndTime = holdingEnd
			}
			hasOpenTrade = hasOpenTrade || record.Status == string(ContractTradeStatusOpen)
		}
		windows = append(windows, window)
		if hasOpenTrade {
			openSymbols = append(openSymbols, symbol)
		}
	}

	settlementsBySymbol := map[string][]FundingSettlementVo{}
	settlements, settlementsError := journalService.contractFundingRateSettlementRepository.FindInSymbolWindows(
		executionContext, windows)
	if settlementsError == nil {
		for _, settlement := range settlements {
			settlementsBySymbol[settlement.Symbol] = append(settlementsBySymbol[settlement.Symbol], FundingSettlementVo{
				SettlementTime: settlement.SettlementTime.UTC(),
				FundingRate:    settlement.FundingRate,
				MarkPrice:      settlement.MarkPrice,
			})
		}
	}

	latestPricesBySymbol := map[string]ContractTradeMarketFactsVo{}
	if len(openSymbols) > 0 {
		latestCandles, latestError := journalService.kCandleContractRepository.FindLatestBySymbols(executionContext, openSymbols)
		if latestError == nil {
			for _, latestCandle := range latestCandles {
				latestPricesBySymbol[latestCandle.Symbol] = ContractTradeMarketFactsVo{
					LatestPrice: latestCandle.Close, HasLatestPrice: true,
				}
			}
		}
	}

	factsByRecord := map[uint]ContractTradeMarketFactsVo{}
	for _, symbol := range symbols {
		// A contract missing from the list, or a list that could not be read, leaves the schedule unknown.
		schedule := contractmarketdata.NewFundingSettlementScheduleDomain(contractSymbols[symbol])
		for _, record := range recordsBySymbol[symbol] {
			holdingEnd := journalService.holdingEndOf(record)
			facts := latestPricesBySymbol[symbol]
			facts.FundingSettlementDue = schedule.IsDueBetween(record.OpenedAt, holdingEnd)
			for _, settlement := range settlementsBySymbol[symbol] {
				if settlement.SettlementTime.Before(record.OpenedAt) || settlement.SettlementTime.After(holdingEnd) {
					continue
				}
				facts.FundingSettlements = append(facts.FundingSettlements, settlement)
			}
			factsByRecord[record.ID] = facts
		}
	}

	return factsByRecord
}

// holdingEndOf is when the trade closed, or now while it is still held.
func (journalService *ContractTradeJournalService) holdingEndOf(record ContractTradeRecord) time.Time {
	if record.ClosedAt != nil {
		return record.ClosedAt.UTC()
	}

	return journalService.now().UTC()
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
	executionContext context.Context, viewerID uint, id uint, planDto ContractTradePlanWriteDto,
) (ContractTradeRecordDto, error) {
	return journalApplication.contractTradeJournalService.AmendPlan(executionContext, viewerID, id, planDto)
}

func (journalApplication *ContractTradeJournalApplication) AddNote(
	executionContext context.Context, viewerID uint, id uint, content string,
) (ContractTradeRecordDto, error) {
	return journalApplication.contractTradeJournalService.AddNote(executionContext, viewerID, id, content)
}

func (journalApplication *ContractTradeJournalApplication) WriteReview(
	executionContext context.Context, viewerID uint, id uint, reviewDto ContractTradeReviewWriteDto,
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
	executionContext context.Context, viewerID uint, queryDto ContractTradeListQueryDto,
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
