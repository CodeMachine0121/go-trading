package backtest

import (
	"maps"
	"slices"
	"time"

	"github.com/shopspring/decimal"
)

// PortfolioCurvesDomain adds up every symbol's equity, and beside it what buying and holding the same shares would have
// made.
type PortfolioCurvesDomain struct {
	equity     *CombinedEquityCurveDomain
	buyAndHold *CombinedEquityCurveDomain
}

func NewPortfolioCurvesDomain() PortfolioCurvesDomain {
	return PortfolioCurvesDomain{equity: NewCombinedEquityCurveDomain(), buyAndHold: NewCombinedEquityCurveDomain()}
}

func (p PortfolioCurvesDomain) Add(sleeve BacktestSleeveDomain, share decimal.Decimal) {
	p.equity.Add(sleeve.resultDto.Summary.InitialCapital, sleeve.resultDto.EquityCurve, backtestUnitCapital)
	p.buyAndHold.Add(backtestUnitCapital, sleeve.buyAndHoldPoints, share)
}

func (p PortfolioCurvesDomain) Measured(
	initialCapital decimal.Decimal, accumulation *PortfolioAccumulationDomain,
) PortfolioPerformanceDomain {
	performance := PortfolioPerformanceDomain{
		equityCurve:     NewBacktestEquityCurveDomain(initialCapital),
		buyAndHoldCurve: NewBacktestEquityCurveDomain(backtestUnitCapital),
		ledger:          NewCashFlowLedgerDomain(),
	}
	depositedByOpenTime := accumulation.DepositedByOpenTime()
	for _, equityPoint := range p.equity.Points() {
		performance.equityCurve.Record(equityPoint.OpenTime, equityPoint.Equity)
		performance.ledger.Record(
			equityPoint.OpenTime, depositedByOpenTime[equityPoint.OpenTime.Unix()], equityPoint.Equity)
	}
	for _, equityPoint := range p.buyAndHold.Points() {
		performance.buyAndHoldCurve.Record(equityPoint.OpenTime, equityPoint.Equity)
	}

	performance.growthCurve = performance.equityCurve
	if accumulation.Accumulates() {
		performance.growthCurve = performance.ledger.unitValueCurve
	}

	return performance
}

// PortfolioPerformanceDomain is how the portfolio did as one account.
type PortfolioPerformanceDomain struct {
	equityCurve     *BacktestEquityCurveDomain
	buyAndHoldCurve *BacktestEquityCurveDomain
	ledger          *CashFlowLedgerDomain
	// growthCurve is the money itself, unless deposits would pass for growth.
	growthCurve *BacktestEquityCurveDomain
}

// MeasuredOnto fills in the figures read off the curves.
func (p PortfolioPerformanceDomain) MeasuredOnto(
	summaryDto BacktestSummaryDto, tradingDaysPerYear int,
) BacktestSummaryDto {
	summaryDto.FinalEquity = p.equityCurve.FinalEquity()
	summaryDto.TotalReturnRate = p.growthCurve.TotalReturnRate()
	summaryDto.MaximumDrawdown = p.growthCurve.MaximumDrawdown()
	summaryDto.BacktestRiskAdjustedReturnDto = p.growthCurve.RiskAdjustedReturnDto(tradingDaysPerYear)

	buyAndHoldReturnRate := p.buyAndHoldCurve.TotalReturnRate()
	buyAndHoldDrawdown := p.buyAndHoldCurve.MaximumDrawdown()
	excessReturn := summaryDto.TotalReturnRate - buyAndHoldReturnRate
	summaryDto.BacktestBuyAndHoldBenchmarkDto = BacktestBuyAndHoldBenchmarkDto{
		BuyAndHoldTotalReturnRate: &buyAndHoldReturnRate,
		BuyAndHoldMaximumDrawdown: &buyAndHoldDrawdown,
		ExcessReturn:              &excessReturn,
	}

	return summaryDto
}

// CombinedEquityCurveDomain adds curves whose candles need not line up: it adds up changes, so a curve without a candle
// at some moment simply keeps its last value there.
type CombinedEquityCurveDomain struct {
	openingEquity decimal.Decimal
	// changesByOpenTime is keyed by Unix seconds.
	changesByOpenTime map[int64]decimal.Decimal
}

func NewCombinedEquityCurveDomain() *CombinedEquityCurveDomain {
	return &CombinedEquityCurveDomain{changesByOpenTime: make(map[int64]decimal.Decimal)}
}

// Add counts openingEquity until the curve's own first point.
func (c *CombinedEquityCurveDomain) Add(
	openingEquity decimal.Decimal, pointDtos []EquityPointDto, share decimal.Decimal,
) {
	c.openingEquity = c.openingEquity.Add(openingEquity.Mul(share))
	previousEquity := openingEquity
	for _, pointDto := range pointDtos {
		openTime := pointDto.OpenTime.Unix()
		c.changesByOpenTime[openTime] = c.changesByOpenTime[openTime].
			Add(pointDto.Equity.Sub(previousEquity).Mul(share))
		previousEquity = pointDto.Equity
	}
}

// Points holds one point per moment any curve has one, oldest first.
func (c *CombinedEquityCurveDomain) Points() []EquityPointVo {
	points := make([]EquityPointVo, 0, len(c.changesByOpenTime))
	equity := c.openingEquity
	for _, openTime := range slices.Sorted(maps.Keys(c.changesByOpenTime)) {
		equity = equity.Add(c.changesByOpenTime[openTime])
		points = append(points, EquityPointVo{OpenTime: time.Unix(openTime, 0).UTC(), Equity: equity})
	}

	return points
}
