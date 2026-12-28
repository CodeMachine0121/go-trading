package backtest

import (
	"math"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// BacktestBuyAndHoldDomain is the summary's benchmark: it stakes everything long at the first fill the replay offers,
// holds to the end, and values each bar at its close. It ignores sizing, trading mode, leverage, funding and
// liquidation; only the entry cost and the replay's slippage apply, and the pending exit cost is not deducted.
type BacktestBuyAndHoldDomain struct {
	initialCapital   decimal.Decimal
	transactionCosts position.TransactionCostsDomain
	slippage         position.SlippageDomain
	isHolding        bool
	// remainingCash is the whole capital until the buy, then only what the truncated stake left over.
	remainingCash decimal.Decimal
	stake         decimal.Decimal
	entryPrice    decimal.Decimal
	equityCurve   *BacktestEquityCurveDomain
}

// NewBacktestBuyAndHoldDomain takes the entry cost and slippage of the replay's own position terms; a contract's entry
// cost is not scaled by leverage.
func NewBacktestBuyAndHoldDomain(
	initialCapital decimal.Decimal,
	transactionCosts position.TransactionCostsDomain,
	slippage position.SlippageDomain,
) *BacktestBuyAndHoldDomain {
	return &BacktestBuyAndHoldDomain{
		initialCapital:   initialCapital,
		transactionCosts: transactionCosts,
		slippage:         slippage,
		remainingCash:    initialCapital,
		equityCurve:      NewBacktestEquityCurveDomain(initialCapital),
	}
}

// FillAt is called beside every strategy fill; only the first one with a positive price buys, so the benchmark can
// never see a price before the strategy does.
func (b *BacktestBuyAndHoldDomain) FillAt(fillPrice decimal.Decimal) {
	if b.isHolding {
		return
	}

	entryPrice := b.slippage.BuyingAt(fillPrice)
	if !entryPrice.IsPositive() {
		return
	}

	stake := b.transactionCosts.MaximumStakeFrom(
		b.initialCapital)
	b.entryPrice = entryPrice
	b.stake = stake
	b.remainingCash = b.initialCapital.
		Sub(stake).
		Sub(b.transactionCosts.EntryCostFor(stake))
	b.isHolding = true
}

// Record values the stake as stake × close ÷ entry price rather than through a unit count, so 100 → 120 is exactly
// +20%; for one-times-leveraged contracts this is the same value.
func (b *BacktestBuyAndHoldDomain) Record(
	candleTime time.Time, closePrice decimal.Decimal,
) {
	equity := b.remainingCash
	if b.isHolding {
		equity = equity.Add(b.stake.Mul(closePrice).
			Div(b.entryPrice))
	}

	b.equityCurve.Record(candleTime, equity)
}

// ToDto subtracts final equities in decimal before converting, so a tie is exactly zero rather than a float residue.
func (b *BacktestBuyAndHoldDomain) ToDto(
	strategyFinalEquity decimal.Decimal,
) BacktestBuyAndHoldBenchmarkDto {
	totalReturnRate := b.equityCurve.TotalReturnRate()
	maximumDrawdown := b.equityCurve.MaximumDrawdown()
	excessReturn := 0.0
	if b.initialCapital.IsPositive() {
		excessReturn, _ = strategyFinalEquity.
			Sub(b.equityCurve.FinalEquity()).
			Div(b.initialCapital).Float64()
	}

	return BacktestBuyAndHoldBenchmarkDto{
		BuyAndHoldTotalReturnRate: &totalReturnRate,
		BuyAndHoldMaximumDrawdown: &maximumDrawdown,
		ExcessReturn:              &excessReturn,
	}
}

// BacktestEquityCurveDomain records equity per replayed candle and tracks the maximum drawdown incrementally, since it
// depends on point order.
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
func (b *BacktestEquityCurveDomain) Record(
	candleTime time.Time, equity decimal.Decimal,
) {
	b.points = append(
		b.points,
		EquityPointVo{OpenTime: candleTime, Equity: equity})

	if equity.GreaterThan(b.peakEquity) {
		b.peakEquity = equity
	}

	// A non-positive peak has no meaningful drawdown.
	if !b.peakEquity.IsPositive() {
		return
	}

	drawdown, _ := b.peakEquity.Sub(equity).
		Div(b.peakEquity).Float64()
	b.maximumDrawdown = max(
		b.maximumDrawdown, drawdown)
}

func (b *BacktestEquityCurveDomain) PointDtos() []EquityPointDto {
	equityPointDtos := make([]EquityPointDto, 0, len(b.points))
	for _, equityPoint := range b.points {
		equityPointDtos = append(equityPointDtos, equityPoint.ToDto())
	}

	return equityPointDtos
}

func (b *BacktestEquityCurveDomain) MaximumDrawdown() float64 {
	return b.maximumDrawdown
}

// FinalEquity is the initial capital when nothing was recorded.
func (b *BacktestEquityCurveDomain) FinalEquity() decimal.Decimal {
	if len(b.points) == 0 {
		return b.initialCapital
	}

	return b.points[len(b.points)-1].Equity
}

func (b *BacktestEquityCurveDomain) TotalReturnRate() float64 {
	if !b.initialCapital.IsPositive() {
		return 0
	}

	totalReturnRate, _ := b.FinalEquity().
		Sub(b.initialCapital).
		Div(b.initialCapital).Float64()

	return totalReturnRate
}

// RiskAdjustedReturnDto is the seam any curve (strategy or benchmark) uses to be measured by the same arithmetic and
// the same drawdown.
func (b *BacktestEquityCurveDomain) RiskAdjustedReturnDto(
	tradingDaysPerYear int,
) BacktestRiskAdjustedReturnDto {
	return NewBacktestRiskAdjustedReturnDomain(
		b.initialCapital,
		b.points,
		b.maximumDrawdown,
		tradingDaysPerYear).ToDto()
}

// BacktestRiskAdjustedReturnDomain measures one equity curve against its own swings; it knows nothing of accounts or
// signals, so any curve (strategy or benchmark) gets the same arithmetic.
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

	// Each UTC calendar day's last point is its closing equity; the first day is measured from the initial capital, and
	// days without candles simply do not exist.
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
func (b BacktestRiskAdjustedReturnDomain) SharpeRatio() *float64 {
	dailyReturns := b.dailyReturns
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

	mean := b.meanOf(dailyReturns)
	squaredDeviationSum := 0.0
	for _, dailyReturn := range dailyReturns {
		squaredDeviationSum += (dailyReturn - mean) * (dailyReturn - mean)
	}
	standardDeviation := math.Sqrt(squaredDeviationSum / float64(len(dailyReturns)-1))

	return b.finiteOrNil(
		mean / standardDeviation * math.Sqrt(float64(b.tradingDaysPerYear)))
}

// SortinoRatio uses a zero target, dividing the squared losses by every day rather than only losing ones.
func (b BacktestRiskAdjustedReturnDomain) SortinoRatio() *float64 {
	dailyReturns := b.dailyReturns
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

	return b.finiteOrNil(
		b.meanOf(dailyReturns) / downsideDeviation *
			math.Sqrt(float64(b.tradingDaysPerYear)))
}

// CalmarRatio annualises by compounding over the number of daily returns; an account at or below zero counts as a −100%
// year.
func (b BacktestRiskAdjustedReturnDomain) CalmarRatio() *float64 {
	dailyReturns := b.dailyReturns
	if len(dailyReturns) < 2 || b.maximumDrawdown <= 0 {
		return nil
	}

	growth, _ := b.points[len(b.points)-1].Equity.
		Div(b.initialCapital).Float64()
	annualReturnRate := -1.0
	if growth > 0 {
		annualReturnRate = math.Pow(growth,
			float64(b.tradingDaysPerYear)/float64(len(dailyReturns))) - 1
	}

	return b.finiteOrNil(
		annualReturnRate / b.maximumDrawdown)
}

func (b BacktestRiskAdjustedReturnDomain) ToDto() BacktestRiskAdjustedReturnDto {
	return BacktestRiskAdjustedReturnDto{
		SharpeRatio:  b.SharpeRatio(),
		SortinoRatio: b.SortinoRatio(),
		CalmarRatio:  b.CalmarRatio(),
	}
}

func (b BacktestRiskAdjustedReturnDomain) meanOf(dailyReturns []float64) float64 {
	sum := 0.0
	for _, dailyReturn := range dailyReturns {
		sum += dailyReturn
	}

	return sum / float64(len(dailyReturns))
}

// finiteOrNil keeps an overflowing annualisation from ever reaching JSON, which cannot encode infinity.
func (b BacktestRiskAdjustedReturnDomain) finiteOrNil(ratio float64) *float64 {
	if math.IsInf(ratio, 0) || math.IsNaN(ratio) {
		return nil
	}

	return &ratio
}

// BacktestTradeStatisticsDomain derives short-term statistics (profit factor, expectancy, holding time, loss streak,
// cost ratio) from finished round trips only.
type BacktestTradeStatisticsDomain struct {
	outcomes []position.TradeOutcomeVo
}

func NewBacktestTradeStatisticsDomain(outcomes []position.TradeOutcomeVo) BacktestTradeStatisticsDomain {
	return BacktestTradeStatisticsDomain{outcomes: outcomes}
}

func (b BacktestTradeStatisticsDomain) ToDto() BacktestTradeStatisticsDto {
	statisticsDto := BacktestTradeStatisticsDto{}
	if len(b.outcomes) == 0 {
		return statisticsDto
	}

	wonTotal := decimal.Zero
	lostTotal := decimal.Zero
	netTotal := decimal.Zero
	grossTotal := decimal.Zero
	costTotal := decimal.Zero
	holdingSecondsTotal := int64(0)
	consecutiveLossCount := 0

	for _, outcome := range b.outcomes {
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

	tradeCount := int64(len(b.outcomes))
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
