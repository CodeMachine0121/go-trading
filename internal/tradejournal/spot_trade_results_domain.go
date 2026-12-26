package tradejournal

import (
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// SpotTradeResultsDomain hands closed spot trades to the shared win tally.
type SpotTradeResultsDomain struct {
	trades []SpotTradeRecordDto
}

func NewSpotTradeResultsDomain(trades []SpotTradeRecordDto) SpotTradeResultsDomain {
	return SpotTradeResultsDomain{trades: trades}
}

func (resultsDomain SpotTradeResultsDomain) Tally() TradeWinTallyDomain {
	results := make([]TradeResultVo, 0, len(resultsDomain.trades))
	for _, trade := range resultsDomain.trades {
		results = append(results, TradeResultVo{
			NetProfit:               trade.Outcome.NetProfit,
			RMultiple:               trade.Outcome.RMultiple,
			ReturnRate:              trade.Outcome.ReturnRate,
			EntrySlippagePercentage: trade.Outcome.EntrySlippagePercentage,
			Direction:               position.PositionDirectionLong,
			FollowsTradingStrategy:  trade.TradingStrategyID != nil,
		})
	}

	return NewTradeWinTallyDomain(results)
}
