package backtest

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
)

func weightsOf(written ...string) []decimal.Decimal {
	weights := make([]decimal.Decimal, 0, len(written))
	for _, weight := range written {
		weights = append(weights, decimal.RequireFromString(weight))
	}

	return weights
}

// portfolioRequest puts 100000 into the symbols, each buying and selling everything at the close.
func portfolioRequest(t *testing.T, symbols []string, weights ...string) BacktestRunRequestDto {
	t.Helper()

	return BacktestRunRequestDto{
		SpotScript: &BacktestRequestDto{
			AggregationInterval: "1d", Script: "the script", PositionSizingMode: "allIn",
			StartTime: dcaMoment(t, "2025-01-01"), EndTime: dcaMoment(t, "2025-04-30"),
			InitialCapital: decimal.NewFromInt(100000),
		},
		Portfolio: &BacktestPortfolioDto{Symbols: symbols, Weights: weightsOf(weights...)},
	}
}

// accumulatingPortfolioRequest deposits 10000 a month over all symbols and spends 5000 per buy signal at the next open.
func accumulatingPortfolioRequest(t *testing.T, to string, symbols []string, weights ...string) BacktestRunRequestDto {
	t.Helper()
	scriptRequest := dcaRequest(t, "2025-01-01", to)
	scriptRequest.Symbol = ""

	return BacktestRunRequestDto{
		SpotScript: &scriptRequest, Portfolio: &BacktestPortfolioDto{Symbols: symbols, Weights: weightsOf(weights...)}}
}

// replayPortfolio takes one list of candles per symbol, in the portfolio's order.
func replayPortfolio(
	t *testing.T, request BacktestRunRequestDto, market market.MarketDomain, barsBySymbol ...[]dcaBar,
) BacktestResultDto {
	t.Helper()

	portfolio, err := NewBacktestPortfolioDomain(request)
	require.NoError(t, err)
	sleeves := make([]BacktestSleeveDomain, 0, len(barsBySymbol))
	for symbolIndex, bars := range barsBySymbol {
		backtest, validationError := NewBacktestDomain(
			*portfolio.SleeveRequest(symbolIndex).SpotScript, 10000, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
		require.NoError(t, validationError)
		candles, signals := make([]kcandle.KCandleVo, 0, len(bars)), make([]position.SignalDomain, 0, len(bars))
		for _, bar := range bars {
			if bar.open == 0 {
				bar.open = bar.close
			}
			if bar.signal == "" {
				bar.signal = position.SignalHold
			}
			candles = append(candles, kcandle.KCandleVo{
				Symbol: portfolio.Symbols()[symbolIndex], OpenTimeUnixSeconds: dcaMoment(t, bar.at).Unix(),
				Open: bar.open, High: max(bar.open, bar.close), Low: min(bar.open, bar.close), Close: bar.close,
			})
			signals = append(signals, position.NewSignalDomain(bar.signal))
		}
		sleeves = append(sleeves, backtest.ReadyToReplay(candles, signals, nil, market).ToSleeve())
	}

	return portfolio.Combined(sleeves)
}

func TestBacktestPortfolioDomain_PortfolioWeightsMayMissOneByAThousandth(t *testing.T) {
	for _, testCase := range []struct {
		lastWeight  string
		expectedSum string
	}{{"0.499", ""}, {"0.501", ""}, {"0.4989", "0.9989"}, {"0.5011", "1.0011"}} {
		t.Run(testCase.lastWeight, func(t *testing.T) {
			_, err := NewBacktestPortfolioDomain(
				portfolioRequest(t, []string{"0050", "2330"}, "0.5", testCase.lastWeight))

			if testCase.expectedSum == "" {
				require.NoError(t, err)
				return
			}
			assertRefusal(t, err, "portfolio.weights", testCase.expectedSum)
		})
	}
}

func assertRefusal(t *testing.T, refusal error, expectedField string, expectedMessage string) {
	t.Helper()

	require.ErrorIs(t, refusal, ErrBacktestValidation)
	field, isNamed := BacktestFieldName(refusal)
	assert.True(t, isNamed)
	assert.Equal(t, expectedField, field)
	assert.ErrorContains(t, refusal, expectedMessage)
}

func TestBacktestPortfolioDomain_PortfoliosThatCannotBeReplayedAreRefusedByName(t *testing.T) {
	symbolsNamed := func(count int, length int) []string {
		symbols := make([]string, 0, count)
		for symbolIndex := range count {
			symbols = append(symbols, strings.Repeat("A", length-2)+fmt.Sprintf("%02d", symbolIndex))
		}
		return symbols
	}
	tenths := []string{"0.1", "0.1", "0.1", "0.1", "0.1", "0.1", "0.1", "0.1", "0.1", "0.1"}
	testCases := []struct {
		name            string
		symbols         []string
		weights         []string
		change          func(*BacktestRunRequestDto)
		expectedField   string
		expectedMessage string
	}{
		{"no symbol", nil, nil, nil, "portfolio.symbols", "至少"},
		{"eleven symbols", symbolsNamed(11, 4), tenths, nil, "portfolio.symbols", "最多 10 個"},
		{"a blank symbol", []string{"0050", " "}, []string{"0.5", "0.5"}, nil, "portfolio.symbols", ""},
		{"one symbol twice", []string{"btcusdt", " BTCUSDT"}, []string{"0.5", "0.5"}, nil, "portfolio.symbols", "BTCUSDT 重複"},
		{"names too long together", symbolsNamed(10, 26), tenths, nil, "portfolio.symbols", "255"},
		{"fewer weights than symbols", []string{"0050", "2330"}, []string{"1"}, nil, "portfolio.weights", "2 個標的、1 個權重"},
		{"a weight of zero", []string{"0050", "2330"}, []string{"1", "0"}, nil, "portfolio.weights", "2330"},
		{"a negative weight", []string{"0050", "2330"}, []string{"-0.5", "1.5"}, nil, "portfolio.weights", "0050"},
		{"another symbol beside it", []string{"0050"}, []string{"1"}, func(request *BacktestRunRequestDto) {
			request.SpotScript.Symbol = "2454"
		}, "portfolio.symbols", "2454"},
		{"another symbol beside it, on a trading strategy", []string{"0050"}, []string{"1"}, func(request *BacktestRunRequestDto) {
			request.SpotScript, request.SpotTradingStrategy = nil, &TradingStrategyBacktestRequestDto{Symbol: "2454"}
		}, "portfolio.symbols", "2454"},
		{"a validation start", []string{"0050"}, []string{"1"}, func(request *BacktestRunRequestDto) {
			request.SpotScript.ValidationStartTime = request.SpotScript.StartTime.AddDate(0, 1, 0)
		}, "validationStartTime", "投資組合"},
		{"a validation start, on a trading strategy", []string{"0050"}, []string{"1"}, func(request *BacktestRunRequestDto) {
			request.SpotScript, request.SpotTradingStrategy = nil,
				&TradingStrategyBacktestRequestDto{ValidationStartTime: request.SpotScript.EndTime}
		}, "validationStartTime", "投資組合"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := portfolioRequest(t, testCase.symbols, testCase.weights...)
			if testCase.change != nil {
				testCase.change(&request)
			}

			_, err := NewBacktestPortfolioDomain(request)

			assertRefusal(t, err, testCase.expectedField, testCase.expectedMessage)
		})
	}
}

