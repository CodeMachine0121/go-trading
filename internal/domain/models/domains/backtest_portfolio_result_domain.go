package domains

import (
	"slices"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/shopspring/decimal"
)

// BacktestPortfolioResultDomain merges every symbol's finished replay into one report, measured as if it had been one account.
type BacktestPortfolioResultDomain struct {
	portfolio BacktestPortfolioDomain
	sleeves   []BacktestSleeveDomain
}

// newBacktestPortfolioResultDomain is reached only through the portfolio, which holds the shares the sleeves were cut by.
func newBacktestPortfolioResultDomain(
	portfolio BacktestPortfolioDomain, sleeves []BacktestSleeveDomain,
) BacktestPortfolioResultDomain {
	return BacktestPortfolioResultDomain{portfolio: portfolio, sleeves: sleeves}
}

func (portfolioResultDomain BacktestPortfolioResultDomain) ToDto() dto.BacktestResultDto {
	portfolio := portfolioResultDomain.portfolio
	firstResultDto := portfolioResultDomain.sleeves[0].resultDto
	accumulates := firstResultDto.DcaReportDto != nil
	summaryDto := dto.BacktestSummaryDto{}
	reportDto := dto.PortfolioReportDto{
		Portfolio: dto.BacktestPortfolioDto{Symbols: portfolio.symbols, Weights: portfolio.request.Portfolio.Weights},
	}
	usedCandleCount := 0
	closedTradeDtos := make([]dto.ClosedTradeDto, 0)
	depositDtos, orderDtos := make([]dto.DcaDepositDto, 0), make([]dto.DcaOrderDto, 0)
	combinedEquity, combinedBuyAndHold := NewCombinedEquityCurveDomain(), NewCombinedEquityCurveDomain()
	for symbolIndex, sleeve := range portfolioResultDomain.sleeves {
		symbol, sleeveSummary := portfolio.symbols[symbolIndex], sleeve.resultDto.Summary
		combinedEquity.Add(sleeveSummary.InitialCapital, sleeve.resultDto.EquityCurve, oneWhole)
		combinedBuyAndHold.Add(oneWhole, sleeve.buyAndHoldPoints, portfolio.shares[symbolIndex])

		usedCandleCount += sleeve.resultDto.UsedCandleCount
		summaryDto.InitialCapital = summaryDto.InitialCapital.Add(sleeveSummary.InitialCapital)
		summaryDto.PositionOpenCount += sleeveSummary.PositionOpenCount
		summaryDto.StopLossExitCount += sleeveSummary.StopLossExitCount
		summaryDto.TakeProfitExitCount += sleeveSummary.TakeProfitExitCount
		summaryDto.ConflictedCandleCount += sleeveSummary.ConflictedCandleCount
		summaryDto.TotalTransactionCost = summaryDto.TotalTransactionCost.Add(sleeveSummary.TotalTransactionCost)
		for _, closedTradeDto := range sleeve.resultDto.ClosedTrades {
			closedTradeDto.Symbol = symbol
			closedTradeDtos = append(closedTradeDtos, closedTradeDto)
		}

		symbolResultDto := dto.PortfolioSymbolResultDto{
			Symbol: symbol, Weight: reportDto.Portfolio.Weights[symbolIndex], Summary: sleeveSummary}
		if accumulates {
			symbolResultDto.DcaBaselineComparison = sleeve.resultDto.DcaBaselineComparison
			depositDtos = append(depositDtos, sleeve.resultDto.Deposits...)
			orderDtos = append(orderDtos, sleeve.resultDto.Orders...)
		}
		reportDto.SymbolResults = append(reportDto.SymbolResults, symbolResultDto)

		correlations := make([]*float64, 0, len(portfolioResultDomain.sleeves))
		for otherIndex, otherSleeve := range portfolioResultDomain.sleeves {
			if otherIndex == symbolIndex {
				correlations = append(correlations, new(1.0))
				continue
			}
			correlations = append(correlations, sleeve.CorrelationWith(otherSleeve))
		}
		reportDto.CorrelationMatrix = append(reportDto.CorrelationMatrix, correlations)
	}
	reportDto.TotalTradeCount = summaryDto.PositionOpenCount

	// Trades are told in the order they closed, which is also the order a losing streak is counted in.
	slices.SortStableFunc(closedTradeDtos, func(one dto.ClosedTradeDto, other dto.ClosedTradeDto) int {
		return one.ExitTime.Compare(other.ExitTime)
	})
	outcomes := make([]vo.TradeOutcomeVo, 0, len(closedTradeDtos))
	winCount := 0
	for _, closedTradeDto := range closedTradeDtos {
		transactionCost := closedTradeDto.EntryCost.Add(closedTradeDto.ExitCost)
		outcomes = append(outcomes, vo.TradeOutcomeVo{
			NetProfit:       closedTradeDto.Profit,
			GrossProfit:     closedTradeDto.Profit.Add(transactionCost),
			TransactionCost: transactionCost,
			EntryTime:       closedTradeDto.EntryTime,
			ExitTime:        closedTradeDto.ExitTime,
		})
		if closedTradeDto.Profit.IsPositive() {
			winCount++
		}
	}
	summaryDto.BacktestTradeStatisticsDto = NewBacktestTradeStatisticsDomain(outcomes).ToDto()
	if len(closedTradeDtos) > 0 {
		winRate := float64(winCount) / float64(len(closedTradeDtos))
		summaryDto.WinRate = &winRate
	}

	depositedByOpenTime := make(map[int64]decimal.Decimal)
	for _, depositDto := range depositDtos {
		openTime := depositDto.Time.Unix()
		depositedByOpenTime[openTime] = depositedByOpenTime[openTime].Add(depositDto.Amount)
	}
	equityCurve := NewBacktestEquityCurveDomain(summaryDto.InitialCapital)
	ledger := NewCashFlowLedgerDomain()
	for _, equityPoint := range combinedEquity.Points() {
		equityCurve.Record(equityPoint.OpenTime, equityPoint.Equity)
		ledger.Record(equityPoint.OpenTime, depositedByOpenTime[equityPoint.OpenTime.Unix()], equityPoint.Equity)
	}
	buyAndHoldCurve := NewBacktestEquityCurveDomain(oneWhole)
	for _, equityPoint := range combinedBuyAndHold.Points() {
		buyAndHoldCurve.Record(equityPoint.OpenTime, equityPoint.Equity)
	}

	// Growth is read off the money itself, unless deposits would pass for growth.
	growthCurve := equityCurve
	if accumulates {
		growthCurve = ledger.unitValueCurve
	}
	summaryDto.FinalEquity = equityCurve.FinalEquity()
	summaryDto.TotalReturnRate = growthCurve.TotalReturnRate()
	summaryDto.MaximumDrawdown = growthCurve.MaximumDrawdown()
	summaryDto.BacktestRiskAdjustedReturnDto = growthCurve.RiskAdjustedReturnDto(
		portfolioResultDomain.sleeves[0].market.TradingDaysPerYear())
	buyAndHoldReturnRate, buyAndHoldDrawdown := buyAndHoldCurve.TotalReturnRate(), buyAndHoldCurve.MaximumDrawdown()
	excessReturn := summaryDto.TotalReturnRate - buyAndHoldReturnRate
	summaryDto.BacktestBuyAndHoldBenchmarkDto = dto.BacktestBuyAndHoldBenchmarkDto{
		BuyAndHoldTotalReturnRate: &buyAndHoldReturnRate,
		BuyAndHoldMaximumDrawdown: &buyAndHoldDrawdown,
		ExcessReturn:              &excessReturn,
	}

	equityPointDtos := equityCurve.PointDtos()
	resultDto := dto.BacktestResultDto{
		Symbol:             portfolio.JoinedSymbol(),
		Interval:           firstResultDto.Interval,
		StartTime:          equityPointDtos[0].OpenTime,
		EndTime:            equityPointDtos[len(equityPointDtos)-1].OpenTime,
		UsedCandleCount:    usedCandleCount,
		Summary:            summaryDto,
		ClosedTrades:       closedTradeDtos,
		EquityCurve:        equityPointDtos,
		FillTiming:         firstResultDto.FillTiming,
		PortfolioReportDto: &reportDto,
	}
	if !accumulates {
		return resultDto
	}

	// Every sleeve covers the same requested stretch, but one may be missing some of a month's candles.
	completeMonths := make([]vo.ReplayMonthVo, 0)
	for _, sleeve := range portfolioResultDomain.sleeves {
		for _, sleeveMonth := range sleeve.completeMonths {
			monthIndex := slices.IndexFunc(completeMonths, func(month vo.ReplayMonthVo) bool {
				return month.Month == sleeveMonth.Month
			})
			if monthIndex < 0 {
				completeMonths = append(completeMonths, sleeveMonth)
				continue
			}
			completeMonths[monthIndex] = completeMonths[monthIndex].Covering(sleeveMonth)
		}
	}
	slices.SortFunc(completeMonths, func(one vo.ReplayMonthVo, other vo.ReplayMonthVo) int {
		return one.FirstOpenTime.Compare(other.FirstOpenTime)
	})
	slices.SortStableFunc(depositDtos, func(one dto.DcaDepositDto, other dto.DcaDepositDto) int {
		return one.Time.Compare(other.Time)
	})
	slices.SortStableFunc(orderDtos, func(one dto.DcaOrderDto, other dto.DcaOrderDto) int {
		return one.Time.Compare(other.Time)
	})
	dcaReportDto := NewDcaPerformanceDomain(ledger, completeMonths, depositDtos, orderDtos).ToDto()
	// One average over shares of different symbols would mean nothing.
	for monthIndex := range dcaReportDto.MonthlyStats {
		dcaReportDto.MonthlyStats[monthIndex].AverageEntryPrice = decimal.NullDecimal{}
	}
	resultDto.DcaReportDto = &dcaReportDto

	return resultDto
}
