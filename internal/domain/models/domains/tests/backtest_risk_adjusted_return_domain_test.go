package domains_test

import (
	"math"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// riskAdjustedReturnMonday is a Monday at UTC midnight, so day offsets name weekdays.
var riskAdjustedReturnMonday = time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)

// expectedRatio is unchecked unless built by notApplicable, applicable or roundsTo.
type expectedRatio struct {
	isChecked    bool
	isApplicable bool
	hasValue     bool
	roundedValue float64
}

var notApplicable = expectedRatio{isChecked: true}

var applicable = expectedRatio{isChecked: true, isApplicable: true}

func roundsTo(roundedValue float64) expectedRatio {
	return expectedRatio{isChecked: true, isApplicable: true, hasValue: true, roundedValue: roundedValue}
}

func assertRatio(t *testing.T, name string, expected expectedRatio, actual *float64) {
	t.Helper()

	if !expected.isChecked {
		return
	}
	if !expected.isApplicable {
		assert.Nil(t, actual, name)

		return
	}
	require.NotNil(t, actual, name)
	assert.False(t, math.IsInf(*actual, 0) || math.IsNaN(*actual), name)
	if expected.hasValue {
		assert.Equal(t, expected.roundedValue, math.Round(*actual*100)/100, name)
	}
}

// equityAt is one equity point a number of days and hours after riskAdjustedReturnMonday.
func equityAt(day int, hour int, equity float64) vo.EquityPointVo {
	return vo.EquityPointVo{
		OpenTime: riskAdjustedReturnMonday.Add(time.Duration(day)*24*time.Hour + time.Duration(hour)*time.Hour),
		Equity:   decimal.NewFromFloat(equity),
	}
}

// dailyClosesOf gives day n (from 0) the closing equity closes[n], one point per day.
func dailyClosesOf(closes ...float64) []vo.EquityPointVo {
	points := make([]vo.EquityPointVo, 0, len(closes))
	for day, closingEquity := range closes {
		points = append(points, equityAt(day, 23, closingEquity))
	}

	return points
}

// compoundedCurve has dayCount daily closes growing smoothly from 100 to exactly finalEquity.
func compoundedCurve(dayCount int, finalEquity float64) []vo.EquityPointVo {
	points := make([]vo.EquityPointVo, 0, dayCount)
	for day := 1; day < dayCount; day++ {
		points = append(points, equityAt(day-1, 0, 100*math.Pow(finalEquity/100, float64(day)/float64(dayCount))))
	}

	return append(points, equityAt(dayCount-1, 0, finalEquity))
}

