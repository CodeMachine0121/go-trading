package tradejournal

import (
	"maps"
	"slices"
	"time"
)

// TradeResultsDomain is a set of closed trades of either journal, each already carrying its outcome.
type TradeResultsDomain[Trade ITradeResult] struct {
	trades []Trade
}

func NewTradeResultsDomain[Trade ITradeResult](trades []Trade) TradeResultsDomain[Trade] {
	return TradeResultsDomain[Trade]{trades: trades}
}

func (resultsDomain TradeResultsDomain[Trade]) Trades() []Trade {
	return resultsDomain.trades
}

func (resultsDomain TradeResultsDomain[Trade]) Tally() TradeWinTallyDomain {
	results := make([]TradeResultVo, 0, len(resultsDomain.trades))
	for _, trade := range resultsDomain.trades {
		results = append(results, trade.ToTradeResultVo())
	}

	return NewTradeWinTallyDomain(results)
}

// InClosingOrder keeps the given order between trades closed at the same moment.
func (resultsDomain TradeResultsDomain[Trade]) InClosingOrder() TradeResultsDomain[Trade] {
	orderedTrades := slices.Clone(resultsDomain.trades)
	slices.SortStableFunc(orderedTrades, func(earlier, later Trade) int {
		return earlier.ToTradeResultVo().ClosedAt.Compare(later.ToTradeResultVo().ClosedAt)
	})

	return NewTradeResultsDomain(orderedTrades)
}

// BySymbol splits the trades into one set per symbol, ordered by symbol.
func (resultsDomain TradeResultsDomain[Trade]) BySymbol() []TradeResultsDomain[Trade] {
	tradesBySymbol := map[string][]Trade{}
	for _, trade := range resultsDomain.trades {
		symbol := trade.ToTradeResultVo().Symbol
		tradesBySymbol[symbol] = append(tradesBySymbol[symbol], trade)
	}

	resultsBySymbol := make([]TradeResultsDomain[Trade], 0, len(tradesBySymbol))
	for _, symbol := range slices.Sorted(maps.Keys(tradesBySymbol)) {
		resultsBySymbol = append(resultsBySymbol, NewTradeResultsDomain(tradesBySymbol[symbol]))
	}

	return resultsBySymbol
}

// HoldingStretch runs from the first opening to the last closing; there must be at least one trade.
func (resultsDomain TradeResultsDomain[Trade]) HoldingStretch() (startTime time.Time, endTime time.Time) {
	firstResult := resultsDomain.trades[0].ToTradeResultVo()
	startTime, endTime = firstResult.OpenedAt, firstResult.ClosedAt
	for _, trade := range resultsDomain.trades {
		result := trade.ToTradeResultVo()
		if result.OpenedAt.Before(startTime) {
			startTime = result.OpenedAt
		}
		if result.ClosedAt.After(endTime) {
			endTime = result.ClosedAt
		}
	}

	return startTime, endTime
}
