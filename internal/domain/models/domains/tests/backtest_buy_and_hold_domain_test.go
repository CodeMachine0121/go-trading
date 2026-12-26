package domains_test

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// spotTermsCosting builds all-in spot terms with the given entry, exit and slippage percentages.
func spotTermsCosting(t *testing.T, entryCost string, exitCost string, slippage string) position.BacktestPositionTermsDomain {
	t.Helper()

	sizing, err := position.NewPositionSizingDomain("allIn", decimal.Zero)
	require.NoError(t, err)
	transactionCosts, err := position.NewBacktestTransactionCostsDomain(
		decimal.RequireFromString(entryCost), decimal.RequireFromString(exitCost))
	require.NoError(t, err)
	slippageDomain, err := position.NewBacktestSlippageDomain(decimal.RequireFromString(slippage))
	require.NoError(t, err)

	return position.NewBacktestPositionTermsDomain(sizing, position.BacktestExitLevelsDomain{}, transactionCosts, slippageDomain)
}

// buyAndHoldCosting is the benchmark of a replay under the spot terms with those percentages.
func buyAndHoldCosting(
	t *testing.T, entryCost string, exitCost string, slippage string, initialCapital decimal.Decimal,
) *domains.BacktestBuyAndHoldDomain {
	t.Helper()

	positionTerms := spotTermsCosting(t, entryCost, exitCost, slippage)

	return domains.NewBacktestBuyAndHoldDomain(initialCapital, positionTerms.TransactionCosts(), positionTerms.Slippage())
}

// benchmarkOver buys at the first close and records every close an hour apart, then measures against the strategy's final equity.
func benchmarkOver(
	buyAndHold *domains.BacktestBuyAndHoldDomain, strategyFinalEquity string, closePrices ...float64,
) backtest.BacktestBuyAndHoldBenchmarkDto {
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

func TestTheBuyAndHoldBenchmarkComparesTheStrategyWithHoldingTheMarket(t *testing.T) {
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

func TestTheBuyAndHoldBenchmarkPaysTheReplaysEntryCostAndSlippage(t *testing.T) {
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

func TestTheBuyAndHoldBenchmarkBuysOnlyOnceAtAPositivePrice(t *testing.T) {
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

func TestSpotReplaysCarryTheBuyAndHoldBenchmark(t *testing.T) {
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

func TestContractReplaysCarryAOneTimesLongBuyAndHoldBenchmark(t *testing.T) {
	hourly := func(adjust func(*backtest.ContractBacktestRequestDto)) backtest.ContractBacktestRequestDto {
		requestDto := contractReplayRequest()
		requestDto.AggregationInterval = "1h"
		adjust(&requestDto)

		return requestDto
	}

	testCases := []struct {
		name            string
		requestDto      backtest.ContractBacktestRequestDto
		bars            []contractReplayBar
		wantTotalReturn float64
		wantDrawdown    float64
	}{
		{
			name:            "a short-only strategy's benchmark still goes long",
			requestDto:      hourly(func(requestDto *backtest.ContractBacktestRequestDto) { requestDto.TradingMode = "shortOnly" }),
			bars:            []contractReplayBar{{close: 100, signal: position.SignalSell}, {close: 120}},
			wantTotalReturn: 0.20,
		},
		{
			name: "the replay's slippage moves the buy",
			requestDto: hourly(func(requestDto *backtest.ContractBacktestRequestDto) {
				requestDto.SlippagePercentage = decimal.RequireFromString("0.1")
			}),
			bars:            []contractReplayBar{{close: 100}, {close: 120}},
			wantTotalReturn: 0.1988,
			// Bought at 100.1, the first close is worth 0.1% under the capital.
			wantDrawdown: 0.001,
		},
		{
			name:            "a deep fall is never liquidated",
			requestDto:      hourly(func(*backtest.ContractBacktestRequestDto) {}),
			bars:            []contractReplayBar{{close: 100}, {close: 5}, {close: 60}},
			wantTotalReturn: -0.40,
			wantDrawdown:    0.95,
		},
		{
			name: "filling at the next open buys at the second bar's open",
			requestDto: hourly(func(requestDto *backtest.ContractBacktestRequestDto) {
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
		requestDto := hourly(func(requestDto *backtest.ContractBacktestRequestDto) {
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
		requestDto := hourly(func(requestDto *backtest.ContractBacktestRequestDto) {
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

func TestASummaryStoredBeforeTheBenchmarkHasNoBenchmark(t *testing.T) {
	storedSummary := `{"initialCapital":"10000","finalEquity":"11500","totalReturnRate":0.15,"maximumDrawdown":0.05,` +
		`"winRate":null,"positionOpenCount":1,"stopLossExitCount":0,"takeProfitExitCount":0,` +
		`"totalTransactionCost":"0","conflictedCandleCount":0}`

	var summaryDto backtest.BacktestSummaryDto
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