func TestBacktestRiskAdjustedReturn(t *testing.T) {
	testCases := []struct {
		name               string
		initialCapital     float64
		points             []vo.EquityPointVo
		maximumDrawdown    float64
		tradingDaysPerYear int
		sharpeRatio        expectedRatio
		sortinoRatio       expectedRatio
		calmarRatio        expectedRatio
	}{
		{
			name:           "crypto daily returns of +10%, −10%, +10% measured from the initial capital",
			initialCapital: 100, points: dailyClosesOf(110, 99, 108.9),
			maximumDrawdown: 0.1, tradingDaysPerYear: 365,
			sharpeRatio: roundsTo(5.52), sortinoRatio: roundsTo(11.03),
		},
		{
			name:           "Taiwan stock annualises over 252 days",
			initialCapital: 100, points: dailyClosesOf(110, 99, 108.9),
			maximumDrawdown: 0.1, tradingDaysPerYear: 252,
			sharpeRatio: roundsTo(4.58), sortinoRatio: roundsTo(9.17),
		},
		{
			name:           "a losing strategy is negative rather than clipped to zero",
			initialCapital: 100, points: dailyClosesOf(90, 99, 89.1),
			maximumDrawdown: 0.19, tradingDaysPerYear: 365,
			sharpeRatio: roundsTo(-5.52),
		},
		{
			name:           "a market without a year length counts a round-the-clock 365",
			initialCapital: 100, points: dailyClosesOf(110, 99, 108.9),
			maximumDrawdown: 0.1, tradingDaysPerYear: 0,
			sharpeRatio: roundsTo(5.52), sortinoRatio: roundsTo(11.03),
		},
		{
			// Day one runs up to 130 and closes at 105, so the days are +5%, −5%, +5% only if the run-up is ignored.
			name:           "intraday swings do not count, only each day's last point",
			initialCapital: 100,
			points: []vo.EquityPointVo{
				equityAt(0, 1, 130), equityAt(0, 23, 105),
				equityAt(1, 0, 120), equityAt(1, 23, 99.75),
				equityAt(2, 5, 104.7375),
			},
			maximumDrawdown: 0.2327, tradingDaysPerYear: 365,
			sharpeRatio: roundsTo(5.52), sortinoRatio: roundsTo(11.03),
		},
		{
			name:           "a weekend without candles is not a day",
			initialCapital: 100,
			// Thursday, Friday, then Monday.
			points:          []vo.EquityPointVo{equityAt(3, 5, 110), equityAt(4, 5, 99), equityAt(7, 5, 108.9)},
			maximumDrawdown: 0.1, tradingDaysPerYear: 252,
			sharpeRatio: roundsTo(4.58), sortinoRatio: roundsTo(9.17),
		},
		{
			name:           "two crypto years from 100 to 121 against a 5% drawdown",
			initialCapital: 100, points: compoundedCurve(730, 121),
			maximumDrawdown: 0.05, tradingDaysPerYear: 365,
			calmarRatio: roundsTo(2.00),
		},
		{
			name:           "half a Taiwan year from 100 to 110 against a 7% drawdown",
			initialCapital: 100, points: compoundedCurve(126, 110),
			maximumDrawdown: 0.07, tradingDaysPerYear: 252,
			calmarRatio: roundsTo(3.00),
		},
		{
			name:           "an account wiped out to zero is a −100% year",
			initialCapital: 100, points: dailyClosesOf(50, 0, 0),
			maximumDrawdown: 1, tradingDaysPerYear: 365,
			calmarRatio: roundsTo(-1.00),
		},
		{
			name:            "a single day has no ratios",
			initialCapital:  100,
			points:          []vo.EquityPointVo{equityAt(0, 1, 120), equityAt(0, 5, 90), equityAt(0, 23, 110)},
			maximumDrawdown: 0.25, tradingDaysPerYear: 365,
			sharpeRatio: notApplicable, sortinoRatio: notApplicable, calmarRatio: notApplicable,
		},
		{
			name:           "no losing day leaves Sortino not applicable while Calmar still applies",
			initialCapital: 100, points: dailyClosesOf(102, 103.02),
			maximumDrawdown: 0.01, tradingDaysPerYear: 365,
			sharpeRatio: roundsTo(40.53), sortinoRatio: notApplicable, calmarRatio: applicable,
		},
		{
			name:           "no trades at all leaves every ratio not applicable rather than zero",
			initialCapital: 100, points: dailyClosesOf(100, 100, 100),
			maximumDrawdown: 0, tradingDaysPerYear: 365,
			sharpeRatio: notApplicable, sortinoRatio: notApplicable, calmarRatio: notApplicable,
		},
		{
			name:           "three identical +10% days have no variation, so Sharpe is not applicable",
			initialCapital: 100, points: dailyClosesOf(110, 121, 133.1),
			maximumDrawdown: 0, tradingDaysPerYear: 365,
			sharpeRatio: notApplicable, sortinoRatio: notApplicable,
		},
		{
			name:           "three Taiwan limit-down days of −10% have no variation, so Sharpe is not applicable",
			initialCapital: 100, points: dailyClosesOf(90, 81, 72.9),
			maximumDrawdown: 0.271, tradingDaysPerYear: 252,
			sharpeRatio: notApplicable, sortinoRatio: roundsTo(-15.87), calmarRatio: applicable,
		},
		{
			name:           "a negative drawdown leaves Calmar not applicable rather than sign-inverted",
			initialCapital: 100, points: dailyClosesOf(110, 99, 108.9),
			maximumDrawdown: -0.1, tradingDaysPerYear: 365,
			calmarRatio: notApplicable,
		},
		{
			name:           "never retracing leaves Calmar not applicable",
			initialCapital: 100, points: dailyClosesOf(101, 103, 104),
			maximumDrawdown: 0, tradingDaysPerYear: 365,
			calmarRatio: notApplicable,
		},
		{
			name:           "an annualisation too large to represent is not applicable rather than infinite",
			initialCapital: 100, points: dailyClosesOf(1e30, 2e30),
			maximumDrawdown: 0.01, tradingDaysPerYear: 365,
			calmarRatio: notApplicable,
		},
		{
			name:           "a non-positive initial capital has no ratios rather than a division by zero",
			initialCapital: 0, points: dailyClosesOf(110, 99, 108.9),
			maximumDrawdown: 0.1, tradingDaysPerYear: 365,
			sharpeRatio: notApplicable, sortinoRatio: notApplicable, calmarRatio: notApplicable,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			riskAdjustedReturnDto := domains.NewBacktestRiskAdjustedReturnDomain(
				decimal.NewFromFloat(testCase.initialCapital), testCase.points,
				testCase.maximumDrawdown, testCase.tradingDaysPerYear).ToDto()

			assertRatio(t, "sharpe", testCase.sharpeRatio, riskAdjustedReturnDto.SharpeRatio)
			assertRatio(t, "sortino", testCase.sortinoRatio, riskAdjustedReturnDto.SortinoRatio)
			assertRatio(t, "calmar", testCase.calmarRatio, riskAdjustedReturnDto.CalmarRatio)
		})
	}
}

