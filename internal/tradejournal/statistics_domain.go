package tradejournal

import (
	"cmp"
	"slices"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// spotTradeReturnBars are the return distribution's bars.
var spotTradeReturnBars = NewTradeDistributionDomain([]TradeDistributionBarVo{
	{Label: "≤-10%", Above: -1e18, UpTo: -0.10},
	{Label: "-10%~-5%", Above: -0.10, UpTo: -0.05},
	{Label: "-5%~0%", Above: -0.05, UpTo: 0},
	{Label: "0%~5%", Above: 0, UpTo: 0.05},
	{Label: "5%~10%", Above: 0.05, UpTo: 0.10},
	{Label: ">10%", Above: 0.10, UpTo: 1e18},
})

// contractTradeRBars are the R distribution's bars.
var contractTradeRBars = NewTradeDistributionDomain([]TradeDistributionBarVo{
	{Label: "≤-1", Above: -1e18, UpTo: -1},
	{Label: "-1~0", Above: -1, UpTo: 0},
	{Label: "0~1", Above: 0, UpTo: 1},
	{Label: "1~2", Above: 1, UpTo: 2},
	{Label: "2~3", Above: 2, UpTo: 3},
	{Label: ">3", Above: 3, UpTo: 1e18},
})

// TradeDistributionDomain counts figures into bars.
type TradeDistributionDomain struct {
	bars []TradeDistributionBarVo
}

func NewTradeDistributionDomain(bars []TradeDistributionBarVo) TradeDistributionDomain {
	return TradeDistributionDomain{bars: bars}
}

// Of keeps the bars nothing fell into, so the picture always has the same ones.
func (distributionDomain TradeDistributionDomain) Of(figures TradeFiguresDomain) []TradeDistributionBarDto {
	barDtos := make([]TradeDistributionBarDto, 0, len(distributionDomain.bars))
	for _, bar := range distributionDomain.bars {
		barDto := TradeDistributionBarDto{Label: bar.Label}
		for _, figure := range figures {
			if figure > bar.Above && figure <= bar.UpTo {
				barDto.Count++
			}
		}
		barDtos = append(barDtos, barDto)
	}

	return barDtos
}

// spotTradeStatisticsMarkets fixes the groups and their order, so a market with nothing closed still shows as such.
var spotTradeStatisticsMarkets = []market.MarketVo{market.MarketTaiwanStock, market.MarketCrypto}

// SpotTradeStatisticsDomain sums up closed spot trades that already carry their outcomes, one group per market.
type SpotTradeStatisticsDomain struct {
	period  string
	results TradeResultsDomain[SpotTradeRecordDto]
}

// NewSpotTradeStatisticsDomain orders trades by when they closed, which is the order the cumulative profit is drawn in.
func NewSpotTradeStatisticsDomain(period string, closedTrades []SpotTradeRecordDto) SpotTradeStatisticsDomain {
	return SpotTradeStatisticsDomain{period: period, results: NewTradeResultsDomain(closedTrades).InClosingOrder()}
}

func (statisticsDomain SpotTradeStatisticsDomain) Statistics() SpotTradeStatisticsDto {
	statisticsDto := SpotTradeStatisticsDto{
		Period:  statisticsDomain.period,
		Markets: make([]SpotTradeMarketStatisticsDto, 0, len(spotTradeStatisticsMarkets)),
	}

	for _, statisticsMarket := range spotTradeStatisticsMarkets {
		marketTrades := slices.DeleteFunc(slices.Clone(statisticsDomain.results.Trades()), func(trade SpotTradeRecordDto) bool {
			return trade.Market != string(statisticsMarket)
		})
		statisticsDto.Markets = append(statisticsDto.Markets,
			NewSpotTradeMarketStatisticsDomain(statisticsMarket, marketTrades).Statistics())
	}

	return statisticsDto
}

// SpotTradeMarketStatisticsDomain sums up the closed trades of one market, in the order they closed.
type SpotTradeMarketStatisticsDomain struct {
	market market.MarketVo
	trades []SpotTradeRecordDto
}

func NewSpotTradeMarketStatisticsDomain(
	statisticsMarket market.MarketVo, orderedTrades []SpotTradeRecordDto,
) SpotTradeMarketStatisticsDomain {
	return SpotTradeMarketStatisticsDomain{market: statisticsMarket, trades: orderedTrades}
}

func (statisticsDomain SpotTradeMarketStatisticsDomain) Statistics() SpotTradeMarketStatisticsDto {
	tally := NewTradeResultsDomain(statisticsDomain.trades).Tally()

	return SpotTradeMarketStatisticsDto{
		Market:                         string(statisticsDomain.market),
		Currency:                       NewSpotTradeMarketDomain(string(statisticsDomain.market)).Currency(),
		ClosedTradeCount:               tally.TradeCount(),
		WinCount:                       tally.WinCount(),
		WinRate:                        tally.WinRate(),
		NetProfit:                      tally.NetProfit(),
		AverageReturnRate:              tally.AverageReturnRate(),
		ProfitFactor:                   tally.ProfitFactor(),
		AverageRMultiple:               tally.AverageRMultiple(),
		RTradeCount:                    tally.RMultipleTradeCount(),
		CumulativeProfit:               statisticsDomain.CumulativeProfit(),
		ReturnDistribution:             spotTradeReturnBars.Of(tally.ReturnRates()),
		MistakeCosts:                   statisticsDomain.MistakeCosts(),
		WithTradingStrategy:            tally.FollowingATradingStrategy(true).ToSpotGroupDto(),
		SelfJudged:                     tally.FollowingATradingStrategy(false).ToSpotGroupDto(),
		AverageEntrySlippagePercentage: tally.AverageEntrySlippagePercentage(),
		EntrySlippageTradeCount:        tally.EntrySlippageTradeCount(),
	}
}

func (statisticsDomain SpotTradeMarketStatisticsDomain) CumulativeProfit() []SpotTradeCumulativeProfitPointDto {
	points := []SpotTradeCumulativeProfitPointDto{}
	cumulativeNetProfit := decimal.Zero
	for _, trade := range statisticsDomain.trades {
		cumulativeNetProfit = cumulativeNetProfit.Add(trade.Outcome.NetProfit)
		points = append(points, SpotTradeCumulativeProfitPointDto{
			TradeID:             trade.ID,
			ClosedAt:            *trade.ClosedAt,
			NetProfit:           trade.Outcome.NetProfit,
			CumulativeNetProfit: cumulativeNetProfit,
		})
	}

	return points
}

// MistakeCosts puts the costliest mistake first; a trade with several mistakes counts towards each.
func (statisticsDomain SpotTradeMarketStatisticsDomain) MistakeCosts() []SpotTradeMistakeCostDto {
	mistakeTags := []TradeTagDto{}
	tradesByTag := map[uint][]SpotTradeRecordDto{}
	for _, trade := range statisticsDomain.trades {
		for _, mistakeTag := range trade.MistakeTags {
			if _, isListed := tradesByTag[mistakeTag.ID]; !isListed {
				mistakeTags = append(mistakeTags, mistakeTag)
			}
			tradesByTag[mistakeTag.ID] = append(tradesByTag[mistakeTag.ID], trade)
		}
	}

	mistakeCosts := make([]SpotTradeMistakeCostDto, 0, len(mistakeTags))
	for _, mistakeTag := range mistakeTags {
		tally := NewTradeResultsDomain(tradesByTag[mistakeTag.ID]).Tally()
		mistakeCosts = append(mistakeCosts, SpotTradeMistakeCostDto{
			TagID:             mistakeTag.ID,
			Name:              mistakeTag.Name,
			TradeCount:        tally.TradeCount(),
			TotalNetProfit:    tally.NetProfit(),
			AverageReturnRate: tally.AverageReturnRate(),
		})
	}
	slices.SortStableFunc(mistakeCosts, func(earlier, later SpotTradeMistakeCostDto) int {
		return earlier.TotalNetProfit.Cmp(later.TotalNetProfit)
	})

	return mistakeCosts
}

// ContractTradeStatisticsDomain sums up closed trades that already carry their outcomes; it never reads anything itself.
type ContractTradeStatisticsDomain struct {
	period  string
	results TradeResultsDomain[ContractTradeRecordDto]
}

// NewContractTradeStatisticsDomain orders trades by when they closed, which is the order the cumulative R curve is drawn in.
func NewContractTradeStatisticsDomain(period string, closedTrades []ContractTradeRecordDto) ContractTradeStatisticsDomain {
	return ContractTradeStatisticsDomain{period: period, results: NewTradeResultsDomain(closedTrades).InClosingOrder()}
}

func (statisticsDomain ContractTradeStatisticsDomain) Statistics() ContractTradeStatisticsDto {
	tally := statisticsDomain.results.Tally()

	return ContractTradeStatisticsDto{
		Period:                         statisticsDomain.period,
		ClosedTradeCount:               tally.TradeCount(),
		WinCount:                       tally.WinCount(),
		WinRate:                        tally.WinRate(),
		NetProfit:                      tally.NetProfit(),
		AverageRMultiple:               tally.AverageRMultiple(),
		ProfitFactor:                   tally.ProfitFactor(),
		RExcludedCount:                 tally.TradeCount() - tally.RMultipleTradeCount(),
		CumulativeR:                    statisticsDomain.CumulativeR(),
		RDistribution:                  contractTradeRBars.Of(tally.RMultiples()),
		MistakeCosts:                   statisticsDomain.MistakeCosts(),
		WithTradingStrategy:            tally.FollowingATradingStrategy(true).ToContractGroupDto(),
		SelfJudged:                     tally.FollowingATradingStrategy(false).ToContractGroupDto(),
		AverageEntrySlippagePercentage: tally.AverageEntrySlippagePercentage(),
		EntrySlippageTradeCount:        tally.EntrySlippageTradeCount(),
		FeeToGrossProfitRatio:          statisticsDomain.FeeToGrossProfitRatio(),
	}
}

// CumulativeR leaves out trades without an R, as MistakeCosts does.
func (statisticsDomain ContractTradeStatisticsDomain) CumulativeR() []ContractTradeCumulativeRPointDto {
	points := []ContractTradeCumulativeRPointDto{}
	cumulativeRMultiple := 0.0
	for _, trade := range statisticsDomain.results.Trades() {
		if trade.Outcome.RMultiple == nil {
			continue
		}

		cumulativeRMultiple += *trade.Outcome.RMultiple
		points = append(points, ContractTradeCumulativeRPointDto{
			TradeID:             trade.ID,
			ClosedAt:            *trade.ClosedAt,
			RMultiple:           *trade.Outcome.RMultiple,
			CumulativeRMultiple: cumulativeRMultiple,
		})
	}

	return points
}

// MistakeCosts puts the costliest mistake first; a trade with several mistakes counts towards each.
func (statisticsDomain ContractTradeStatisticsDomain) MistakeCosts() []ContractTradeMistakeCostDto {
	mistakeCosts := []ContractTradeMistakeCostDto{}
	for _, trade := range statisticsDomain.results.Trades() {
		if trade.Outcome.RMultiple == nil {
			continue
		}

		for _, mistakeTag := range trade.MistakeTags {
			costIndex := slices.IndexFunc(mistakeCosts, func(mistakeCost ContractTradeMistakeCostDto) bool {
				return mistakeCost.TagID == mistakeTag.ID
			})
			if costIndex < 0 {
				costIndex = len(mistakeCosts)
				mistakeCosts = append(mistakeCosts, ContractTradeMistakeCostDto{TagID: mistakeTag.ID, Name: mistakeTag.Name})
			}
			mistakeCosts[costIndex].TradeCount++
			mistakeCosts[costIndex].TotalRMultiple += *trade.Outcome.RMultiple
		}
	}
	slices.SortStableFunc(mistakeCosts, func(earlier, later ContractTradeMistakeCostDto) int {
		return cmp.Compare(earlier.TotalRMultiple, later.TotalRMultiple)
	})

	return mistakeCosts
}

// FeeToGrossProfitRatio sets the fees and the funding paid on every trade against what the winning ones made before costs;
// it is nil when none did.
func (statisticsDomain ContractTradeStatisticsDomain) FeeToGrossProfitRatio() *float64 {
	costs := decimal.Zero
	winningGrossProfit := decimal.Zero
	for _, trade := range statisticsDomain.results.Trades() {
		outcome := trade.Outcome
		costs = costs.Add(outcome.TotalFee)
		if outcome.Funding.Available && outcome.Funding.Amount.IsNegative() {
			costs = costs.Add(outcome.Funding.Amount.Neg())
		}
		if trade.ToTradeResultVo().IsWin() {
			winningGrossProfit = winningGrossProfit.Add(outcome.GrossProfit)
		}
	}

	if !winningGrossProfit.IsPositive() {
		return nil
	}
	feeToGrossProfitRatio := costs.Div(winningGrossProfit).InexactFloat64()

	return &feeToGrossProfitRatio
}
