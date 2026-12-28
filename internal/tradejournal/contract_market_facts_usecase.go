package tradejournal

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// ContractTradeMarketFactsUseCase reads what the contract market said while trades were held.
type ContractTradeMarketFactsUseCase struct {
	contractFundingRateSettlementRepository contractmarketdata.IContractFundingRateSettlementRepository
	contractKCandleRepository               contractkcandle.IContractKCandleRepository
	now                                     func() time.Time
}

func NewContractTradeMarketFactsUseCase(
	contractFundingRateSettlementRepository contractmarketdata.IContractFundingRateSettlementRepository,
	contractKCandleRepository contractkcandle.IContractKCandleRepository,
	now func() time.Time,
) *ContractTradeMarketFactsUseCase {
	return &ContractTradeMarketFactsUseCase{
		contractFundingRateSettlementRepository: contractFundingRateSettlementRepository,
		contractKCandleRepository:               contractKCandleRepository,
		now:                                     now,
	}
}

// FactsOf reads every symbol's settlements and latest prices in one call each and answers the facts by trade identifier;
// a failed read leaves only its own facts unavailable, which the outcome reports as missing data rather than zero.
// A contract absent from contractSymbols has an unknown settlement schedule.
func (marketFactsUseCase *ContractTradeMarketFactsUseCase) FactsOf(
	executionContext context.Context, holdings ContractTradeHoldingsDomain,
	contractSymbols map[string]tradingsymbol.ContractTradingSymbol,
) map[uint]ContractTradeMarketFactsVo {
	settlementsBySymbol := map[string][]FundingSettlementVo{}
	settlements, settlementsError := marketFactsUseCase.contractFundingRateSettlementRepository.ListInSymbolWindows(
		executionContext, holdings.Windows(marketFactsUseCase.now))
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
	if openSymbols := holdings.OpenSymbols(); len(openSymbols) > 0 {
		latestCandles, latestError := marketFactsUseCase.contractKCandleRepository.ListLatestBySymbols(executionContext, openSymbols)
		if latestError == nil {
			for _, latestCandle := range latestCandles {
				latestPricesBySymbol[latestCandle.Symbol] = ContractTradeMarketFactsVo{
					LatestPrice: latestCandle.Close, HasLatestPrice: true,
				}
			}
		}
	}

	factsByRecord := map[uint]ContractTradeMarketFactsVo{}
	for _, trade := range holdings.Trades() {
		record, holdingEnd := trade.ToEntity(), trade.HoldingEnd(marketFactsUseCase.now)
		facts := latestPricesBySymbol[record.Symbol]
		facts.FundingSettlementDue = contractmarketdata.NewFundingSettlementScheduleDomain(contractSymbols[record.Symbol]).
			IsDueBetween(record.OpenedAt, holdingEnd)
		for _, settlement := range settlementsBySymbol[record.Symbol] {
			if settlement.SettlementTime.Before(record.OpenedAt) || settlement.SettlementTime.After(holdingEnd) {
				continue
			}
			facts.FundingSettlements = append(facts.FundingSettlements, settlement)
		}
		factsByRecord[record.ID] = facts
	}

	return factsByRecord
}