func TestEquityCurveDrawdownStillSeesIntradayFalls(t *testing.T) {
	equityCurve := domains.NewBacktestEquityCurveDomain(decimal.NewFromInt(100))
	equityCurve.Record(riskAdjustedReturnMonday.Add(time.Hour), decimal.NewFromInt(130))
	equityCurve.Record(riskAdjustedReturnMonday.Add(23*time.Hour), decimal.NewFromInt(105))

	assert.GreaterOrEqual(t, math.Round(equityCurve.MaximumDrawdown()*10000)/10000, 0.1923)
}

// riskAdjustedSpotBars is five days of hourly bars: closes of 110, 99, 110, 99, 108.9 at each day's end
// and 100 at every other hour, buying at the first bar of day one and of day three.
func riskAdjustedSpotBars() []shortTermBar {
	dailyCloses := []float64{110, 99, 110, 99, 108.9}
	bars := make([]shortTermBar, 0, 24*len(dailyCloses))
	for day, dailyClose := range dailyCloses {
		for hour := range 24 {
			bar := shortTermBar{close: 100}
			if day == 1 || day == 3 || day == 4 {
				bar.close = dailyClose
			}
			if hour == 23 {
				bar.close = dailyClose
			}
			if hour == 0 && (day == 0 || day == 2) {
				bar.signal = position.SignalBuy
			}
			bars = append(bars, bar)
		}
	}

	return bars
}

func riskAdjustedSpotReplay(t *testing.T, validationStartHour int) dto.BacktestResultDto {
	t.Helper()

	requestDto := backtestRequest()
	requestDto.EndTime = submittedBacktestStart.Add(5*24*time.Hour - time.Hour)
	requestDto.ValidationStartTime = submittedBacktestStart.Add(time.Duration(validationStartHour) * time.Hour)
	backtestDomain, err := domains.NewBacktestDomain(requestDto, backtestMaxCandleCount, submittedBacktestStart.Add(30*24*time.Hour))
	require.NoError(t, err)
	candles, signals := shortTermCandles(riskAdjustedSpotBars())

	return backtestDomain.ReplayOver(candles, signals, nil, market.MarketDomain{})
}

