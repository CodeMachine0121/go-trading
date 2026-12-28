package backtest

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// spotTermsCosting builds all-in spot terms with the given entry, exit and slippage percentages.
func spotTermsCosting(t *testing.T, entryCost string, exitCost string, slippage string) position.PositionTermsDomain {
	t.Helper()

	sizing, err := position.NewPositionSizingDomain("allIn", decimal.Zero)
	require.NoError(t, err)
	transactionCosts, err := position.NewTransactionCostsDomain(
		decimal.RequireFromString(entryCost), decimal.RequireFromString(exitCost))
	require.NoError(t, err)
	slippageDomain, err := position.NewSlippageDomain(decimal.RequireFromString(slippage))
	require.NoError(t, err)

	return position.NewPositionTermsDomain(sizing, position.ExitLevelsDomain{}, transactionCosts, slippageDomain)
}

// buyAndHoldCosting is the benchmark of a replay under the spot terms with those percentages.
func buyAndHoldCosting(
	t *testing.T, entryCost string, exitCost string, slippage string, initialCapital decimal.Decimal,
) *BacktestBuyAndHoldDomain {
	t.Helper()

	positionTerms := spotTermsCosting(t, entryCost, exitCost, slippage)

	return NewBacktestBuyAndHoldDomain(initialCapital, positionTerms.TransactionCosts(), positionTerms.Slippage())
}

// benchmarkOver buys at the first close and records every close an hour apart, then measures against the strategy's
// final equity.
func benchmarkOver(
	buyAndHold *BacktestBuyAndHoldDomain, strategyFinalEquity string, closePrices ...float64,
) BacktestBuyAndHoldBenchmarkDto {
	for closeIndex, closePrice := range closePrices {
		buyAndHold.FillAt(decimal.NewFromFloat(closePrice))
		buyAndHold.Record(replayStart.Add(time.Duration(closeIndex)*time.Hour), decimal.NewFromFloat(closePrice))
	}

	return buyAndHold.ToDto(decimal.RequireFromString(strategyFinalEquity))
}

func roundedTo(t *testing.T, figure *float64, places int) float64 {
	t.Helper()

	require.NotNil(t, figure)
	scale := math.Pow(10, float64(places))

	return math.Round(*figure*scale) / scale
}

func TestBacktestBuyAndHoldDomain_TheBuyAndHoldBenchmarkComparesTheStrategyWithHoldingTheMarket(t *testing.T) {
	testCases := []struct {
		name                string
		strategyFinalEquity string
		closePrices         []float64
		wantTotalReturn     float64
		wantMaximumDrawdown float64
		wantExcessReturn    float64
	}{
		{"a strategy that trailed a rising market", "11500", []float64{100, 120}, 0.20, 0, -0.05},
		{"a strategy that beat a falling market", "9700", []float64{100, 75}, -0.25, 0.25, 0.22},
		{"a market that went nowhere", "10000", []float64{100, 100}, 0, 0, 0},
		{"a fall on the way up", "10000", []float64{100, 80, 120}, 0.20, 0.20, -0.20},
		{"a market that only rose", "10000", []float64{100, 110, 120}, 0.20, 0, -0.20},
		{"a strategy that never traded", "10000", []float64{100, 90}, -0.10, 0.10, 0.10},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			benchmarkDto := benchmarkOver(buyAndHoldCosting(t, "0", "0", "0", decimal.NewFromInt(10000)),
				testCase.strategyFinalEquity, testCase.closePrices...)

			assert.Equal(t, testCase.wantTotalReturn, roundedTo(t, benchmarkDto.BuyAndHoldTotalReturnRate, 6))
			assert.Equal(t, testCase.wantMaximumDrawdown, roundedTo(t, benchmarkDto.BuyAndHoldMaximumDrawdown, 6))
			assert.Equal(t, testCase.wantExcessReturn, roundedTo(t, benchmarkDto.ExcessReturn, 6))
		})
	}

	t.Run("a tie is exactly zero, not a float residue", func(t *testing.T) {
		benchmarkDto := benchmarkOver(buyAndHoldCosting(t, "0", "0", "0", decimal.NewFromInt(10000)),
			"11000", 100, 110)

		require.NotNil(t, benchmarkDto.ExcessReturn)
		assert.Zero(t, *benchmarkDto.ExcessReturn)
	})
}