func TestBacktestPortfolioDomain_TheLargestPortfolioIsAccepted(t *testing.T) {
	symbols := make([]string, 0, 10)
	for symbolIndex := range 10 {
		symbols = append(symbols, strings.Repeat("A", 23)+fmt.Sprintf("%d", symbolIndex))
	}
	symbols[0] += "BBBBBB"
	request := portfolioRequest(t, symbols, "0.1", "0.1", "0.1", "0.1", "0.1", "0.1", "0.1", "0.1", "0.1", "0.1")

	portfolio, err := NewBacktestPortfolioDomain(request)

	require.NoError(t, err)
	assert.Len(t, portfolio.JoinedSymbol(), 255)
}

func TestBacktestPortfolioDomain_EverySymbolGetsItsShareOfEveryAmount(t *testing.T) {
	stated := []string{" 0050", "2330", "aapl"}
	execution := dcaRequest(t, "2025-01-01", "2025-04-30").Execution
	for _, testCase := range []struct {
		name               string
		sizingMode         string
		expectedFirstValue string
	}{{"a fixed amount is shared", " FixedAmount ", "3000"}, {"a percentage is not", "percentOfEquity", "6000"}} {
		t.Run(testCase.name, func(t *testing.T) {
			script := portfolioRequest(t, stated, "0.5", "0.3", "0.2")
			script.SpotScript.Symbol = "2330"
			script.SpotScript.PositionSizingMode = testCase.sizingMode
			script.SpotScript.PositionSizingValue = decimal.NewFromInt(6000)
			script.SpotScript.Execution = execution
			strategy := BacktestRunRequestDto{Portfolio: script.Portfolio, SpotTradingStrategy: &TradingStrategyBacktestRequestDto{
				InitialCapital: script.SpotScript.InitialCapital, PositionSizingMode: testCase.sizingMode,
				PositionSizingValue: decimal.NewFromInt(6000), Execution: execution,
			}}

			scriptPortfolio, err := NewBacktestPortfolioDomain(script)
			require.NoError(t, err)
			strategyPortfolio, err := NewBacktestPortfolioDomain(strategy)
			require.NoError(t, err)

			assert.Equal(t, "0050,2330,AAPL", scriptPortfolio.JoinedSymbol())
			for symbolIndex, expected := range []struct{ symbol, capital, deposit, order string }{
				{"0050", "50000", "5000", "2500"}, {"2330", "30000", "3000", "1500"}, {"AAPL", "20000", "2000", "1000"},
			} {
				scriptSleeve := scriptPortfolio.SleeveRequest(symbolIndex)
				strategySleeve := strategyPortfolio.SleeveRequest(symbolIndex)
				require.Nil(t, scriptSleeve.SpotTradingStrategy)
				require.Nil(t, strategySleeve.SpotScript)
				assert.Equal(t, expected.symbol, scriptSleeve.SpotScript.Symbol)
				assert.Equal(t, expected.symbol, strategySleeve.SpotTradingStrategy.Symbol)
				assertDecimalEqual(t, expected.capital, scriptSleeve.SpotScript.InitialCapital)
				assertDecimalEqual(t, expected.capital, strategySleeve.SpotTradingStrategy.InitialCapital)
				for _, sleeveExecution := range []BacktestExecutionDto{
					scriptSleeve.SpotScript.Execution, strategySleeve.SpotTradingStrategy.Execution} {
					assertDecimalEqual(t, expected.deposit, sleeveExecution.RecurringDeposit.Amount)
					assertDecimalEqual(t, expected.order, sleeveExecution.OrderSizing.Value)
				}
			}
			assertDecimalEqual(t, testCase.expectedFirstValue, scriptPortfolio.SleeveRequest(0).SpotScript.PositionSizingValue)
			assertDecimalEqual(t, testCase.expectedFirstValue,
				strategyPortfolio.SleeveRequest(0).SpotTradingStrategy.PositionSizingValue)
			assertDecimalEqual(t, "10000", execution.RecurringDeposit.Amount)
			assertDecimalEqual(t, "5000", execution.OrderSizing.Value)
		})
	}
}

