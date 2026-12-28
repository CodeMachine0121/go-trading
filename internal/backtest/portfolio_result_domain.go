package backtest

import (
	"slices"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

// BacktestPortfolioResultDomain merges every symbol's finished replay into one report, measured as if it had been one
// account.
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

func (b BacktestPortfolioResultDomain) ToDto() BacktestResultDto {
	portfolio := b.portfolio
	reportDto := PortfolioReportDto{
		Portfolio: BacktestPortfolioDto{Symbols: portfolio.symbols, Weights: portfolio.request.Portfolio.Weights},
	}
	totals, trades := NewPortfolioTotalsDomain(), NewPortfolioTradesDomain()
	accumulation, curves := NewPortfolioAccumulationDomain(), NewPortfolioCurvesDomain()
	for symbolIndex, sleeve := range b.sleeves {
		symbol := portfolio.symbols[symbolIndex]
		totals.Add(sleeve.resultDto)
		trades.Add(symbol, sleeve.resultDto.ClosedTrades)
		accumulation.Add(sleeve)
		curves.Add(sleeve, portfolio.shares[symbolIndex])
		reportDto.SymbolResults = append(reportDto.SymbolResults,
			sleeve.ToPortfolioSymbolResultDto(symbol, reportDto.Portfolio.Weights[symbolIndex]))
		reportDto.CorrelationMatrix = append(reportDto.CorrelationMatrix,
			sleeve.CorrelationsWith(b.sleeves, symbolIndex))
	}

	performance := curves.Measured(totals.InitialCapital(), accumulation)
	summaryDto := performance.MeasuredOnto(
		totals.SummaryDto(), b.sleeves[0].market.TradingDaysPerYear())
	summaryDto.WinRate = trades.WinRate()
	summaryDto.BacktestTradeStatisticsDto = trades.StatisticsDto()
	reportDto.TotalTradeCount = summaryDto.PositionOpenCount

	firstResultDto := b.sleeves[0].resultDto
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

func (p *PortfolioTotalsDomain) Add(resultDto BacktestResultDto) {
	p.usedCandleCount += resultDto.UsedCandleCount
	p.summaryDto.InitialCapital = p.summaryDto.InitialCapital.Add(resultDto.Summary.InitialCapital)
	p.summaryDto.PositionOpenCount += resultDto.Summary.PositionOpenCount
	p.summaryDto.StopLossExitCount += resultDto.Summary.StopLossExitCount
	p.summaryDto.TakeProfitExitCount += resultDto.Summary.TakeProfitExitCount
	p.summaryDto.ConflictedCandleCount += resultDto.Summary.ConflictedCandleCount
	p.summaryDto.TotalTransactionCost = p.summaryDto.TotalTransactionCost.Add(
		resultDto.Summary.TotalTransactionCost)
}

func (p *PortfolioTotalsDomain) UsedCandleCount() int {
	return p.usedCandleCount
}

func (p *PortfolioTotalsDomain) InitialCapital() decimal.Decimal {
	return p.summaryDto.InitialCapital
}

// SummaryDto leaves every figure that is not a sum empty.
func (p *PortfolioTotalsDomain) SummaryDto() BacktestSummaryDto {
	return p.summaryDto
}

// PortfolioAccumulationDomain gathers every symbol's deposits, purchases and whole months; it stays empty unless the
// replays accumulated.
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

func (p *PortfolioAccumulationDomain) Add(sleeve BacktestSleeveDomain) {
	if sleeve.resultDto.DcaReportDto == nil {
		return
	}

	p.accumulates = true
	p.depositDtos = append(p.depositDtos, sleeve.resultDto.Deposits...)
	p.orderDtos = append(p.orderDtos, sleeve.resultDto.Orders...)
	p.months.Add(sleeve.completeMonths)
}

func (p *PortfolioAccumulationDomain) Accumulates() bool {
	return p.accumulates
}

// DepositedByOpenTime is keyed by Unix seconds.
func (p *PortfolioAccumulationDomain) DepositedByOpenTime() map[int64]decimal.Decimal {
	depositedByOpenTime := make(map[int64]decimal.Decimal)
	for _, depositDto := range p.depositDtos {
		openTime := depositDto.Time.Unix()
		depositedByOpenTime[openTime] = depositedByOpenTime[openTime].Add(depositDto.Amount)
	}

	return depositedByOpenTime
}

// ReportDtoOver is nil unless the replays accumulated.
func (p *PortfolioAccumulationDomain) ReportDtoOver(ledger *CashFlowLedgerDomain) *DcaReportDto {
	if !p.accumulates {
		return nil
	}

	slices.SortStableFunc(p.depositDtos, func(one DcaDepositDto, other DcaDepositDto) int {
		return one.Time.Compare(other.Time)
	})
	slices.SortStableFunc(p.orderDtos, func(one DcaOrderDto, other DcaOrderDto) int {
		return one.Time.Compare(other.Time)
	})
	dcaReportDto := NewDcaPerformanceDomain(ledger, p.months.Months(),
		p.depositDtos, p.orderDtos).ToDto()
	// One average over shares of different symbols would mean nothing.
	for monthIndex := range dcaReportDto.MonthlyStats {
		dcaReportDto.MonthlyStats[monthIndex].AverageEntryPrice = decimal.NullDecimal{}
	}

	return &dcaReportDto
}

// PortfolioMonthsDomain joins the complete months of every symbol: all cover the same requested stretch, but one may be
// missing some of a month's candles.
type PortfolioMonthsDomain struct {
	months []ReplayMonthVo
}

func NewPortfolioMonthsDomain() *PortfolioMonthsDomain {
	return &PortfolioMonthsDomain{months: make([]ReplayMonthVo, 0)}
}

func (p *PortfolioMonthsDomain) Add(symbolMonths []ReplayMonthVo) {
	for _, symbolMonth := range symbolMonths {
		monthIndex := slices.IndexFunc(p.months, func(month ReplayMonthVo) bool {
			return month.Month == symbolMonth.Month
		})
		if monthIndex < 0 {
			p.months = append(p.months, symbolMonth)
			continue
		}
		p.months[monthIndex] = p.months[monthIndex].Covering(symbolMonth)
	}
	slices.SortFunc(p.months, func(one ReplayMonthVo, other ReplayMonthVo) int {
		return one.FirstOpenTime.Compare(other.FirstOpenTime)
	})
}

// Months are oldest first.
func (p *PortfolioMonthsDomain) Months() []ReplayMonthVo {
	return p.months
}

// PortfolioTradesDomain gathers the closed trades of every symbol and measures them as one account's, in the order they
// closed, which is also the order a losing streak is counted in.
type PortfolioTradesDomain struct {
	closedTradeDtos []position.ClosedTradeDto
}

func NewPortfolioTradesDomain() *PortfolioTradesDomain {
	return &PortfolioTradesDomain{closedTradeDtos: make([]position.ClosedTradeDto, 0)}
}

func (p *PortfolioTradesDomain) Add(symbol string, closedTradeDtos []position.ClosedTradeDto) {
	for _, closedTradeDto := range closedTradeDtos {
		closedTradeDto.Symbol = symbol
		p.closedTradeDtos = append(p.closedTradeDtos, closedTradeDto)
	}
	slices.SortStableFunc(p.closedTradeDtos, func(one position.ClosedTradeDto, other position.ClosedTradeDto) int {
		return one.ExitTime.Compare(other.ExitTime)
	})
}

func (p *PortfolioTradesDomain) ToDtos() []position.ClosedTradeDto {
	return p.closedTradeDtos
}

// WinRate is nil when nothing has closed, so it is not read as losing every time.
func (p *PortfolioTradesDomain) WinRate() *float64 {
	if len(p.closedTradeDtos) == 0 {
		return nil
	}

	winCount := 0
	for _, closedTradeDto := range p.closedTradeDtos {
		if closedTradeDto.Profit.IsPositive() {
			winCount++
		}
	}
	winRate := float64(winCount) / float64(len(p.closedTradeDtos))

	return &winRate
}

func (p *PortfolioTradesDomain) StatisticsDto() BacktestTradeStatisticsDto {
	outcomes := make([]position.TradeOutcomeVo, 0, len(p.closedTradeDtos))
	for _, closedTradeDto := range p.closedTradeDtos {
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