func TestBacktestBuyAndHoldDomain_TheBuyAndHoldBenchmarkPaysTheReplaysEntryCostAndSlippage(t *testing.T) {
	testCases := []struct {
		name       string
		entryCost  string
		exitCost   string
		slippage   string
		wantReturn float64
	}{
		{"an entry cost comes out of the all-in stake", "0.1", "0", "0", 0.1988},
		{"the pending exit cost is not deducted", "0.1", "0.3", "0", 0.1988},
		{"a spot replay's slippage moves the buy", "0", "0", "0.1", 0.1988},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			benchmarkDto := benchmarkOver(
				buyAndHoldCosting(t, testCase.entryCost, testCase.exitCost, testCase.slippage, decimal.NewFromInt(10000)),
				"10000", 100, 120)

			assert.Equal(t, testCase.wantReturn, roundedTo(t, benchmarkDto.BuyAndHoldTotalReturnRate, 4))
		})
	}
}

func TestBacktestBuyAndHoldDomain_TheBuyAndHoldBenchmarkBuysOnlyOnceAtAPositivePrice(t *testing.T) {
	t.Run("only the first fill buys", func(t *testing.T) {
		buyAndHold := buyAndHoldCosting(t, "0", "0", "0", decimal.NewFromInt(10000))
		buyAndHold.FillAt(decimal.NewFromInt(100))
		buyAndHold.FillAt(decimal.NewFromInt(50))
		buyAndHold.Record(replayStart, decimal.NewFromInt(120))

		assert.Equal(t, 0.20, roundedTo(t, buyAndHold.ToDto(decimal.NewFromInt(10000)).BuyAndHoldTotalReturnRate, 6))
	})

	t.Run("a zero price does not buy, and the next fill does", func(t *testing.T) {
		buyAndHold := buyAndHoldCosting(t, "0", "0", "0", decimal.NewFromInt(10000))
		buyAndHold.FillAt(decimal.Zero)
		buyAndHold.Record(replayStart, decimal.Zero)
		buyAndHold.FillAt(decimal.NewFromInt(100))
		buyAndHold.Record(replayStart.Add(time.Hour), decimal.NewFromInt(120))

		benchmarkDto := buyAndHold.ToDto(decimal.NewFromInt(10000))
		assert.Equal(t, 0.20, roundedTo(t, benchmarkDto.BuyAndHoldTotalReturnRate, 6))
		assert.Equal(t, 0.0, roundedTo(t, benchmarkDto.BuyAndHoldMaximumDrawdown, 6))
	})

	t.Run("never offered a fill, it stays in cash", func(t *testing.T) {
		buyAndHold := buyAndHoldCosting(t, "0", "0", "0", decimal.NewFromInt(10000))
		buyAndHold.Record(replayStart, decimal.NewFromInt(50))

		benchmarkDto := buyAndHold.ToDto(decimal.NewFromInt(10000))
		assert.Equal(t, 0.0, roundedTo(t, benchmarkDto.BuyAndHoldTotalReturnRate, 6))
		assert.Equal(t, 0.0, roundedTo(t, benchmarkDto.BuyAndHoldMaximumDrawdown, 6))
		assert.Equal(t, 0.0, roundedTo(t, benchmarkDto.ExcessReturn, 6))
	})

	t.Run("no capital has no excess return to divide", func(t *testing.T) {
		benchmarkDto := benchmarkOver(buyAndHoldCosting(t, "0", "0", "0", decimal.Zero), "500", 100, 120)

		assert.Equal(t, 0.0, roundedTo(t, benchmarkDto.ExcessReturn, 6))
	})
}