func TestBacktestPortfolioDomain_SharesAddUpToTheWholeAmount(t *testing.T) {
	portfolio, err := NewBacktestPortfolioDomain(
		portfolioRequest(t, []string{"0050", "2330", "2454"}, "0.333", "0.333", "0.333"))
	require.NoError(t, err)

	handedOut := decimal.Zero
	for symbolIndex := range 3 {
		share := portfolio.SleeveRequest(symbolIndex).SpotScript.InitialCapital
		assert.Equal(t, "33333.3333", share.StringFixed(4))
		handedOut = handedOut.Add(share)
	}

	assertDecimalEqual(t, "100000", handedOut)
}

func TestBacktestPortfolioDomain_APortfolioStaysInOneMarket(t *testing.T) {
	portfolio, err := NewBacktestPortfolioDomain(
		portfolioRequest(t, []string{"0050", "2330", "BTCUSDT"}, "0.5", "0.3", "0.2"))
	require.NoError(t, err)

	require.NoError(t, portfolio.CheckOneMarket(
		[]market.MarketDomain{testsupport.TaiwanStockMarket(), testsupport.TaiwanStockMarket(), testsupport.TaiwanStockMarket()}))
	assertRefusal(t, portfolio.CheckOneMarket(
		[]market.MarketDomain{testsupport.TaiwanStockMarket(), testsupport.TaiwanStockMarket(), testsupport.CryptoMarket()}), "portfolio.symbols", "0050 和 BTCUSDT")
}

// writtenPoints reads a curve as date and money.
func writtenPoints(points []EquityPointDto) [][2]string {
	written := make([][2]string, 0, len(points))
	for _, point := range points {
		written = append(written, [2]string{point.OpenTime.Format(time.DateOnly), point.Equity.String()})
	}

	return written
}

func TestBacktestPortfolioDomain_APortfolioIsMeasuredAsOneAccount(t *testing.T) {
	request := portfolioRequest(t, []string{"0050", "2330", "2454"}, "0.5", "0.3", "0.2")

	resultDto := replayPortfolio(t, request, testsupport.TaiwanStockMarket(),
		[]dcaBar{{at: "2025-01-02", close: 100, signal: position.SignalBuy}, {at: "2025-01-03", close: 80}, {at: "2025-01-06", close: 100}},
		[]dcaBar{{at: "2025-01-02", close: 100, signal: position.SignalBuy}, {at: "2025-01-03", close: 100}, {at: "2025-01-06", close: 120}},
		[]dcaBar{{at: "2025-01-02", close: 100}, {at: "2025-01-03", close: 100, signal: position.SignalBuy}, {at: "2025-01-06", close: 130}})

	assert.Equal(t, "0050,2330,2454", resultDto.Symbol)
	assert.Equal(t, "1d", resultDto.Interval)
	assert.Equal(t, "close", resultDto.FillTiming)
	assert.Equal(t, dcaMoment(t, "2025-01-02"), resultDto.StartTime)
	assert.Equal(t, dcaMoment(t, "2025-01-06"), resultDto.EndTime)
	assert.Equal(t, 9, resultDto.UsedCandleCount)
	assert.Equal(t, [][2]string{{"2025-01-02", "100000"}, {"2025-01-03", "90000"}, {"2025-01-06", "112000"}},
		writtenPoints(resultDto.EquityCurve))
	assertDecimalEqual(t, "100000", resultDto.Summary.InitialCapital)
	assertDecimalEqual(t, "112000", resultDto.Summary.FinalEquity)
	assert.InDelta(t, 0.12, resultDto.Summary.TotalReturnRate, 1e-12)
	assert.InDelta(t, 0.1, resultDto.Summary.MaximumDrawdown, 1e-12)
	assert.InDelta(t, 0.12, *resultDto.Summary.BuyAndHoldTotalReturnRate, 1e-12)
	assert.InDelta(t, 0.1, *resultDto.Summary.BuyAndHoldMaximumDrawdown, 1e-12)
	assert.InDelta(t, 0, *resultDto.Summary.ExcessReturn, 1e-12)
	assert.NotNil(t, resultDto.Summary.SharpeRatio)
	// 12% over three trading days, compounded to the 365-day year of a market that states none, over a drawdown of 10%.
	require.NotNil(t, resultDto.Summary.CalmarRatio)
	assert.InEpsilon(t, (math.Pow(1.12, 365.0/3)-1)/0.1, *resultDto.Summary.CalmarRatio, 1e-9)
	assert.Nil(t, resultDto.Summary.WinRate, "no position has closed")
	assert.Empty(t, resultDto.ClosedTrades)
	assert.Nil(t, resultDto.DcaReportDto)

	assert.Equal(t, 3, resultDto.TotalTradeCount)
	assert.Equal(t, *request.Portfolio, resultDto.Portfolio)
	require.Len(t, resultDto.SymbolResults, 3)
	for symbolIndex, expected := range []struct {
		symbol, weight, finalEquity string
		totalReturnRate             float64
	}{{"0050", "0.5", "50000", 0}, {"2330", "0.3", "36000", 0.2}, {"2454", "0.2", "26000", 0.3}} {
		symbolResult := resultDto.SymbolResults[symbolIndex]
		assert.Equal(t, expected.symbol, symbolResult.Symbol)
		assertDecimalEqual(t, expected.weight, symbolResult.Weight)
		assertDecimalEqual(t, expected.finalEquity, symbolResult.Summary.FinalEquity)
		assert.InDelta(t, expected.totalReturnRate, symbolResult.Summary.TotalReturnRate, 1e-12)
		assert.Nil(t, symbolResult.DcaBaselineComparison)
	}
}

