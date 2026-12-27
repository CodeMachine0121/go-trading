package backtest

import (
	"maps"
	"slices"
	"time"

	"github.com/shopspring/decimal"
)

// PortfolioCurvesDomain adds up every symbol's equity, and beside it what buying and holding the same shares would have made.
type PortfolioCurvesDomain struct {
	equity     *CombinedEquityCurveDomain
	buyAndHold *CombinedEquityCurveDomain
}

func NewPortfolioCurvesDomain() PortfolioCurvesDomain {
	return PortfolioCurvesDomain{equity: NewCombinedEquityCurveDomain(), buyAndHold: NewCombinedEquityCurveDomain()}
}

func (curvesDomain PortfolioCurvesDomain) Add(sleeve BacktestSleeveDomain, share decimal.Decimal) {
	curvesDomain.equity.Add(sleeve.resultDto.Summary.InitialCapital, sleeve.resultDto.EquityCurve, backtestUnitCapital)
	curvesDomain.buyAndHold.Add(backtestUnitCapital, sleeve.buyAndHoldPoints, share)
}

func (curvesDomain PortfolioCurvesDomain) Measured(
	initialCapital decimal.Decimal, accumulation *PortfolioAccumulationDomain,
) PortfolioPerformanceDomain {
	performance := PortfolioPerformanceDomain{
		equityCurve:     NewBacktestEquityCurveDomain(initialCapital),
		buyAndHoldCurve: NewBacktestEquityCurveDomain(backtestUnitCapital),
		ledger:          NewCashFlowLedgerDomain(),
	}
	depositedByOpenTime := accumulation.DepositedByOpenTime()
	for _, equityPoint := range curvesDomain.equity.Points() {
		performance.equityCurve.Record(equityPoint.OpenTime, equityPoint.Equity)
		performance.ledger.Record(
			equityPoint.OpenTime, depositedByOpenTime[equityPoint.OpenTime.Unix()], equityPoint.Equity)
	}
	for _, equityPoint := range curvesDomain.buyAndHold.Points() {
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
func (performanceDomain PortfolioPerformanceDomain) MeasuredOnto(
	summaryDto BacktestSummaryDto, tradingDaysPerYear int,
) BacktestSummaryDto {
	summaryDto.FinalEquity = performanceDomain.equityCurve.FinalEquity()
	summaryDto.TotalReturnRate = performanceDomain.growthCurve.TotalReturnRate()
	summaryDto.MaximumDrawdown = performanceDomain.growthCurve.MaximumDrawdown()
	summaryDto.BacktestRiskAdjustedReturnDto = performanceDomain.growthCurve.RiskAdjustedReturnDto(tradingDaysPerYear)

	buyAndHoldReturnRate := performanceDomain.buyAndHoldCurve.TotalReturnRate()
	buyAndHoldDrawdown := performanceDomain.buyAndHoldCurve.MaximumDrawdown()
	excessReturn := summaryDto.TotalReturnRate - buyAndHoldReturnRate
	summaryDto.BacktestBuyAndHoldBenchmarkDto = BacktestBuyAndHoldBenchmarkDto{
		BuyAndHoldTotalReturnRate: &buyAndHoldReturnRate,
		BuyAndHoldMaximumDrawdown: &buyAndHoldDrawdown,
		ExcessReturn:              &excessReturn,
	}

	return summaryDto
}

// CombinedEquityCurveDomain adds curves whose candles need not line up: it adds up changes, so a curve without a candle at some moment simply keeps its last value there.
type CombinedEquityCurveDomain struct {
	openingEquity decimal.Decimal
	// changesByOpenTime is keyed by Unix seconds.
	changesByOpenTime map[int64]decimal.Decimal
}

func NewCombinedEquityCurveDomain() *CombinedEquityCurveDomain {
	return &CombinedEquityCurveDomain{changesByOpenTime: make(map[int64]decimal.Decimal)}
}

// Add counts openingEquity until the curve's own first point.
func (combinedCurveDomain *CombinedEquityCurveDomain) Add(
	openingEquity decimal.Decimal, pointDtos []EquityPointDto, share decimal.Decimal,
) {
	combinedCurveDomain.openingEquity = combinedCurveDomain.openingEquity.Add(openingEquity.Mul(share))
	previousEquity := openingEquity
	for _, pointDto := range pointDtos {
		openTime := pointDto.OpenTime.Unix()
		combinedCurveDomain.changesByOpenTime[openTime] = combinedCurveDomain.changesByOpenTime[openTime].
			Add(pointDto.Equity.Sub(previousEquity).Mul(share))
		previousEquity = pointDto.Equity
	}
}

// Points holds one point per moment any curve has one, oldest first.
func (combinedCurveDomain *CombinedEquityCurveDomain) Points() []EquityPointVo {
	points := make([]EquityPointVo, 0, len(combinedCurveDomain.changesByOpenTime))
	equity := combinedCurveDomain.openingEquity
	for _, openTime := range slices.Sorted(maps.Keys(combinedCurveDomain.changesByOpenTime)) {
		equity = equity.Add(combinedCurveDomain.changesByOpenTime[openTime])
		points = append(points, EquityPointVo{OpenTime: time.Unix(openTime, 0).UTC(), Equity: equity})
	}

	return points
}