func TestBacktestDomain_SpotReplaysCarryTheBuyAndHoldBenchmark(t *testing.T) {
	t.Run("filling at the close buys at the first close", func(t *testing.T) {
		requestDto := backtestRequest()
		requestDto.EndTime = submittedBacktestStart.Add(24 * time.Hour)

		resultDto := replaySpotBars(t, requestDto, []shortTermBar{
			{close: 100}, {open: 102, close: 110}, {close: 120}})

		assert.Equal(t, 0.20, roundedTo(t, resultDto.Summary.BuyAndHoldTotalReturnRate, 6))
	})

	t.Run("filling at the next open buys at the second bar's open", func(t *testing.T) {
		resultDto := replaySpotBars(t, nextOpenRequest(), []shortTermBar{
			{close: 100}, {open: 102, close: 110}, {close: 120}})

		assert.Equal(t, 0.1765, roundedTo(t, resultDto.Summary.BuyAndHoldTotalReturnRate, 4))
	})

	t.Run("staking a tenth leaves the benchmark all in", func(t *testing.T) {
		requestDto := backtestRequest()
		requestDto.EndTime = submittedBacktestStart.Add(24 * time.Hour)
		requestDto.PositionSizingMode = "percentage"
		requestDto.PositionSizingValue = decimal.NewFromInt(10)

		resultDto := replaySpotBars(t, requestDto, []shortTermBar{
			{close: 100, signal: position.SignalBuy}, {close: 120}})

		assert.Equal(t, 0.20, roundedTo(t, resultDto.Summary.BuyAndHoldTotalReturnRate, 6))
		// The strategy made 2%, eighteen points behind.
		assert.Equal(t, -0.18, roundedTo(t, resultDto.Summary.ExcessReturn, 6))
	})

	t.Run("the whole, the tuning part and the validation part each buy at their own first fill", func(t *testing.T) {
		resultDto := replaySpotBars(t, splitRequest(2), []shortTermBar{
			{close: 100}, {close: 110}, {close: 120}, {close: 90}})

		require.NotNil(t, resultDto.InSample)
		require.NotNil(t, resultDto.Validation)
		assert.Equal(t, -0.10, roundedTo(t, resultDto.Summary.BuyAndHoldTotalReturnRate, 6))
		assert.Equal(t, 0.10, roundedTo(t, resultDto.InSample.Summary.BuyAndHoldTotalReturnRate, 6))
		assert.Equal(t, -0.25, roundedTo(t, resultDto.Validation.Summary.BuyAndHoldTotalReturnRate, 6))
	})

	t.Run("an unsplit replay has only the whole, carrying the benchmark", func(t *testing.T) {
		resultDto := replaySpotBars(t, backtestRequest(), []shortTermBar{{close: 100}, {close: 120}})

		assert.Nil(t, resultDto.InSample)
		assert.Nil(t, resultDto.Validation)
		assert.Equal(t, 0.20, roundedTo(t, resultDto.Summary.BuyAndHoldTotalReturnRate, 6))
	})

	t.Run("a validation part of one bar filled at the next open never buys", func(t *testing.T) {
		requestDto := splitRequest(2)
		requestDto.FillTiming = "nextOpen"

		resultDto := replaySpotBars(t, requestDto, []shortTermBar{{close: 100}, {close: 110}, {close: 60}})

		require.NotNil(t, resultDto.Validation)
		assert.Equal(t, 0.0, roundedTo(t, resultDto.Validation.Summary.BuyAndHoldTotalReturnRate, 6))
		assert.Equal(t, 0.0, roundedTo(t, resultDto.Validation.Summary.BuyAndHoldMaximumDrawdown, 6))
	})
}