func TestBacktestPortfolioDomain_APortfolioCountsEveryTradeOfEverySymbol(t *testing.T) {
	request := portfolioRequest(t, []string{"0050", "2330"}, "0.5", "0.5")
	request.SpotScript.EntryCostPercentage = weightsOf("1")[0]
	request.SpotScript.StopLossPercentage = weightsOf("10")[0]
	request.SpotScript.TakeProfitPercentage = weightsOf("50")[0]

	resultDto := replayPortfolio(t, request, testsupport.TaiwanStockMarket(),
		// A gain sold on the 6th, then a loss stopped out on the 8th.
		[]dcaBar{{at: "2025-01-02", close: 100, signal: position.SignalBuy}, {at: "2025-01-03", close: 110},
			{at: "2025-01-06", close: 120, signal: position.SignalSell}, {at: "2025-01-07", close: 100, signal: position.SignalBuy},
			{at: "2025-01-08", close: 80}},
		// A loss sold on the 3rd, then a profit taken on the 7th.
		[]dcaBar{{at: "2025-01-02", close: 100, signal: position.SignalBuy}, {at: "2025-01-03", close: 95, signal: position.SignalSell},
			{at: "2025-01-06", close: 100, signal: position.SignalBuy}, {at: "2025-01-07", close: 160}, {at: "2025-01-08", close: 160}})

	exits := make([][2]string, 0)
	for _, closedTrade := range resultDto.ClosedTrades {
		exits = append(exits, [2]string{closedTrade.ExitTime.Format(time.DateOnly), closedTrade.Symbol})
	}
	assert.Equal(t, [][2]string{{"2025-01-03", "2330"}, {"2025-01-06", "0050"}, {"2025-01-07", "2330"}, {"2025-01-08", "0050"}}, exits)
	assert.InDelta(t, 0.5, *resultDto.Summary.WinRate, 1e-12)
	assert.Equal(t, 1, resultDto.Summary.MaximumConsecutiveLossCount, "a gain of the other symbol breaks the streak")
	assert.Equal(t, 4, resultDto.Summary.PositionOpenCount)
	assert.Equal(t, 4, resultDto.TotalTradeCount)
	assert.Equal(t, 1, resultDto.Summary.StopLossExitCount)
	assert.Equal(t, 1, resultDto.Summary.TakeProfitExitCount)

	costs, profits, gains, losses := weightsOf("0")[0], weightsOf("0")[0], 0.0, 0.0
	for _, closedTrade := range resultDto.ClosedTrades {
		costs = costs.Add(closedTrade.EntryCost).Add(closedTrade.ExitCost)
		profits = profits.Add(closedTrade.Profit)
		if closedTrade.Profit.IsPositive() {
			gains += closedTrade.Profit.InexactFloat64()
		} else {
			losses -= closedTrade.Profit.InexactFloat64()
		}
	}
	assert.True(t, costs.IsPositive())
	assert.Equal(t, costs.StringFixed(8), resultDto.Summary.TotalTransactionCost.StringFixed(8))
	assert.Equal(t, profits.StringFixed(8),
		resultDto.Summary.FinalEquity.Sub(resultDto.Summary.InitialCapital).StringFixed(8))
	assert.InDelta(t, gains/losses, *resultDto.Summary.ProfitFactor, 1e-9)
}

func TestBacktestPortfolioDomain_ASymbolWithoutACandleKeepsItsLastValue(t *testing.T) {
	request := portfolioRequest(t, []string{"0050", "2330"}, "0.5", "0.5")

	resultDto := replayPortfolio(t, request, testsupport.TaiwanStockMarket(),
		[]dcaBar{{at: "2025-01-02", close: 100, signal: position.SignalBuy}, {at: "2025-01-03", close: 120},
			{at: "2025-01-06", close: 140}, {at: "2025-01-07", close: 160}},
		// Listed a day later, and halted on the 6th.
		[]dcaBar{{at: "2025-01-03", close: 100, signal: position.SignalBuy}, {at: "2025-01-07", close: 80}})

	assert.Equal(t, [][2]string{
		{"2025-01-02", "100000"}, {"2025-01-03", "110000"}, {"2025-01-06", "120000"}, {"2025-01-07", "120000"},
	}, writtenPoints(resultDto.EquityCurve))
	assert.InDelta(t, 0.2, *resultDto.Summary.BuyAndHoldTotalReturnRate, 1e-12)
}

