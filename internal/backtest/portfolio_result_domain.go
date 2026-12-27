package backtest

import (
	"slices"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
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

func (portfolioResultDomain BacktestPortfolioResultDomain) ToDto() BacktestResultDto {
	portfolio := portfolioResultDomain.portfolio
	reportDto := PortfolioReportDto{
		Portfolio: BacktestPortfolioDto{Symbols: portfolio.symbols, Weights: portfolio.request.Portfolio.Weights},
	}
	totals, trades := NewPortfolioTotalsDomain(), NewPortfolioTradesDomain()
	accumulation, curves := NewPortfolioAccumulationDomain(), NewPortfolioCurvesDomain()
	for symbolIndex, sleeve := range portfolioResultDomain.sleeves {
		symbol := portfolio.symbols[symbolIndex]
		totals.Add(sleeve.resultDto)
		trades.Add(symbol, sleeve.resultDto.ClosedTrades)
		accumulation.Add(sleeve)
		curves.Add(sleeve, portfolio.shares[symbolIndex])
		reportDto.SymbolResults = append(reportDto.SymbolResults,
			sleeve.ToPortfolioSymbolResultDto(symbol, reportDto.Portfolio.Weights[symbolIndex]))
		reportDto.CorrelationMatrix = append(reportDto.CorrelationMatrix,
			sleeve.CorrelationsWith(portfolioResultDomain.sleeves, symbolIndex))
	}

	performance := curves.Measured(totals.InitialCapital(), accumulation)
	summaryDto := performance.MeasuredOnto(
		totals.SummaryDto(), portfolioResultDomain.sleeves[0].market.TradingDaysPerYear())
	summaryDto.WinRate = trades.WinRate()
	summaryDto.BacktestTradeStatisticsDto = trades.StatisticsDto()
	reportDto.TotalTradeCount = summaryDto.PositionOpenCount

	firstResultDto := portfolioResultDomain.sleeves[0].resultDto
	equityPointDtos := performance.equityCurve.PointDtos()

	return BacktestResultDto{
		Symbol:             portfolio.JoinedSymbol(),
		Interval:           firstResultDto.Interval,
		StartTime:          equityPointDtos[0].OpenTime,
		EndTime:            equityPointDtos[len(equityPointDtos)-1].OpenTime,
		UsedCandleCount:    totals.UsedCandleCount(),
		Summary:            summaryDto,
		ClosedTrades:       trades.ToDtos(),
		EquityCurve:        equityPointDtos,
		FillTiming:         firstResultDto.FillTiming,
		DcaReportDto:       accumulation.ReportDtoOver(performance.ledger),
		PortfolioReportDto: &reportDto,
	}
}

// PortfolioTotalsDomain adds up what is simply the sum of every symbol's own figure.
type PortfolioTotalsDomain struct {
	usedCandleCount int
	summaryDto      BacktestSummaryDto
}

func NewPortfolioTotalsDomain() *PortfolioTotalsDomain {
	return &PortfolioTotalsDomain{}
}

func (totalsDomain *PortfolioTotalsDomain) Add(resultDto BacktestResultDto) {
	totalsDomain.usedCandleCount += resultDto.UsedCandleCount
	totalsDomain.summaryDto.InitialCapital = totalsDomain.summaryDto.InitialCapital.Add(resultDto.Summary.InitialCapital)
	totalsDomain.summaryDto.PositionOpenCount += resultDto.Summary.PositionOpenCount
	totalsDomain.summaryDto.StopLossExitCount += resultDto.Summary.StopLossExitCount
	totalsDomain.summaryDto.TakeProfitExitCount += resultDto.Summary.TakeProfitExitCount
	totalsDomain.summaryDto.ConflictedCandleCount += resultDto.Summary.ConflictedCandleCount
	totalsDomain.summaryDto.TotalTransactionCost = totalsDomain.summaryDto.TotalTransactionCost.Add(
		resultDto.Summary.TotalTransactionCost)
}

func (totalsDomain *PortfolioTotalsDomain) UsedCandleCount() int {
	return totalsDomain.usedCandleCount
}

func (totalsDomain *PortfolioTotalsDomain) InitialCapital() decimal.Decimal {
	return totalsDomain.summaryDto.InitialCapital
}

// SummaryDto leaves every figure that is not a sum empty.
func (totalsDomain *PortfolioTotalsDomain) SummaryDto() BacktestSummaryDto {
	return totalsDomain.summaryDto
}

// PortfolioAccumulationDomain gathers every symbol's deposits, purchases and whole months; it stays empty unless the replays accumulated.
type PortfolioAccumulationDomain struct {
	accumulates bool
	depositDtos []DcaDepositDto
	orderDtos   []DcaOrderDto
	months      *PortfolioMonthsDomain
}

func NewPortfolioAccumulationDomain() *PortfolioAccumulationDomain {
	return &PortfolioAccumulationDomain{
		depositDtos: make([]DcaDepositDto, 0), orderDtos: make([]DcaOrderDto, 0), months: NewPortfolioMonthsDomain(),
	}
}

func (accumulationDomain *PortfolioAccumulationDomain) Add(sleeve BacktestSleeveDomain) {
	if sleeve.resultDto.DcaReportDto == nil {
		return
	}

	accumulationDomain.accumulates = true
	accumulationDomain.depositDtos = append(accumulationDomain.depositDtos, sleeve.resultDto.Deposits...)
	accumulationDomain.orderDtos = append(accumulationDomain.orderDtos, sleeve.resultDto.Orders...)
	accumulationDomain.months.Add(sleeve.completeMonths)
}

func (accumulationDomain *PortfolioAccumulationDomain) Accumulates() bool {
	return accumulationDomain.accumulates
}

// DepositedByOpenTime is keyed by Unix seconds.
func (accumulationDomain *PortfolioAccumulationDomain) DepositedByOpenTime() map[int64]decimal.Decimal {
	depositedByOpenTime := make(map[int64]decimal.Decimal)
	for _, depositDto := range accumulationDomain.depositDtos {
		openTime := depositDto.Time.Unix()
		depositedByOpenTime[openTime] = depositedByOpenTime[openTime].Add(depositDto.Amount)
	}

	return depositedByOpenTime
}

// ReportDtoOver is nil unless the replays accumulated.
func (accumulationDomain *PortfolioAccumulationDomain) ReportDtoOver(ledger *CashFlowLedgerDomain) *DcaReportDto {
	if !accumulationDomain.accumulates {
		return nil
	}

	slices.SortStableFunc(accumulationDomain.depositDtos, func(one DcaDepositDto, other DcaDepositDto) int {
		return one.Time.Compare(other.Time)
	})
	slices.SortStableFunc(accumulationDomain.orderDtos, func(one DcaOrderDto, other DcaOrderDto) int {
		return one.Time.Compare(other.Time)
	})
	dcaReportDto := NewDcaPerformanceDomain(ledger, accumulationDomain.months.Months(),
		accumulationDomain.depositDtos, accumulationDomain.orderDtos).ToDto()
	// One average over shares of different symbols would mean nothing.
	for monthIndex := range dcaReportDto.MonthlyStats {
		dcaReportDto.MonthlyStats[monthIndex].AverageEntryPrice = decimal.NullDecimal{}
	}

	return &dcaReportDto
}

// PortfolioMonthsDomain joins the complete months of every symbol: all cover the same requested stretch, but one may be missing some of a month's candles.
type PortfolioMonthsDomain struct {
	months []ReplayMonthVo
}

func NewPortfolioMonthsDomain() *PortfolioMonthsDomain {
	return &PortfolioMonthsDomain{months: make([]ReplayMonthVo, 0)}
}

func (monthsDomain *PortfolioMonthsDomain) Add(symbolMonths []ReplayMonthVo) {
	for _, symbolMonth := range symbolMonths {
		monthIndex := slices.IndexFunc(monthsDomain.months, func(month ReplayMonthVo) bool {
			return month.Month == symbolMonth.Month
		})
		if monthIndex < 0 {
			monthsDomain.months = append(monthsDomain.months, symbolMonth)
			continue
		}
		monthsDomain.months[monthIndex] = monthsDomain.months[monthIndex].Covering(symbolMonth)
	}
	slices.SortFunc(monthsDomain.months, func(one ReplayMonthVo, other ReplayMonthVo) int {
		return one.FirstOpenTime.Compare(other.FirstOpenTime)
	})
}

// Months are oldest first.
func (monthsDomain *PortfolioMonthsDomain) Months() []ReplayMonthVo {
	return monthsDomain.months
}

// PortfolioTradesDomain gathers the closed trades of every symbol and measures them as one account's, in the order they closed, which is also the order a losing streak is counted in.
type PortfolioTradesDomain struct {
	closedTradeDtos []position.ClosedTradeDto
}

func NewPortfolioTradesDomain() *PortfolioTradesDomain {
	return &PortfolioTradesDomain{closedTradeDtos: make([]position.ClosedTradeDto, 0)}
}

func (tradesDomain *PortfolioTradesDomain) Add(symbol string, closedTradeDtos []position.ClosedTradeDto) {
	for _, closedTradeDto := range closedTradeDtos {
		closedTradeDto.Symbol = symbol
		tradesDomain.closedTradeDtos = append(tradesDomain.closedTradeDtos, closedTradeDto)
	}
	slices.SortStableFunc(tradesDomain.closedTradeDtos, func(one position.ClosedTradeDto, other position.ClosedTradeDto) int {
		return one.ExitTime.Compare(other.ExitTime)
	})
}

func (tradesDomain *PortfolioTradesDomain) ToDtos() []position.ClosedTradeDto {
	return tradesDomain.closedTradeDtos
}

// WinRate is nil when nothing has closed, so it is not read as losing every time.
func (tradesDomain *PortfolioTradesDomain) WinRate() *float64 {
	if len(tradesDomain.closedTradeDtos) == 0 {
		return nil
	}

	winCount := 0
	for _, closedTradeDto := range tradesDomain.closedTradeDtos {
		if closedTradeDto.Profit.IsPositive() {
			winCount++
		}
	}
	winRate := float64(winCount) / float64(len(tradesDomain.closedTradeDtos))

	return &winRate
}

func (tradesDomain *PortfolioTradesDomain) StatisticsDto() BacktestTradeStatisticsDto {
	outcomes := make([]position.TradeOutcomeVo, 0, len(tradesDomain.closedTradeDtos))
	for _, closedTradeDto := range tradesDomain.closedTradeDtos {
		transactionCost := closedTradeDto.EntryCost.Add(closedTradeDto.ExitCost)
		outcomes = append(outcomes, position.TradeOutcomeVo{
			NetProfit:       closedTradeDto.Profit,
			GrossProfit:     closedTradeDto.Profit.Add(transactionCost),
			TransactionCost: transactionCost,
			EntryTime:       closedTradeDto.EntryTime,
			ExitTime:        closedTradeDto.ExitTime,
		})
	}

	return NewBacktestTradeStatisticsDomain(outcomes).ToDto()
}
