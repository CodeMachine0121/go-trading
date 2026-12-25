package domains

import (
	"math"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// BacktestRiskAdjustedReturnDomain measures one equity curve against its own swings; it knows nothing of accounts or signals, so any curve (strategy or benchmark) gets the same arithmetic.
type BacktestRiskAdjustedReturnDomain struct {
	initialCapital decimal.Decimal
	// points holds one value per replayed candle in time order, unsampled.
	points []vo.EquityPointVo
	// maximumDrawdown is the summary's figure, taken per candle, and is not recomputed from daily closes.
	maximumDrawdown    float64
	tradingDaysPerYear int
	// dailyReturns is derived once from points, since every ratio reads the same series.
	dailyReturns []float64
}

func NewBacktestRiskAdjustedReturnDomain(
	initialCapital decimal.Decimal,
	points []vo.EquityPointVo,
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

func (riskAdjustedReturnDomain BacktestRiskAdjustedReturnDomain) ToDto() dto.BacktestRiskAdjustedReturnDto {
	return dto.BacktestRiskAdjustedReturnDto{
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