func TestBacktestPortfolioDomain_BuyAndHoldOfAPortfolioFillsWhenTheReplayDoes(t *testing.T) {
	request := portfolioRequest(t, []string{"0050"}, "1")
	request.SpotScript.FillTiming = "nextOpen"

	resultDto := replayPortfolio(t, request, testsupport.TaiwanStockMarket(),
		[]dcaBar{{at: "2025-01-02", open: 90, close: 100}, {at: "2025-01-03", open: 125, close: 120}, {at: "2025-01-06", open: 140, close: 150}})

	assert.InDelta(t, 0.2, *resultDto.Summary.BuyAndHoldTotalReturnRate, 1e-12)
	assert.InDelta(t, -0.2, *resultDto.Summary.ExcessReturn, 1e-12)
}

func TestBacktestPortfolioDomain_CandlesReadBeforeTheStartDoNotShiftTheBenchmark(t *testing.T) {
	resultDto := replayPortfolio(t, portfolioRequest(t, []string{"0050", "2330"}, "0.5", "0.5"), testsupport.TaiwanStockMarket(),
		[]dcaBar{{at: "2024-12-31", close: 100}, {at: "2025-01-02", close: 100}, {at: "2025-01-03", close: 50}, {at: "2025-01-06", close: 100}},
		[]dcaBar{{at: "2025-01-02", close: 100}, {at: "2025-01-03", close: 150}, {at: "2025-01-06", close: 100}})

	assert.Zero(t, *resultDto.Summary.BuyAndHoldMaximumDrawdown, "one falls by what the other gains")
}

func TestBacktestPortfolioDomain_CorrelationOfAPortfolio(t *testing.T) {
	days := []string{"2025-01-02", "2025-01-03", "2025-01-06", "2025-01-07"}
	closing := func(closes ...float64) []dcaBar {
		bars := make([]dcaBar, 0, len(closes))
		for dayIndex, closePrice := range closes {
			if closePrice > 0 {
				bars = append(bars, dcaBar{at: days[dayIndex], close: closePrice})
			}
		}
		return bars
	}
	rising := closing(100, 110, 99, 108.9)
	testCases := []struct {
		name     string
		other    []dcaBar
		expected *float64
	}{
		{"moving alike", closing(50, 55, 49.5, 54.45), new(1.0)},
		{"moving opposite", closing(100, 90, 99, 89.1), new(-1.0)},
		// Returns 0, 10%, 0 against 10%, −10%, 10%.
		{"moving opposite in part", closing(100, 100, 110, 110), new(-1.0)},
		// Returns 10%, 0, 0: covariance 1/3 of what −0.5 is made from.
		{"half alike", closing(100, 110, 110, 110), new(0.5)},
		{"never moving", closing(100, 100, 100, 100), nil},
		{"one shared return", closing(100, 110), nil},
		{"worth nothing for a day", []dcaBar{{at: "2025-01-02", close: 100}, {at: "2025-01-03"},
			{at: "2025-01-06", close: 50}, {at: "2025-01-07", close: 60}}, nil},
		{"no shared day", []dcaBar{{at: "2025-01-08", close: 100}, {at: "2025-01-09", close: 90}}, nil},
		// Shared days are the 2nd, 6th and 7th: −1% and +10% on one side, −2% and +20% on the other.
		{"a missing day joins two returns", closing(100, 0, 98, 117.6), new(1.0)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			resultDto := replayPortfolio(t, portfolioRequest(t, []string{"0050", "2330"}, "0.5", "0.5"),
				testsupport.TaiwanStockMarket(), rising, testCase.other)

			require.Len(t, resultDto.CorrelationMatrix, 2)
			assert.Equal(t, 1.0, *resultDto.CorrelationMatrix[0][0])
			assert.Equal(t, 1.0, *resultDto.CorrelationMatrix[1][1])
			if testCase.expected == nil {
				assert.Nil(t, resultDto.CorrelationMatrix[0][1])
				assert.Nil(t, resultDto.CorrelationMatrix[1][0])
				return
			}
			assert.InDelta(t, *testCase.expected, *resultDto.CorrelationMatrix[0][1], 1e-9)
			assert.InDelta(t, *testCase.expected, *resultDto.CorrelationMatrix[1][0], 1e-9)
			assert.LessOrEqual(t, *resultDto.CorrelationMatrix[0][1], 1.0)
			assert.GreaterOrEqual(t, *resultDto.CorrelationMatrix[0][1], -1.0)
		})
	}
}