func TestContractBacktestDomain_ContractReplaysCarryAOneTimesLongBuyAndHoldBenchmark(t *testing.T) {
	hourly := func(adjust func(*ContractBacktestRequestDto)) ContractBacktestRequestDto {
		requestDto := contractReplayRequest()
		requestDto.AggregationInterval = "1h"
		adjust(&requestDto)

		return requestDto
	}

	testCases := []struct {
		name            string
		requestDto      ContractBacktestRequestDto
		bars            []contractReplayBar
		wantTotalReturn float64
		wantDrawdown    float64
	}{
		{
			name:            "a short-only strategy's benchmark still goes long",
			requestDto:      hourly(func(requestDto *ContractBacktestRequestDto) { requestDto.TradingMode = "shortOnly" }),
			bars:            []contractReplayBar{{close: 100, signal: position.SignalSell}, {close: 120}},
			wantTotalReturn: 0.20,
		},
		{
			name: "the replay's slippage moves the buy",
			requestDto: hourly(func(requestDto *ContractBacktestRequestDto) {
				requestDto.SlippagePercentage = decimal.RequireFromString("0.1")
			}),
			bars:            []contractReplayBar{{close: 100}, {close: 120}},
			wantTotalReturn: 0.1988,
			// Bought at 100.1, the first close is worth 0.1% under the capital.
			wantDrawdown: 0.001,
		},
		{
			name:            "a deep fall is never liquidated",
			requestDto:      hourly(func(*ContractBacktestRequestDto) {}),
			bars:            []contractReplayBar{{close: 100}, {close: 5}, {close: 60}},
			wantTotalReturn: -0.40,
			wantDrawdown:    0.95,
		},
		{
			name: "filling at the next open buys at the second bar's open",
			requestDto: hourly(func(requestDto *ContractBacktestRequestDto) {
				requestDto.FillTiming = "nextOpen"
			}),
			bars:            []contractReplayBar{{close: 100}, {open: 102, close: 110}, {close: 120}},
			wantTotalReturn: 0.1765,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			resultDto := replayContract(t, testCase.requestDto, contractReplayRules(t, contractReplaySpecification()), testCase.bars)

			assert.Equal(t, testCase.wantTotalReturn, roundedTo(t, resultDto.Summary.BuyAndHoldTotalReturnRate, 4))
			assert.Equal(t, testCase.wantDrawdown, roundedTo(t, resultDto.Summary.BuyAndHoldMaximumDrawdown, 4))
		})
	}

	t.Run("ten times leverage and a funding settlement leave the benchmark at one times", func(t *testing.T) {
		requestDto := hourly(func(requestDto *ContractBacktestRequestDto) {
			requestDto.Leverage = decimal.NewFromInt(10)
			requestDto.TradingMode = "longOnly"
		})

		resultDto := replayContract(t, requestDto, contractReplayRules(t, contractReplaySpecification()),
			[]contractReplayBar{{close: 100, signal: position.SignalBuy}, {close: 110}, {close: 120}},
			contractSettlementAt(contractReplayStart.Add(time.Hour), "0.001", "110"))

		assert.False(t, resultDto.Summary.TotalFundingFee.IsZero())
		assert.Equal(t, 0.20, roundedTo(t, resultDto.Summary.BuyAndHoldTotalReturnRate, 6))
	})

	t.Run("the whole, the tuning part and the validation part each buy at their own first fill", func(t *testing.T) {
		requestDto := hourly(func(requestDto *ContractBacktestRequestDto) {
			requestDto.ValidationStartTime = contractReplayStart.Add(2 * time.Hour)
		})

		resultDto := replayContract(t, requestDto, contractReplayRules(t, contractReplaySpecification()),
			[]contractReplayBar{{close: 100}, {close: 110}, {close: 120}, {close: 90}})

		require.NotNil(t, resultDto.InSample)
		require.NotNil(t, resultDto.Validation)
		assert.Equal(t, -0.10, roundedTo(t, resultDto.Summary.BuyAndHoldTotalReturnRate, 6))
		assert.Equal(t, 0.10, roundedTo(t, resultDto.InSample.Summary.BuyAndHoldTotalReturnRate, 6))
		assert.Equal(t, -0.25, roundedTo(t, resultDto.Validation.Summary.BuyAndHoldTotalReturnRate, 6))
	})
}

