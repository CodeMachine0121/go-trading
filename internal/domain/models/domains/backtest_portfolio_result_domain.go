package domains

import (
	"slices"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
)

// BacktestPortfolioResultDomain merges every symbol's finished replay into one report, measured as if it had been one account.
type BacktestPortfolioResultDomain struct {
	portfolio BacktestPortfolioDomain
	sleeves   []BacktestSleeveDomain
}

// NewBacktestPortfolioResultDomain expects one finished sleeve per symbol, in the portfolio's order.
func NewBacktestPortfolioResultDomain(
	portfolio BacktestPortfolioDomain, sleeves []BacktestSleeveDomain,
) BacktestPortfolioResultDomain {
	return BacktestPortfolioResultDomain{portfolio: portfolio, sleeves: sleeves}
}

func (portfolioResultDomain BacktestPortfolioResultDomain) ToDto() backtest.BacktestResultDto {
	portfolio := portfolioResultDomain.portfolio
	firstResultDto := portfolioResultDomain.sleeves[0].resultDto
	accumulates := firstResultDto.DcaReportDto != nil
	summaryDto := backtest.BacktestSummaryDto{}
	reportDto := backtest.PortfolioReportDto{
		Portfolio: backtest.BacktestPortfolioDto{Symbols: portfolio.symbols, Weights: portfolio.request.Portfolio.Weights},
	}
	usedCandleCount := 0
	trades, months := NewPortfolioTradesDomain(), NewPortfolioMonthsDomain()
	depositDtos, orderDtos := make([]backtest.DcaDepositDto, 0), make([]backtest.DcaOrderDto, 0)
	combinedEquity, combinedBuyAndHold := NewCombinedEquityCurveDomain(), NewCombinedEquityCurveDomain()
	for symbolIndex, sleeve := range portfolioResultDomain.sleeves {
		symbol, sleeveSummary := portfolio.symbols[symbolIndex], sleeve.resultDto.Summary
		combinedEquity.Add(sleeveSummary.InitialCapital, sleeve.resultDto.EquityCurve, backtestUnitCapital)
		combinedBuyAndHold.Add(backtestUnitCapital, sleeve.buyAndHoldPoints, portfolio.shares[symbolIndex])

		usedCandleCount += sleeve.resultDto.UsedCandleCount
		summaryDto.InitialCapital = summaryDto.InitialCapital.Add(sleeveSummary.InitialCapital)
		summaryDto.PositionOpenCount += sleeveSummary.PositionOpenCount
		summaryDto.StopLossExitCount += sleeveSummary.StopLossExitCount
		summaryDto.TakeProfitExitCount += sleeveSummary.TakeProfitExitCount
		summaryDto.ConflictedCandleCount += sleeveSummary.ConflictedCandleCount
		summaryDto.TotalTransactionCost = summaryDto.TotalTransactionCost.Add(sleeveSummary.TotalTransactionCost)
		trades.Add(symbol, sleeve.resultDto.ClosedTrades)
		months.Add(sleeve.completeMonths)

		symbolResultDto := backtest.PortfolioSymbolResultDto{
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

	summaryDto.WinRate = trades.WinRate()
	summaryDto.BacktestTradeStatisticsDto = trades.StatisticsDto()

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
	buyAndHoldCurve := NewBacktestEquityCurveDomain(backtestUnitCapital)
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
	summaryDto.BacktestBuyAndHoldBenchmarkDto = backtest.BacktestBuyAndHoldBenchmarkDto{
		BuyAndHoldTotalReturnRate: &buyAndHoldReturnRate,
		BuyAndHoldMaximumDrawdown: &buyAndHoldDrawdown,
		ExcessReturn:              &excessReturn,
	}

	equityPointDtos := equityCurve.PointDtos()
	resultDto := backtest.BacktestResultDto{
		Symbol:             portfolio.JoinedSymbol(),
		Interval:           firstResultDto.Interval,
		StartTime:          equityPointDtos[0].OpenTime,
		EndTime:            equityPointDtos[len(equityPointDtos)-1].OpenTime,
		UsedCandleCount:    usedCandleCount,
		Summary:            summaryDto,
		ClosedTrades:       trades.ToDtos(),
		EquityCurve:        equityPointDtos,
		FillTiming:         firstResultDto.FillTiming,
		PortfolioReportDto: &reportDto,
	}
	if !accumulates {
		return resultDto
	}

	slices.SortStableFunc(depositDtos, func(one backtest.DcaDepositDto, other backtest.DcaDepositDto) int {
		return one.Time.Compare(other.Time)
	})
	slices.SortStableFunc(orderDtos, func(one backtest.DcaOrderDto, other backtest.DcaOrderDto) int {
		return one.Time.Compare(other.Time)
	})
	dcaReportDto := NewDcaPerformanceDomain(ledger, months.Months(), depositDtos, orderDtos).ToDto()
	// One average over shares of different symbols would mean nothing.
	for monthIndex := range dcaReportDto.MonthlyStats {
		dcaReportDto.MonthlyStats[monthIndex].AverageEntryPrice = decimal.NullDecimal{}
	}
	resultDto.DcaReportDto = &dcaReportDto

	return resultDto
}
