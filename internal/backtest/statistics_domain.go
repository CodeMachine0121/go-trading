package backtest

import (
	"math"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// BacktestBuyAndHoldDomain is the summary's benchmark: it stakes everything long at the first fill the replay offers, holds to the end, and values each bar at its close.
// It ignores sizing, trading mode, leverage, funding and liquidation; only the entry cost and the replay's slippage apply, and the pending exit cost is not deducted.
type BacktestBuyAndHoldDomain struct {
	initialCapital   decimal.Decimal
	transactionCosts position.BacktestTransactionCostsDomain
	slippage         position.BacktestSlippageDomain
	isHolding        bool
	// remainingCash is the whole capital until the buy, then only what the truncated stake left over.
	remainingCash decimal.Decimal
	stake         decimal.Decimal
	entryPrice    decimal.Decimal
	equityCurve   *BacktestEquityCurveDomain
}

// NewBacktestBuyAndHoldDomain takes the entry cost and slippage of the replay's own position terms; a contract's entry cost is not scaled by leverage.
func NewBacktestBuyAndHoldDomain(
	initialCapital decimal.Decimal,
	transactionCosts position.BacktestTransactionCostsDomain,
	slippage position.BacktestSlippageDomain,
) *BacktestBuyAndHoldDomain {
	return &BacktestBuyAndHoldDomain{
		initialCapital:   initialCapital,
		transactionCosts: transactionCosts,
		slippage:         slippage,
		remainingCash:    initialCapital,
		equityCurve:      NewBacktestEquityCurveDomain(initialCapital),
	}
}

// FillAt is called beside every strategy fill; only the first one with a positive price buys, so the benchmark can never see a price before the strategy does.
func (backtestBuyAndHoldDomain *BacktestBuyAndHoldDomain) FillAt(fillPrice decimal.Decimal) {
	if backtestBuyAndHoldDomain.isHolding {
		return
	}

	entryPrice := backtestBuyAndHoldDomain.slippage.BuyingAt(fillPrice)
	if !entryPrice.IsPositive() {
		return
	}

	stake := backtestBuyAndHoldDomain.transactionCosts.MaximumStakeFrom(
		backtestBuyAndHoldDomain.initialCapital)
	backtestBuyAndHoldDomain.entryPrice = entryPrice
	backtestBuyAndHoldDomain.stake = stake
	backtestBuyAndHoldDomain.remainingCash = backtestBuyAndHoldDomain.initialCapital.
		Sub(stake).
		Sub(backtestBuyAndHoldDomain.transactionCosts.EntryCostFor(stake))
	backtestBuyAndHoldDomain.isHolding = true
}

// Record values the stake as stake × close ÷ entry price rather than through a unit count, so 100 → 120 is exactly +20%; for one-times-leveraged contracts this is the same value.
func (backtestBuyAndHoldDomain *BacktestBuyAndHoldDomain) Record(
	candleTime time.Time, closePrice decimal.Decimal,
) {
	equity := backtestBuyAndHoldDomain.remainingCash
	if backtestBuyAndHoldDomain.isHolding {
		equity = equity.Add(backtestBuyAndHoldDomain.stake.Mul(closePrice).
			Div(backtestBuyAndHoldDomain.entryPrice))
	}

	backtestBuyAndHoldDomain.equityCurve.Record(candleTime, equity)
}

// ToDto subtracts final equities in decimal before converting, so a tie is exactly zero rather than a float residue.
func (backtestBuyAndHoldDomain *BacktestBuyAndHoldDomain) ToDto(
	strategyFinalEquity decimal.Decimal,
) BacktestBuyAndHoldBenchmarkDto {
	totalReturnRate := backtestBuyAndHoldDomain.equityCurve.TotalReturnRate()
	maximumDrawdown := backtestBuyAndHoldDomain.equityCurve.MaximumDrawdown()
	excessReturn := 0.0
	if backtestBuyAndHoldDomain.initialCapital.IsPositive() {
		excessReturn, _ = strategyFinalEquity.
			Sub(backtestBuyAndHoldDomain.equityCurve.FinalEquity()).
			Div(backtestBuyAndHoldDomain.initialCapital).Float64()
	}

	return BacktestBuyAndHoldBenchmarkDto{
		BuyAndHoldTotalReturnRate: &totalReturnRate,
		BuyAndHoldMaximumDrawdown: &maximumDrawdown,
		ExcessReturn:              &excessReturn,
	}
}

// BacktestEquityCurveDomain records equity per replayed candle and tracks the maximum drawdown incrementally, since it depends on point order.
type BacktestEquityCurveDomain struct {
	initialCapital decimal.Decimal
	points         []EquityPointVo
	// peakEquity starts at the initial capital so a replay that only falls still reports its drawdown.
	peakEquity      decimal.Decimal
	maximumDrawdown float64
}

func NewBacktestEquityCurveDomain(initialCapital decimal.Decimal) *BacktestEquityCurveDomain {
	return &BacktestEquityCurveDomain{
		initialCapital: initialCapital,
		points:         make([]EquityPointVo, 0),
		peakEquity:     initialCapital,
	}
}

// Record is called exactly once per replayed candle, keeping the curve aligned with the candles.
func (backtestEquityCurveDomain *BacktestEquityCurveDomain) Record(
	candleTime time.Time, equity decimal.Decimal,
) {
	backtestEquityCurveDomain.points = append(
		backtestEquityCurveDomain.points,
		EquityPointVo{OpenTime: candleTime, Equity: equity})

	if equity.GreaterThan(backtestEquityCurveDomain.peakEquity) {
		backtestEquityCurveDomain.peakEquity = equity
	}

	// A non-positive peak has no meaningful drawdown.
	if !backtestEquityCurveDomain.peakEquity.IsPositive() {
		return
	}

	drawdown, _ := backtestEquityCurveDomain.peakEquity.Sub(equity).
		Div(backtestEquityCurveDomain.peakEquity).Float64()
	backtestEquityCurveDomain.maximumDrawdown = max(
		backtestEquityCurveDomain.maximumDrawdown, drawdown)
}

func (backtestEquityCurveDomain *BacktestEquityCurveDomain) PointDtos() []EquityPointDto {
	equityPointDtos := make([]EquityPointDto, 0, len(backtestEquityCurveDomain.points))
	for _, equityPoint := range backtestEquityCurveDomain.points {
		equityPointDtos = append(equityPointDtos, equityPoint.ToDto())
	}

	return equityPointDtos
}

func (backtestEquityCurveDomain *BacktestEquityCurveDomain) MaximumDrawdown() float64 {
	return backtestEquityCurveDomain.maximumDrawdown
}

// FinalEquity is the initial capital when nothing was recorded.
func (backtestEquityCurveDomain *BacktestEquityCurveDomain) FinalEquity() decimal.Decimal {
	if len(backtestEquityCurveDomain.points) == 0 {
		return backtestEquityCurveDomain.initialCapital
	}

	return backtestEquityCurveDomain.points[len(backtestEquityCurveDomain.points)-1].Equity
}

func (backtestEquityCurveDomain *BacktestEquityCurveDomain) TotalReturnRate() float64 {
	if !backtestEquityCurveDomain.initialCapital.IsPositive() {
		return 0
	}

	totalReturnRate, _ := backtestEquityCurveDomain.FinalEquity().
		Sub(backtestEquityCurveDomain.initialCapital).
		Div(backtestEquityCurveDomain.initialCapital).Float64()

	return totalReturnRate
}

// RiskAdjustedReturnDto is the seam any curve (strategy or benchmark) uses to be measured by the same arithmetic and the same drawdown.
func (backtestEquityCurveDomain *BacktestEquityCurveDomain) RiskAdjustedReturnDto(
	tradingDaysPerYear int,
) BacktestRiskAdjustedReturnDto {
	return NewBacktestRiskAdjustedReturnDomain(
		backtestEquityCurveDomain.initialCapital,
		backtestEquityCurveDomain.points,
		backtestEquityCurveDomain.maximumDrawdown,
		tradingDaysPerYear).ToDto()
}

// BacktestRiskAdjustedReturnDomain measures one equity curve against its own swings; it knows nothing of accounts or signals, so any curve (strategy or benchmark) gets the same arithmetic.
type BacktestRiskAdjustedReturnDomain struct {
	initialCapital decimal.Decimal
	// points holds one value per replayed candle in time order, unsampled.
	points []EquityPointVo
	// maximumDrawdown is the summary's figure, taken per candle, and is not recomputed from daily closes.
	maximumDrawdown    float64
	tradingDaysPerYear int
	// dailyReturns is derived once from points, since every ratio reads the same series.
	dailyReturns []float64
}

func NewBacktestRiskAdjustedReturnDomain(
	initialCapital decimal.Decimal,
	points []EquityPointVo,
	maximumDrawdown float64,
	tradingDaysPerYear int,
) BacktestRiskAdjustedReturnDomain {
	if tradingDaysPerYear <= 0 {
		tradingDaysPerYear = market.RoundTheClockTradingDaysPerYear
	}

	// Each UTC calendar day's last point is its closing equity; the first day is measured from the initial capital, and days without candles simply do not exist.
	dailyReturns := make([]float64, 0)
	if initialCapital.IsPositive() {
		dailyClosingEquities := make([]decimal.Decimal, 0)
		previousDay := ""
		for _, point := range points {
			day := point.OpenTime.UTC().Format(time.DateOnly)
			if day == previousDay {
				dailyClosingEquities[len(dailyClosingEquities)-1] = point.Equity
				continue
			}
			dailyClosingEquities = append(dailyClosingEquities, point.Equity)
			previousDay = day
		}

		previousClosingEquity := initialCapital
		for _, closingEquity := range dailyClosingEquities {
			// A day after the account reached zero has no measurable return; the growth from zero is undefined.
			if !previousClosingEquity.IsPositive() {
				dailyReturns = append(dailyReturns, 0)
				previousClosingEquity = closingEquity
				continue
			}
			dailyReturn, _ := closingEquity.Div(previousClosingEquity).Sub(decimal.NewFromInt(1)).Float64()
			dailyReturns = append(dailyReturns, dailyReturn)
			previousClosingEquity = closingEquity
		}
	}

	return BacktestRiskAdjustedReturnDomain{
		initialCapital:     initialCapital,
		points:             points,
		maximumDrawdown:    maximumDrawdown,
		tradingDaysPerYear: tradingDaysPerYear,
		dailyReturns:       dailyReturns,
	}
}

// SharpeRatio uses a zero risk-free rate and the sample standard deviation of daily returns.
func (riskAdjustedReturnDomain BacktestRiskAdjustedReturnDomain) SharpeRatio() *float64 {
	dailyReturns := riskAdjustedReturnDomain.dailyReturns
	if len(dailyReturns) < 2 {
		return nil
	}
	// Identical daily returns have no variation; the computed deviation would be float noise, not zero.
	varies := false
	for _, dailyReturn := range dailyReturns {
		varies = varies || dailyReturn != dailyReturns[0]
	}
	if !varies {
		return nil
	}

	mean := riskAdjustedReturnDomain.meanOf(dailyReturns)
	squaredDeviationSum := 0.0
	for _, dailyReturn := range dailyReturns {
		squaredDeviationSum += (dailyReturn - mean) * (dailyReturn - mean)
	}
	standardDeviation := math.Sqrt(squaredDeviationSum / float64(len(dailyReturns)-1))

	return riskAdjustedReturnDomain.finiteOrNil(
		mean / standardDeviation * math.Sqrt(float64(riskAdjustedReturnDomain.tradingDaysPerYear)))
}

// SortinoRatio uses a zero target, dividing the squared losses by every day rather than only losing ones.
func (riskAdjustedReturnDomain BacktestRiskAdjustedReturnDomain) SortinoRatio() *float64 {
	dailyReturns := riskAdjustedReturnDomain.dailyReturns
	if len(dailyReturns) < 2 {
		return nil
	}

	// Without a losing day there is no downside; testing the days, not the computed deviation, keeps float noise out.
	squaredLossSum := 0.0
	losesOnSomeDay := false
	for _, dailyReturn := range dailyReturns {
		loss := min(dailyReturn, 0)
		squaredLossSum += loss * loss
		losesOnSomeDay = losesOnSomeDay || dailyReturn < 0
	}
	if !losesOnSomeDay {
		return nil
	}
	downsideDeviation := math.Sqrt(squaredLossSum / float64(len(dailyReturns)))

	return riskAdjustedReturnDomain.finiteOrNil(
		riskAdjustedReturnDomain.meanOf(dailyReturns) / downsideDeviation *
			math.Sqrt(float64(riskAdjustedReturnDomain.tradingDaysPerYear)))
}

// CalmarRatio annualises by compounding over the number of daily returns; an account at or below zero counts as a −100% year.
func (riskAdjustedReturnDomain BacktestRiskAdjustedReturnDomain) CalmarRatio() *float64 {
	dailyReturns := riskAdjustedReturnDomain.dailyReturns
	if len(dailyReturns) < 2 || riskAdjustedReturnDomain.maximumDrawdown <= 0 {
		return nil
	}

	growth, _ := riskAdjustedReturnDomain.points[len(riskAdjustedReturnDomain.points)-1].Equity.
		Div(riskAdjustedReturnDomain.initialCapital).Float64()
	annualReturnRate := -1.0
	if growth > 0 {
		annualReturnRate = math.Pow(growth,
			float64(riskAdjustedReturnDomain.tradingDaysPerYear)/float64(len(dailyReturns))) - 1
	}

	return riskAdjustedReturnDomain.finiteOrNil(
		annualReturnRate / riskAdjustedReturnDomain.maximumDrawdown)
}

func (riskAdjustedReturnDomain BacktestRiskAdjustedReturnDomain) ToDto() BacktestRiskAdjustedReturnDto {
	return BacktestRiskAdjustedReturnDto{
		SharpeRatio:  riskAdjustedReturnDomain.SharpeRatio(),
		SortinoRatio: riskAdjustedReturnDomain.SortinoRatio(),
		CalmarRatio:  riskAdjustedReturnDomain.CalmarRatio(),
	}
}

func (riskAdjustedReturnDomain BacktestRiskAdjustedReturnDomain) meanOf(dailyReturns []float64) float64 {
	sum := 0.0
	for _, dailyReturn := range dailyReturns {
		sum += dailyReturn
	}

	return sum / float64(len(dailyReturns))
}

// finiteOrNil keeps an overflowing annualisation from ever reaching JSON, which cannot encode infinity.
func (riskAdjustedReturnDomain BacktestRiskAdjustedReturnDomain) finiteOrNil(ratio float64) *float64 {
	if math.IsInf(ratio, 0) || math.IsNaN(ratio) {
		return nil
	}

	return &ratio
}

// BacktestTradeStatisticsDomain derives short-term statistics (profit factor, expectancy, holding time, loss streak, cost ratio) from finished round trips only.
type BacktestTradeStatisticsDomain struct {
	outcomes []position.TradeOutcomeVo
}

func NewBacktestTradeStatisticsDomain(outcomes []position.TradeOutcomeVo) BacktestTradeStatisticsDomain {
	return BacktestTradeStatisticsDomain{outcomes: outcomes}
}

func (statisticsDomain BacktestTradeStatisticsDomain) ToDto() BacktestTradeStatisticsDto {
	statisticsDto := BacktestTradeStatisticsDto{}
	if len(statisticsDomain.outcomes) == 0 {
		return statisticsDto
	}

	wonTotal := decimal.Zero
	lostTotal := decimal.Zero
	netTotal := decimal.Zero
	grossTotal := decimal.Zero
	costTotal := decimal.Zero
	holdingSecondsTotal := int64(0)
	consecutiveLossCount := 0

	for _, outcome := range statisticsDomain.outcomes {
		netTotal = netTotal.Add(outcome.NetProfit)
		grossTotal = grossTotal.Add(outcome.GrossProfit)
		costTotal = costTotal.Add(outcome.TransactionCost)
		holdingSecondsTotal += int64(outcome.ExitTime.Sub(outcome.EntryTime).Seconds())

		if outcome.NetProfit.IsPositive() {
			wonTotal = wonTotal.Add(outcome.NetProfit)
		}
		if outcome.NetProfit.IsNegative() {
			lostTotal = lostTotal.Add(outcome.NetProfit.Abs())
			consecutiveLossCount++
			statisticsDto.MaximumConsecutiveLossCount = max(
				statisticsDto.MaximumConsecutiveLossCount, consecutiveLossCount)
		} else {
			consecutiveLossCount = 0
		}
	}

	tradeCount := int64(len(statisticsDomain.outcomes))
	statisticsDto.Expectancy = decimal.NewNullDecimal(netTotal.Div(decimal.NewFromInt(tradeCount)))
	averageHoldingSeconds := holdingSecondsTotal / tradeCount
	statisticsDto.AverageHoldingSeconds = &averageHoldingSeconds

	if lostTotal.IsPositive() {
		profitFactor, _ := wonTotal.Div(lostTotal).Float64()
		statisticsDto.ProfitFactor = &profitFactor
	}

	if grossTotal.IsPositive() {
		costToGrossProfitRatio, _ := costTotal.Div(grossTotal).Float64()
		statisticsDto.CostToGrossProfitRatio = &costToGrossProfitRatio
	}

	return statisticsDto
}