func TestBacktestPortfolioDomain_CorrelationOfThreeSymbolsIsAThreeByThreeMatrix(t *testing.T) {
	closing := func(closes ...float64) []dcaBar {
		bars := make([]dcaBar, 0, len(closes))
		for dayIndex, day := range []string{"2025-01-02", "2025-01-03", "2025-01-06", "2025-01-07"} {
			bars = append(bars, dcaBar{at: day, close: closes[dayIndex]})
		}
		return bars
	}

	resultDto := replayPortfolio(t, portfolioRequest(t, []string{"0050", "2330", "2454"}, "0.5", "0.3", "0.2"), testsupport.TaiwanStockMarket(),
		// Returns 10%, −10%, 10%; 10%, 0, 0; and −10%, 10%, −10%.
		closing(100, 110, 99, 108.9), closing(100, 110, 110, 110), closing(100, 90, 99, 89.1))

	expected := [][]float64{{1, 0.5, -1}, {0.5, 1, -0.5}, {-1, -0.5, 1}}
	require.Len(t, resultDto.CorrelationMatrix, 3)
	for row, correlations := range resultDto.CorrelationMatrix {
		require.Len(t, correlations, 3)
		for column, correlation := range correlations {
			require.NotNil(t, correlation)
			assert.InDelta(t, expected[row][column], *correlation, 1e-9, "row %d, column %d", row, column)
		}
		assert.Equal(t, 1.0, *correlations[row])
	}
}

func TestBacktestPortfolioDomain_ACorrelationTooLargeToWorkOutIsNotAvailable(t *testing.T) {
	// The squared return no longer fits a float, so the arithmetic ends in something that is not a number.
	soaring := []dcaBar{{at: "2025-01-02", close: 1}, {at: "2025-01-03", close: 1e200}, {at: "2025-01-06", close: 1e200}}

	resultDto := replayPortfolio(t, portfolioRequest(t, []string{"0050", "2330"}, "0.5", "0.5"), testsupport.CryptoMarket(), soaring, soaring)

	assert.Nil(t, resultDto.CorrelationMatrix[0][1])
	assert.Nil(t, resultDto.CorrelationMatrix[1][0])
	_, err := json.Marshal(resultDto.CorrelationMatrix)
	assert.NoError(t, err)
}

func TestBacktestPortfolioDomain_CorrelationIsOfDailyClosesOnTheMarketsOwnDates(t *testing.T) {
	request := portfolioRequest(t, []string{"0050", "2330"}, "0.5", "0.5")
	request.SpotScript.AggregationInterval = "1h"
	// 17:00 UTC is already the next day in Taipei, so each pair below is one date, whose last close counts.
	first := []dcaBar{{at: "2025-01-02T17:00", close: 500}, {at: "2025-01-03T02:00", close: 100},
		{at: "2025-01-05T17:00", close: 500}, {at: "2025-01-06T02:00", close: 110},
		{at: "2025-01-07T02:00", close: 99}, {at: "2025-01-08T02:00", close: 108.9}}
	second := []dcaBar{{at: "2025-01-02T17:00", close: 100}, {at: "2025-01-05T17:00", close: 120},
		{at: "2025-01-06T17:00", close: 96}, {at: "2025-01-07T17:00", close: 115.2}}

	resultDto := replayPortfolio(t, request, testsupport.TaiwanStockMarket(), first, second)

	assert.InDelta(t, 1, *resultDto.CorrelationMatrix[0][1], 1e-9)
}

func TestBacktestPortfolioDomain_AnAccumulatingPortfolio(t *testing.T) {
	request := accumulatingPortfolioRequest(t, "2025-03-01", []string{"0050", "2330"}, "0.6", "0.4")
	january, february := dcaBar{at: "2025-01-02", close: 100, signal: position.SignalBuy}, dcaBar{at: "2025-02-27", close: 120}

	resultDto := replayPortfolio(t, request, testsupport.TaiwanStockMarket(),
		weekdayBars(t, "2025-01-01", "2025-02-28", january, february, dcaBar{at: "2025-02-28", close: 120}),
		weekdayBars(t, "2025-01-02", "2025-02-28", dcaBar{at: "2025-01-03", close: 100, signal: position.SignalBuy}))

	require.NotNil(t, resultDto.DcaReportDto)
	deposits := make([][3]string, 0)
	for _, deposit := range resultDto.Deposits {
		deposits = append(deposits, [3]string{deposit.Time.Format(time.DateOnly), deposit.Symbol, deposit.Amount.String()})
	}
	assert.Equal(t, [][3]string{{"2025-01-01", "0050", "6000"}, {"2025-01-02", "2330", "4000"},
		{"2025-02-03", "0050", "6000"}, {"2025-02-03", "2330", "4000"}}, deposits)
	orders := make([][4]string, 0)
	for _, order := range resultDto.Orders {
		orders = append(orders, [4]string{order.Time.Format(time.DateOnly), order.Symbol, order.Amount.String(), order.Units.String()})
	}
	assert.Equal(t, [][4]string{{"2025-01-03", "0050", "3000", "30"}, {"2025-01-06", "2330", "2000", "20"}}, orders)
	assertDecimalEqual(t, "20000", resultDto.TotalDepositedCapital)
	assertDecimalEqual(t, "0", resultDto.Summary.InitialCapital)
	// 30 units gained 20 each; the second symbol never moved.
	assertDecimalEqual(t, "20600", resultDto.Summary.FinalEquity)
	assert.InDelta(t, 0.03, resultDto.TimeWeightedReturn, 1e-12)
	assert.InDelta(t, 0.03, resultDto.Summary.TotalReturnRate, 1e-12)
	assert.Zero(t, resultDto.Summary.MaximumDrawdown, "a deposit is no gain and its absence no loss")
	assert.InDelta(t, 0.6*0.2, *resultDto.Summary.BuyAndHoldTotalReturnRate, 1e-12)
	assert.InDelta(t, 0.03-0.12, *resultDto.Summary.ExcessReturn, 1e-12)
	require.NotNil(t, resultDto.MoneyWeightedReturn)
	assert.Positive(t, *resultDto.MoneyWeightedReturn)
	assert.Equal(t, 2, resultDto.TotalTradeCount)

	require.Len(t, resultDto.MonthlyStats, 2)
	for monthIndex, expected := range []struct {
		month, deposited, deployed, monthEndEquity string
		monthlyReturnRate                          float64
	}{{"2025-01", "10000", "5000", "10000", 0}, {"2025-02", "10000", "0", "20600", 0.03}} {
		monthlyStat := resultDto.MonthlyStats[monthIndex]
		assert.Equal(t, expected.month, monthlyStat.Month)
		assertDecimalEqual(t, expected.deposited, monthlyStat.Deposited)
		assertDecimalEqual(t, expected.deployed, monthlyStat.Deployed)
		assertDecimalEqual(t, expected.monthEndEquity, monthlyStat.MonthEndEquity)
		assert.InDelta(t, expected.monthlyReturnRate, monthlyStat.MonthlyReturnRate, 1e-12)
		assert.False(t, monthlyStat.AverageEntryPrice.Valid)
	}
	assert.InDelta(t, 0.5, *resultDto.MonthlyWinRate, 1e-12)

	assert.Nil(t, resultDto.DcaBaselineComparison)
	for _, symbolResult := range resultDto.SymbolResults {
		require.NotNil(t, symbolResult.DcaBaselineComparison)
		assertDecimalEqual(t, "100", symbolResult.DcaBaselineComparison.StrategyAverageEntryPrice.Decimal)
	}
}

