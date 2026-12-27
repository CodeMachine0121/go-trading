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

func (tallyDomain TradeWinTallyDomain) TradeCount() int {
	return len(tallyDomain.results)
}

func (tallyDomain TradeWinTallyDomain) WinCount() int {
	winCount := 0
	for _, result := range tallyDomain.results {
		if result.IsWin() {
			winCount++
		}
	}

	return winCount
}

// WinRate is nil for no trades, since no trades is not the same as no wins.
func (tallyDomain TradeWinTallyDomain) WinRate() *float64 {
	if len(tallyDomain.results) == 0 {
		return nil
	}

	winRate := float64(tallyDomain.WinCount()) / float64(len(tallyDomain.results))

	return &winRate
}

func (tallyDomain TradeWinTallyDomain) NetProfit() decimal.Decimal {
	netProfit := decimal.Zero
	for _, result := range tallyDomain.results {
		netProfit = netProfit.Add(result.NetProfit)
	}

	return netProfit
}

// ProfitFactor is what the wins made over what the other trades lost; it is nil when nothing lost.
func (tallyDomain TradeWinTallyDomain) ProfitFactor() *float64 {
	winningProfit, losingLoss := decimal.Zero, decimal.Zero
	for _, result := range tallyDomain.results {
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
func (tallyDomain TradeWinTallyDomain) RMultiples() TradeFiguresDomain {
	return tallyDomain.figuresOf(func(result TradeResultVo) *float64 { return result.RMultiple })
}

// AverageRMultiple is nil when no trade had a planned stop.
func (tallyDomain TradeWinTallyDomain) AverageRMultiple() *float64 {
	return tallyDomain.RMultiples().Average()
}

// RMultipleTradeCount is how many trades the average R stands on.
func (tallyDomain TradeWinTallyDomain) RMultipleTradeCount() int {
	return len(tallyDomain.RMultiples())
}

func (tallyDomain TradeWinTallyDomain) ReturnRates() TradeFiguresDomain {
	return tallyDomain.figuresOf(func(result TradeResultVo) *float64 { return result.ReturnRate })
}

func (tallyDomain TradeWinTallyDomain) AverageReturnRate() *float64 {
	return tallyDomain.ReturnRates().Average()
}

// EntrySlippagePercentages come only from trades started from a bot round, the only ones with a reference price to slip from.
func (tallyDomain TradeWinTallyDomain) EntrySlippagePercentages() TradeFiguresDomain {
	return tallyDomain.figuresOf(func(result TradeResultVo) *float64 { return result.EntrySlippagePercentage })
}

func (tallyDomain TradeWinTallyDomain) EntrySlippageTradeCount() int {
	return len(tallyDomain.EntrySlippagePercentages())
}

// AverageEntrySlippagePercentage is nil when no trade started from a bot round.
func (tallyDomain TradeWinTallyDomain) AverageEntrySlippagePercentage() *float64 {
	return tallyDomain.EntrySlippagePercentages().Average()
}

func (tallyDomain TradeWinTallyDomain) OfDirection(direction position.PositionDirectionVo) TradeWinTallyDomain {
	return tallyDomain.where(func(result TradeResultVo) bool {
		return result.Direction == direction
	})
}

func (tallyDomain TradeWinTallyDomain) FollowingATradingStrategy(following bool) TradeWinTallyDomain {
	return tallyDomain.where(func(result TradeResultVo) bool {
		return result.FollowsTradingStrategy == following
	})
}

func (tallyDomain TradeWinTallyDomain) ToSpotGroupDto() SpotTradeGroupStatisticsDto {
	return SpotTradeGroupStatisticsDto{
		TradeCount:        tallyDomain.TradeCount(),
		WinRate:           tallyDomain.WinRate(),
		AverageReturnRate: tallyDomain.AverageReturnRate(),
	}
}

func (tallyDomain TradeWinTallyDomain) ToContractGroupDto() ContractTradeGroupStatisticsDto {
	return ContractTradeGroupStatisticsDto{
		TradeCount:       tallyDomain.TradeCount(),
		WinRate:          tallyDomain.WinRate(),
		AverageRMultiple: tallyDomain.AverageRMultiple(),
	}
}

func (tallyDomain TradeWinTallyDomain) where(keeps func(result TradeResultVo) bool) TradeWinTallyDomain {
	return TradeWinTallyDomain{results: slices.DeleteFunc(slices.Clone(tallyDomain.results),
		func(result TradeResultVo) bool { return !keeps(result) })}
}

// figuresOf leaves out the trades that have none.
func (tallyDomain TradeWinTallyDomain) figuresOf(figureOf func(result TradeResultVo) *float64) TradeFiguresDomain {
	figures := make(TradeFiguresDomain, 0, len(tallyDomain.results))
	for _, result := range tallyDomain.results {
		if figure := figureOf(result); figure != nil {
			figures = append(figures, *figure)
		}
	}

	return figures
}

// TradeFiguresDomain is one figure of several trades, in the order of the trades.
type TradeFiguresDomain []float64

// Average is nil for no figures, since no figures is not the same as zero.
func (figures TradeFiguresDomain) Average() *float64 {
	if len(figures) == 0 {
		return nil
	}

	total := 0.0
	for _, figure := range figures {
		total += figure
	}
	average := total / float64(len(figures))

	return &average
}