func TestBacktestSummaryDto_StoredBeforeTheBenchmarkHasNoBenchmark(t *testing.T) {
	storedSummary := `{"initialCapital":"10000","finalEquity":"11500","totalReturnRate":0.15,"maximumDrawdown":0.05,` +
		`"winRate":null,"positionOpenCount":1,"stopLossExitCount":0,"takeProfitExitCount":0,` +
		`"totalTransactionCost":"0","conflictedCandleCount":0}`

	var summaryDto BacktestSummaryDto
	require.NoError(t, json.Unmarshal([]byte(storedSummary), &summaryDto))

	assert.Nil(t, summaryDto.BuyAndHoldTotalReturnRate)
	assert.Nil(t, summaryDto.BuyAndHoldMaximumDrawdown)
	assert.Nil(t, summaryDto.ExcessReturn)
	assert.Equal(t, 0.15, summaryDto.TotalReturnRate)

	encoded, err := json.Marshal(summaryDto)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), "buyAndHold")
	assert.NotContains(t, string(encoded), "excessReturn")
	assert.Contains(t, string(encoded), `"totalReturnRate":0.15`)
}

// recordedCurveOf records one point per hour.
func recordedCurveOf(initialCapital int64, equities ...int64) *BacktestEquityCurveDomain {
	equityCurve := NewBacktestEquityCurveDomain(decimal.NewFromInt(initialCapital))
	for pointIndex, equity := range equities {
		equityCurve.Record(
			replayStart.Add(time.Duration(pointIndex)*time.Hour), decimal.NewFromInt(equity))
	}

	return equityCurve
}

func TestBacktestEquityCurveDomain_MaximumDrawdown(t *testing.T) {
	testCases := []struct {
		name             string
		initialCapital   int64
		equities         []int64
		expectedDrawdown float64
	}{
		{
			name:             "the worst fall from a peak, not the last one",
			initialCapital:   10000,
			equities:         []int64{10000, 12000, 9000, 11000},
			expectedDrawdown: 0.25,
		},
		{
			name:             "a curve that only rises never falls",
			initialCapital:   10000,
			equities:         []int64{10000, 11000, 12000},
			expectedDrawdown: 0,
		},
		{
			name:           "the starting capital is the first peak",
			initialCapital: 10000,
			// Every point is below the starting capital, so a peak taken from the first point would report no drawdown.
			equities:         []int64{9500, 9000, 9200},
			expectedDrawdown: 0.10,
		},
		{
			name:             "a curve with no points has no fall",
			initialCapital:   10000,
			equities:         nil,
			expectedDrawdown: 0,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			equityCurve := recordedCurveOf(testCase.initialCapital, testCase.equities...)

			assert.InDelta(t, testCase.expectedDrawdown, equityCurve.MaximumDrawdown(), 1e-9)
		})
	}
}

func TestBacktestEquityCurveDomain_Readings(t *testing.T) {
	t.Run("the curve ends where its last point put it", func(t *testing.T) {
		equityCurve := recordedCurveOf(10000, 11000, 12500)

		assert.True(t, decimal.NewFromInt(12500).Equal(equityCurve.FinalEquity()))
		assert.InDelta(t, 0.25, equityCurve.TotalReturnRate(), 1e-9)
	})

	t.Run("a curve with no points ended where it started", func(t *testing.T) {
		equityCurve := recordedCurveOf(10000)

		assert.True(t, decimal.NewFromInt(10000).Equal(equityCurve.FinalEquity()))
		assert.InDelta(t, 0.0, equityCurve.TotalReturnRate(), 1e-9)
	})

	t.Run("a loss is reported as a negative return", func(t *testing.T) {
		equityCurve := recordedCurveOf(10000, 9200)

		assert.InDelta(t, -0.08, equityCurve.TotalReturnRate(), 1e-9)
	})

	t.Run("every recorded point is kept, in the order it was recorded", func(t *testing.T) {
		equityCurve := recordedCurveOf(10000, 10000, 11000, 9000)

		points := equityCurve.PointDtos()
		require.Len(t, points, 3)
		assert.Equal(t, replayStart, points[0].OpenTime)
		assert.True(t, decimal.NewFromInt(11000).Equal(points[1].Equity))
		assert.Equal(t, replayStart.Add(2*time.Hour), points[2].OpenTime)
	})

	t.Run("an account wiped out has no peak left to fall from", func(t *testing.T) {
		// No drawdown from zero capital, and no division by zero.
		equityCurve := recordedCurveOf(0, 0, 0)

		assert.InDelta(t, 0.0, equityCurve.MaximumDrawdown(), 1e-9)
		assert.InDelta(t, 0.0, equityCurve.TotalReturnRate(), 1e-9)
	})
}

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
func equityAt(day int, hour int, equity float64) EquityPointVo {
	return EquityPointVo{
		OpenTime: riskAdjustedReturnMonday.Add(time.Duration(day)*24*time.Hour + time.Duration(hour)*time.Hour),
		Equity:   decimal.NewFromFloat(equity),
	}
}