func TestBacktestPortfolioDomain_MonthsOfAPortfolioCoverEverySymbol(t *testing.T) {
	testCases := []struct {
		name          string
		first, second []dcaBar
	}{
		{"the first symbol moves after the second stops",
			weekdayBars(t, "2025-01-01", "2025-02-28", dcaBar{at: "2025-01-06", close: 100, signal: position.SignalBuy}, dcaBar{at: "2025-02-28", close: 150}),
			weekdayBars(t, "2025-01-03", "2025-02-26")},
		{"the second symbol moves after the first stops", weekdayBars(t, "2025-01-03", "2025-02-26"),
			weekdayBars(t, "2025-01-01", "2025-02-28", dcaBar{at: "2025-01-06", close: 100, signal: position.SignalBuy}, dcaBar{at: "2025-02-28", close: 150})},
		{"the first symbol trades longest", weekdayBars(t, "2025-01-01", "2025-02-28"), weekdayBars(t, "2025-01-03", "2025-02-26")},
		{"the second symbol trades longest", weekdayBars(t, "2025-01-03", "2025-02-26"), weekdayBars(t, "2025-01-01", "2025-02-28")},
		{"the first symbol misses a month", weekdayBars(t, "2025-02-03", "2025-02-28"), weekdayBars(t, "2025-01-01", "2025-02-28")},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			resultDto := replayPortfolio(t,
				accumulatingPortfolioRequest(t, "2025-03-01", []string{"0050", "2330"}, "0.5", "0.5"),
				testsupport.TaiwanStockMarket(), testCase.first, testCase.second)

			months, deposited := make([]string, 0), weightsOf("0")[0]
			for _, monthlyStat := range resultDto.MonthlyStats {
				months = append(months, monthlyStat.Month)
				deposited = deposited.Add(monthlyStat.Deposited)
			}
			assert.Equal(t, []string{"2025-01", "2025-02"}, months)
			assert.Equal(t, resultDto.TotalDepositedCapital.String(), deposited.String())
			assert.Equal(t, resultDto.Summary.FinalEquity.String(),
				resultDto.MonthlyStats[1].MonthEndEquity.String())
		})
	}
}

func TestBacktestPortfolioDomain_OnlyAPortfolioReportNamesPortfolioFields(t *testing.T) {
	single, err := json.Marshal(replayDca(t, dcaRequest(t, "2025-01-01", "2025-02-01"), testsupport.TaiwanStockMarket(),
		weekdayBars(t, "2025-01-01", "2025-01-31")))
	require.NoError(t, err)
	combined, err := json.Marshal(replayPortfolio(t,
		portfolioRequest(t, []string{"0050"}, "1"), testsupport.TaiwanStockMarket(), weekdayBars(t, "2025-01-01", "2025-01-31")))
	require.NoError(t, err)

	singleFields, combinedFields := map[string]any{}, map[string]any{}
	require.NoError(t, json.Unmarshal(single, &singleFields))
	require.NoError(t, json.Unmarshal(combined, &combinedFields))
	for _, portfolioField := range []string{"totalTradeCount", "correlationMatrix", "portfolio", "symbolResults"} {
		assert.NotContains(t, singleFields, portfolioField)
		assert.Contains(t, combinedFields, portfolioField)
	}
	assert.NotContains(t, combinedFields, "twr")
}

