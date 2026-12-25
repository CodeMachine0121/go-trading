package domains

import (
	"math"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// BacktestSleeveDomain is one symbol's finished share of a portfolio.
type BacktestSleeveDomain struct {
	resultDto dto.BacktestResultDto
	market    market.MarketDomain
	// buyAndHoldPoints grow from a capital of one, so a share of the portfolio is a plain multiplication.
	buyAndHoldPoints []dto.EquityPointDto
	dailyCloses      []vo.DailyCloseVo
	// completeMonths is empty unless the replay accumulated.
	completeMonths []vo.ReplayMonthVo
}

// CorrelationWith is Pearson's, over the returns between the dates both symbols traded.
// It is nil with fewer than two such returns, when either symbol's never vary, or when they are beyond what a float can work out.
func (sleeveDomain BacktestSleeveDomain) CorrelationWith(other BacktestSleeveDomain) *float64 {
	otherCloses := make(map[time.Time]decimal.Decimal, len(other.dailyCloses))
	for _, otherClose := range other.dailyCloses {
		otherCloses[otherClose.Date] = otherClose.Close
	}

	returns, otherReturns := make([]float64, 0), make([]float64, 0)
	previousClose, previousOtherClose := decimal.Zero, decimal.Zero
	for _, dailyClose := range sleeveDomain.dailyCloses {
		otherClose, bothTraded := otherCloses[dailyClose.Date]
		if !bothTraded {
			continue
		}
		if previousClose.IsPositive() && previousOtherClose.IsPositive() {
			returns = append(returns, dailyClose.Close.Div(previousClose).InexactFloat64()-1)
			otherReturns = append(otherReturns, otherClose.Div(previousOtherClose).InexactFloat64()-1)
		}
		previousClose, previousOtherClose = dailyClose.Close, otherClose
	}

	// Identical returns have no variation; the computed one would be float noise, not zero.
	varies, otherVaries := false, false
	mean, otherMean := 0.0, 0.0
	for returnIndex := range returns {
		varies = varies || returns[returnIndex] != returns[0]
		otherVaries = otherVaries || otherReturns[returnIndex] != otherReturns[0]
		mean += returns[returnIndex] / float64(len(returns))
		otherMean += otherReturns[returnIndex] / float64(len(returns))
	}
	if !varies || !otherVaries {
		return nil
	}

	covariance, variance, otherVariance := 0.0, 0.0, 0.0
	for returnIndex := range returns {
		deviation, otherDeviation := returns[returnIndex]-mean, otherReturns[returnIndex]-otherMean
		covariance += deviation * otherDeviation
		variance += deviation * deviation
		otherVariance += otherDeviation * otherDeviation
	}
	correlation := max(-1, min(1, covariance/math.Sqrt(variance*otherVariance)))
	// Returns too large or too small to square leave no number, which JSON cannot carry.
	if math.IsNaN(correlation) {
		return nil
	}

	return &correlation
}