// dailyClosesOf gives day n (from 0) the closing equity closes[n], one point per day.
func dailyClosesOf(closes ...float64) []EquityPointVo {
	points := make([]EquityPointVo, 0, len(closes))
	for day, closingEquity := range closes {
		points = append(points, equityAt(day, 23, closingEquity))
	}

	return points
}

// compoundedCurve has dayCount daily closes growing smoothly from 100 to exactly finalEquity.
func compoundedCurve(dayCount int, finalEquity float64) []EquityPointVo {
	points := make([]EquityPointVo, 0, dayCount)
	for day := 1; day < dayCount; day++ {
		points = append(points, equityAt(day-1, 0, 100*math.Pow(finalEquity/100, float64(day)/float64(dayCount))))
	}

	return append(points, equityAt(dayCount-1, 0, finalEquity))
}

func TestBacktestRiskAdjustedReturnDomain_ToDto(t *testing.T) {
	testCases := []struct {
		name               string
		initialCapital     float64
		points             []EquityPointVo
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
			points: []EquityPointVo{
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
			points:          []EquityPointVo{equityAt(3, 5, 110), equityAt(4, 5, 99), equityAt(7, 5, 108.9)},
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
			points:          []EquityPointVo{equityAt(0, 1, 120), equityAt(0, 5, 90), equityAt(0, 23, 110)},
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
			riskAdjustedReturnDto := NewBacktestRiskAdjustedReturnDomain(
				decimal.NewFromFloat(testCase.initialCapital), testCase.points,
				testCase.maximumDrawdown, testCase.tradingDaysPerYear).ToDto()

			assertRatio(t, "sharpe", testCase.sharpeRatio, riskAdjustedReturnDto.SharpeRatio)
			assertRatio(t, "sortino", testCase.sortinoRatio, riskAdjustedReturnDto.SortinoRatio)
			assertRatio(t, "calmar", testCase.calmarRatio, riskAdjustedReturnDto.CalmarRatio)
		})
	}
}

func TestBacktestEquityCurveDomain_EquityCurveDrawdownStillSeesIntradayFalls(t *testing.T) {
	equityCurve := NewBacktestEquityCurveDomain(decimal.NewFromInt(100))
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

func riskAdjustedSpotReplay(t *testing.T, validationStartHour int) BacktestResultDto {
	t.Helper()

	requestDto := backtestRequest()
	requestDto.EndTime = submittedBacktestStart.Add(5*24*time.Hour - time.Hour)
	requestDto.ValidationStartTime = submittedBacktestStart.Add(time.Duration(validationStartHour) * time.Hour)
	backtestDomain, err := NewBacktestDomain(requestDto, backtestMaxCandleCount, submittedBacktestStart.Add(30*24*time.Hour))
	require.NoError(t, err)
	candles, signals := shortTermCandles(riskAdjustedSpotBars())

	return backtestDomain.ReplayOver(candles, signals, nil, market.MarketDomain{})
}

func TestBacktestDomain_SpotReplayPartsMeasureTheirOwnRiskAdjustedReturns(t *testing.T) {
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

// riskAdjustedContractBars is three days of hourly bars whose day-end closes are 110, 99 and 108.9, buying at the first
// bar's 100.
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

func TestContractTradingStrategyBacktestDomain_ContractReplaysAlwaysAnnualiseOverAFullYear(t *testing.T) {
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
		strategyBacktest, err := NewContractTradingStrategyBacktestDomain(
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