func TestSpotReplayPartsMeasureTheirOwnRiskAdjustedReturns(t *testing.T) {
	t.Run("each part carries its own ratios and the validation part starts from the initial capital", func(t *testing.T) {
		resultDto := riskAdjustedSpotReplay(t, 48)

		require.NotNil(t, resultDto.InSample)
		require.NotNil(t, resultDto.Validation)
		assertRatio(t, "whole sharpe", applicable, resultDto.Summary.SharpeRatio)
		assertRatio(t, "whole sortino", applicable, resultDto.Summary.SortinoRatio)
		assertRatio(t, "whole calmar", applicable, resultDto.Summary.CalmarRatio)
		// In-sample days are +10% then −10%.
		assertRatio(t, "in-sample sharpe", roundsTo(0), resultDto.InSample.Summary.SharpeRatio)
		assertRatio(t, "in-sample sortino", roundsTo(0), resultDto.InSample.Summary.SortinoRatio)
		assertRatio(t, "in-sample calmar", applicable, resultDto.InSample.Summary.CalmarRatio)
		// Validation days are +10%, −10%, +10% only when its first day is measured from the initial capital.
		assertRatio(t, "validation sharpe", roundsTo(5.52), resultDto.Validation.Summary.SharpeRatio)
		assertRatio(t, "validation sortino", roundsTo(11.03), resultDto.Validation.Summary.SortinoRatio)
		assertRatio(t, "validation calmar", applicable, resultDto.Validation.Summary.CalmarRatio)
	})

	t.Run("a one-day validation part has no ratios while the others keep theirs", func(t *testing.T) {
		resultDto := riskAdjustedSpotReplay(t, 96)

		require.NotNil(t, resultDto.Validation)
		assertRatio(t, "validation sharpe", notApplicable, resultDto.Validation.Summary.SharpeRatio)
		assertRatio(t, "validation sortino", notApplicable, resultDto.Validation.Summary.SortinoRatio)
		assertRatio(t, "validation calmar", notApplicable, resultDto.Validation.Summary.CalmarRatio)
		assertRatio(t, "whole sharpe", applicable, resultDto.Summary.SharpeRatio)
		assertRatio(t, "in-sample sharpe", applicable, resultDto.InSample.Summary.SharpeRatio)
		assertRatio(t, "in-sample calmar", applicable, resultDto.InSample.Summary.CalmarRatio)
	})
}

// riskAdjustedContractBars is three days of hourly bars whose day-end closes are 110, 99 and 108.9, buying at the first bar's 100.
func riskAdjustedContractBars() []contractReplayBar {
	dailyCloses := []float64{110, 99, 108.9}
	bars := make([]contractReplayBar, 0, 24*len(dailyCloses))
	for day, dailyClose := range dailyCloses {
		for hour := range 24 {
			bar := contractReplayBar{close: dailyClose}
			if day == 0 && hour < 23 {
				bar.close = 100
			}
			if day == 0 && hour == 0 {
				bar.signal = position.SignalBuy
			}
			bars = append(bars, bar)
		}
	}

	return bars
}

func TestContractReplaysAlwaysAnnualiseOverAFullYear(t *testing.T) {
	tradingRules := contractReplayRules(t, contractReplaySpecification())
	bars := riskAdjustedContractBars()

	t.Run("replaying a script", func(t *testing.T) {
		requestDto := contractReplayRequest()
		requestDto.AggregationInterval = "1h"
		requestDto.EndTime = contractReplayStart.Add(3*24*time.Hour - time.Hour)

		resultDto := replayContract(t, requestDto, tradingRules, bars)

		assertRatio(t, "sharpe", roundsTo(5.52), resultDto.Summary.SharpeRatio)
		assertRatio(t, "sortino", roundsTo(11.03), resultDto.Summary.SortinoRatio)
		assertRatio(t, "calmar", applicable, resultDto.Summary.CalmarRatio)
	})

	t.Run("replaying a trading strategy", func(t *testing.T) {
		requestDto := contractTradingStrategyReplayRequest()
		requestDto.EndTime = contractReplayStart.Add(3*24*time.Hour - time.Hour)
		requestDto.SignalSources[0].AggregationInterval = "1h"
		requestDto.Leverage = decimal.NewFromInt(1)
		strategyBacktest, err := domains.NewContractTradingStrategyBacktestDomain(
			requestDto, tradingRules, 100000, contractReplayStart.Add(30*24*time.Hour))
		require.NoError(t, err)
		alignment, err := strategyBacktest.ContractBacktest().SelectInput(contractReplayCandles("1h", bars))
		require.NoError(t, err)
		sourceSignals := make([]position.SignalDomain, 0, len(bars))
		for _, bar := range bars {
			signal := bar.signal
			if signal == "" {
				signal = position.SignalHold
			}
			sourceSignals = append(sourceSignals, position.NewSignalDomain(signal))
		}

		resultDto := strategyBacktest.ReplayOver(alignment, [][]position.SignalDomain{sourceSignals}, nil)

		assertRatio(t, "sharpe", roundsTo(5.52), resultDto.Summary.SharpeRatio)
		assertRatio(t, "sortino", roundsTo(11.03), resultDto.Summary.SortinoRatio)
		assertRatio(t, "calmar", applicable, resultDto.Summary.CalmarRatio)
	})
}