func TestBacktestPortfolioDomain_APortfolioOfOneSymbolReportsWhatTheSymbolAloneDoes(t *testing.T) {
	bars := []dcaBar{
		// Read before the start only so the script can look back.
		{at: "2024-12-30", close: 40}, {at: "2024-12-31", close: 50},
		{at: "2025-01-02", close: 100, signal: position.SignalBuy}, {at: "2025-01-03", close: 110},
		{at: "2025-01-06", close: 190, signal: position.SignalSell}, {at: "2025-01-07", close: 100, signal: position.SignalBuy},
		{at: "2025-01-08", close: 100, signal: position.SignalSell}, {at: "2025-01-09", close: 100, signal: position.SignalBuy},
		{at: "2025-01-10", close: 80}, {at: "2025-01-13", close: 90},
	}
	for name, costPercentage := range map[string]string{"with costs": "1", "without costs, where one trade breaks even": "0"} {
		for _, fillTiming := range []string{"close", "nextOpen"} {
			t.Run(name+", at "+fillTiming, func(t *testing.T) {
				request := portfolioRequest(t, []string{"2330"}, "1")
				request.SpotScript.FillTiming = fillTiming
				request.SpotScript.EntryCostPercentage = weightsOf(costPercentage)[0]
				request.SpotScript.StopLossPercentage = weightsOf("10")[0]
				alone := *request.SpotScript
				alone.Symbol = "2330"

				combined := replayPortfolio(t, request, testsupport.TaiwanStockMarket(), bars)
				single := replayDca(t, alone, testsupport.TaiwanStockMarket(), bars)

				// The benchmark is worked out from a capital of one, so only its last digits may differ.
				assert.InDelta(t, *single.Summary.BuyAndHoldTotalReturnRate, *combined.Summary.BuyAndHoldTotalReturnRate, 1e-12)
				assert.InDelta(t, *single.Summary.BuyAndHoldMaximumDrawdown, *combined.Summary.BuyAndHoldMaximumDrawdown, 1e-12)
				assert.InDelta(t, *single.Summary.ExcessReturn, *combined.Summary.ExcessReturn, 1e-12)
				combined.Summary.BacktestBuyAndHoldBenchmarkDto = single.Summary.BacktestBuyAndHoldBenchmarkDto
				assert.Equal(t, fillTiming == "close", single.Summary.CostToGrossProfitRatio != nil)
				singleSummary, err := json.Marshal(single.Summary)
				require.NoError(t, err)
				combinedSummary, err := json.Marshal(combined.Summary)
				require.NoError(t, err)
				assert.JSONEq(t, string(singleSummary), string(combinedSummary))
				assert.Equal(t, writtenPoints(single.EquityCurve), writtenPoints(combined.EquityCurve))
				assert.Equal(t, single.UsedCandleCount, combined.UsedCandleCount)
				assert.Equal(t, single.StartTime, combined.StartTime)
			})
		}
	}
}

func TestPortfolioTradesDomain_TradesOfEverySymbolAreMeasuredInTheOrderTheyClosed(t *testing.T) {
	trades := NewPortfolioTradesDomain()
	assert.Nil(t, trades.WinRate())
	assert.Empty(t, trades.ToDtos())

	closing := func(exit string, profit string) position.ClosedTradeDto {
		return position.ClosedTradeDto{EntryTime: dcaMoment(t, "2025-01-01"), ExitTime: dcaMoment(t, exit),
			Profit: weightsOf(profit)[0], EntryCost: weightsOf("1")[0], ExitCost: weightsOf("2")[0]}
	}
	trades.Add("0050", []position.ClosedTradeDto{closing("2025-01-02", "-10"), closing("2025-01-05", "-10")})
	trades.Add("2330", []position.ClosedTradeDto{closing("2025-01-03", "0"), closing("2025-01-04", "38")})

	symbols := make([]string, 0)
	for _, closedTrade := range trades.ToDtos() {
		symbols = append(symbols, closedTrade.Symbol)
	}
	assert.Equal(t, []string{"0050", "2330", "2330", "0050"}, symbols)
	assert.InDelta(t, 0.25, *trades.WinRate(), 1e-12, "breaking even is no win")
	statistics := trades.StatisticsDto()
	assert.Equal(t, 1, statistics.MaximumConsecutiveLossCount)
	assert.InDelta(t, 1.9, *statistics.ProfitFactor, 1e-12)
	// Costs of 12 on 18 of net profit, so 30 before costs.
	assert.InDelta(t, 0.4, *statistics.CostToGrossProfitRatio, 1e-12)
	assert.Equal(t, int64(2.5*24*60*60), *statistics.AverageHoldingSeconds)
}

func TestPortfolioMonthsDomain_MonthsOfEverySymbolAreJoinedOldestFirst(t *testing.T) {
	month := func(name string, first string, last string) ReplayMonthVo {
		return ReplayMonthVo{Month: name, FirstOpenTime: dcaMoment(t, first), LastOpenTime: dcaMoment(t, last)}
	}
	months := NewPortfolioMonthsDomain()
	require.Empty(t, months.Months())

	months.Add([]ReplayMonthVo{month("2025-02", "2025-02-03", "2025-02-27")})
	months.Add([]ReplayMonthVo{month("2025-01", "2025-01-02", "2025-01-31"), month("2025-02", "2025-02-04", "2025-02-28")})

	assert.Equal(t, []ReplayMonthVo{
		month("2025-01", "2025-01-02", "2025-01-31"), month("2025-02", "2025-02-03", "2025-02-28")}, months.Months())
}
