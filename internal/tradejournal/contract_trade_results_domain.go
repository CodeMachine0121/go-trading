package tradejournal

import (
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// ContractTradeResultsDomain hands closed contract trades to the shared win tally.
type ContractTradeResultsDomain struct {
	trades []ContractTradeRecordDto
}

func NewContractTradeResultsDomain(trades []ContractTradeRecordDto) ContractTradeResultsDomain {
	return ContractTradeResultsDomain{trades: trades}
}

func (resultsDomain ContractTradeResultsDomain) Tally() TradeWinTallyDomain {
	results := make([]TradeResultVo, 0, len(resultsDomain.trades))
	for _, trade := range resultsDomain.trades {
		results = append(results, TradeResultVo{
			NetProfit:               trade.Outcome.NetProfit,
			RMultiple:               trade.Outcome.RMultiple,
			EntrySlippagePercentage: trade.Outcome.EntrySlippagePercentage,
			Direction:               position.PositionDirectionVo(trade.Direction),
			FollowsTradingStrategy:  trade.TradingStrategyID != nil,
		})
	}

	return NewTradeWinTallyDomain(results)
}
