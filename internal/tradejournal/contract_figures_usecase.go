package tradejournal

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// ContractTradeFiguresUseCase puts what the market said beside contract trades and works out what each came to.
type ContractTradeFiguresUseCase struct {
	contractTradingSymbolReader             IContractTradingSymbolReader
	contractMaintenanceMarginTierRepository contractmarketdata.IContractMaintenanceMarginTierRepository
	contractKCandleRepository               contractkcandle.IContractKCandleRepository
	marketFactsUseCase                      *ContractTradeMarketFactsUseCase
	followedStrategyUseCase                 *FollowedStrategyUseCase
	now                                     func() time.Time
}

func NewContractTradeFiguresUseCase(
	contractTradingSymbolReader IContractTradingSymbolReader,
	contractMaintenanceMarginTierRepository contractmarketdata.IContractMaintenanceMarginTierRepository,
	contractKCandleRepository contractkcandle.IContractKCandleRepository,
	marketFactsUseCase *ContractTradeMarketFactsUseCase,
	followedStrategyUseCase *FollowedStrategyUseCase,
	now func() time.Time,
) *ContractTradeFiguresUseCase {
	return &ContractTradeFiguresUseCase{
		contractTradingSymbolReader:             contractTradingSymbolReader,
		contractMaintenanceMarginTierRepository: contractMaintenanceMarginTierRepository,
		contractKCandleRepository:               contractKCandleRepository,
		marketFactsUseCase:                      marketFactsUseCase,
		followedStrategyUseCase:                 followedStrategyUseCase,
		now:                                     now,
	}
}

// DetailOf reads everything one trade's outcome can use; a failed read only leaves its own figure unavailable.
func (figuresUseCase *ContractTradeFiguresUseCase) DetailOf(
	executionContext context.Context, record ContractTradeRecord,
) ContractTradeRecordDto {
	recordDomain := record.ToDomain()
	contractSymbols, symbolsError := figuresUseCase.contractSymbolsOf(executionContext, []string{record.Symbol})
	facts := figuresUseCase.marketFactsUseCase.FactsOf(
		executionContext, NewContractTradeHoldingsDomain([]ContractTradeRecord{record}), contractSymbols)[record.ID]

	holdingEnd := recordDomain.HoldingEnd(figuresUseCase.now)
	extremes, extremesError := figuresUseCase.contractKCandleRepository.FindPriceExtremesInRange(
		executionContext, record.Symbol, recordDomain.Ledger().FirstEntryAt().Truncate(time.Minute), holdingEnd)
	facts.ExtremesRequested = true
	if extremesError == nil {
		facts.PriceExtremes = extremes
	}

	outcomeDomain := NewContractTradeOutcomeDomain(recordDomain, facts)
	if recordDomain.IsOpen() {
		// The contract already read for the market facts is reused; an unreadable contract or tier list leaves the rules unavailable.
		maintenanceMarginTiers, tierError := figuresUseCase.contractMaintenanceMarginTierRepository.ListBySymbol(
			executionContext, record.Symbol)
		contractTradingSymbol, isRegistered := contractSymbols[record.Symbol]
		tradingRules, rulesError := position.NewContractTradingRulesDomain(
			contractTradingSymbol, isRegistered, maintenanceMarginTiers)
		outcomeDomain = outcomeDomain.WithTradingRules(
			tradingRules, symbolsError == nil && tierError == nil && rulesError == nil)
	}

	recordDto := recordDomain.ToDto()
	recordDto.Outcome = outcomeDomain.Outcome()

	recordDto.TradingStrategyName, recordDto.TradingStrategyDeleted = figuresUseCase.followedStrategyUseCase.NamesOf(
		executionContext, record.OwnerID, []*uint{record.TradingStrategyID}).Describe(record.TradingStrategyID)

	return recordDto
}

// SummariesOf leaves out the excursion and the liquidation price, which only the detail reads.
func (figuresUseCase *ContractTradeFiguresUseCase) SummariesOf(
	executionContext context.Context, records []ContractTradeRecord, tradingStrategyNames tradingstrategy.TradingStrategyNamesDomain,
) []ContractTradeRecordDto {
	holdings := NewContractTradeHoldingsDomain(records)
	// An unreadable contract list only leaves each funding schedule unknown, as the market facts already allow.
	contractSymbols, _ := figuresUseCase.contractSymbolsOf(executionContext, holdings.Symbols())
	factsByRecord := figuresUseCase.marketFactsUseCase.FactsOf(executionContext, holdings, contractSymbols)

	summaries := make([]ContractTradeRecordDto, 0, len(records))
	for _, record := range records {
		recordDomain := record.ToDomain()
		recordDto := recordDomain.ToDto()
		recordDto.Outcome = NewContractTradeOutcomeDomain(recordDomain, factsByRecord[record.ID]).Outcome()

		recordDto.TradingStrategyName, recordDto.TradingStrategyDeleted = tradingStrategyNames.Describe(record.TradingStrategyID)

		summaries = append(summaries, recordDto)
	}

	return summaries
}

// contractSymbolsOf reads every named contract in one call, keyed by symbol; an unregistered symbol is simply absent.
func (figuresUseCase *ContractTradeFiguresUseCase) contractSymbolsOf(
	executionContext context.Context, symbols []string,
) (map[string]tradingsymbol.ContractTradingSymbol, error) {
	contractTradingSymbols, findError := figuresUseCase.contractTradingSymbolReader.ListBySymbols(executionContext, symbols)
	if findError != nil {
		return map[string]tradingsymbol.ContractTradingSymbol{}, findError
	}

	contractSymbols := make(map[string]tradingsymbol.ContractTradingSymbol, len(contractTradingSymbols))
	for _, contractTradingSymbol := range contractTradingSymbols {
		contractSymbols[contractTradingSymbol.Symbol] = contractTradingSymbol
	}

	return contractSymbols, nil
}
