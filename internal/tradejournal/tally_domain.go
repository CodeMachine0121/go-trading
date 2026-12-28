package tradejournal

import (
	"slices"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

// TradeWinTallyDomain sums up closed trades of either journal, in the order given.
type TradeWinTallyDomain struct {
	results []TradeResultVo
}

func NewTradeWinTallyDomain(results []TradeResultVo) TradeWinTallyDomain {
	return TradeWinTallyDomain{results: results}
}

func (t TradeWinTallyDomain) TradeCount() int {
	return len(t.results)
}

func (t TradeWinTallyDomain) WinCount() int {
	winCount := 0
	for _, result := range t.results {
		if result.IsWin() {
			winCount++
		}
	}

	return winCount
}

// WinRate is nil for no trades, since no trades is not the same as no wins.
func (t TradeWinTallyDomain) WinRate() *float64 {
	if len(t.results) == 0 {
		return nil
	}

	winRate := float64(t.WinCount()) / float64(len(t.results))

	return &winRate
}

func (t TradeWinTallyDomain) NetProfit() decimal.Decimal {
	netProfit := decimal.Zero
	for _, result := range t.results {
		netProfit = netProfit.Add(result.NetProfit)
	}

	return netProfit
}

// ProfitFactor is what the wins made over what the other trades lost; it is nil when nothing lost.
func (t TradeWinTallyDomain) ProfitFactor() *float64 {
	winningProfit, losingLoss := decimal.Zero, decimal.Zero
	for _, result := range t.results {
		if result.IsWin() {
			winningProfit = winningProfit.Add(result.NetProfit)

			continue
		}
		losingLoss = losingLoss.Add(result.NetProfit.Neg())
	}

	if !losingLoss.IsPositive() {
		return nil
	}
	profitFactor := winningProfit.Div(losingLoss).InexactFloat64()

	return &profitFactor
}

// RMultiples leaves out trades without a planned stop.
func (t TradeWinTallyDomain) RMultiples() TradeFiguresDomain {
	return t.figuresOf(func(result TradeResultVo) *float64 { return result.RMultiple })
}

// AverageRMultiple is nil when no trade had a planned stop.
func (t TradeWinTallyDomain) AverageRMultiple() *float64 {
	return t.RMultiples().Average()
}

// RMultipleTradeCount is how many trades the average R stands on.
func (t TradeWinTallyDomain) RMultipleTradeCount() int {
	return len(t.RMultiples())
}

func (t TradeWinTallyDomain) ReturnRates() TradeFiguresDomain {
	return t.figuresOf(func(result TradeResultVo) *float64 { return result.ReturnRate })
}

func (t TradeWinTallyDomain) AverageReturnRate() *float64 {
	return t.ReturnRates().Average()
}

// EntrySlippagePercentages come only from trades started from a bot round, the only ones with a reference price to slip
// from.
func (t TradeWinTallyDomain) EntrySlippagePercentages() TradeFiguresDomain {
	return t.figuresOf(func(result TradeResultVo) *float64 { return result.EntrySlippagePercentage })
}

func (t TradeWinTallyDomain) EntrySlippageTradeCount() int {
	return len(t.EntrySlippagePercentages())
}

// AverageEntrySlippagePercentage is nil when no trade started from a bot round.
func (t TradeWinTallyDomain) AverageEntrySlippagePercentage() *float64 {
	return t.EntrySlippagePercentages().Average()
}

func (t TradeWinTallyDomain) OfDirection(direction position.PositionDirectionVo) TradeWinTallyDomain {
	return t.where(func(result TradeResultVo) bool {
		return result.Direction == direction
	})
}

func (t TradeWinTallyDomain) FollowingATradingStrategy(following bool) TradeWinTallyDomain {
	return t.where(func(result TradeResultVo) bool {
		return result.FollowsTradingStrategy == following
	})
}

func (t TradeWinTallyDomain) ToSpotGroupDto() SpotTradeGroupStatisticsDto {
	return SpotTradeGroupStatisticsDto{
		TradeCount:        t.TradeCount(),
		WinRate:           t.WinRate(),
		AverageReturnRate: t.AverageReturnRate(),
	}
}

func (t TradeWinTallyDomain) ToContractGroupDto() ContractTradeGroupStatisticsDto {
	return ContractTradeGroupStatisticsDto{
		TradeCount:       t.TradeCount(),
		WinRate:          t.WinRate(),
		AverageRMultiple: t.AverageRMultiple(),
	}
}

func (t TradeWinTallyDomain) where(keeps func(result TradeResultVo) bool) TradeWinTallyDomain {
	return TradeWinTallyDomain{results: slices.DeleteFunc(slices.Clone(t.results),
		func(result TradeResultVo) bool { return !keeps(result) })}
}

// figuresOf leaves out the trades that have none.
func (t TradeWinTallyDomain) figuresOf(figureOf func(result TradeResultVo) *float64) TradeFiguresDomain {
	figures := make(TradeFiguresDomain, 0, len(t.results))
	for _, result := range t.results {
		if figure := figureOf(result); figure != nil {
			figures = append(figures, *figure)
		}
	}

	return figures
}

// TradeFiguresDomain is one figure of several trades, in the order of the trades.
type TradeFiguresDomain []float64

// Average is nil for no figures, since no figures is not the same as zero.
func (t TradeFiguresDomain) Average() *float64 {
	if len(t) == 0 {
		return nil
	}

	total := 0.0
	for _, figure := range t {
		total += figure
	}
	average := total / float64(len(t))

	return &average
}
