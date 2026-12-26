package domains_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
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
func portfolioRequest(t *testing.T, symbols []string, weights ...string) backtest.BacktestRunRequestDto {
	t.Helper()

	return backtest.BacktestRunRequestDto{
		SpotScript: &backtest.BacktestRequestDto{
			AggregationInterval: "1d", Script: "the script", PositionSizingMode: "allIn",
			StartTime: dcaMoment(t, "2025-01-01"), EndTime: dcaMoment(t, "2025-04-30"),
			InitialCapital: decimal.NewFromInt(100000),
		},
		Portfolio: &backtest.BacktestPortfolioDto{Symbols: symbols, Weights: weightsOf(weights...)},
	}
}

// accumulatingPortfolioRequest deposits 10000 a month over all symbols and spends 5000 per buy signal at the next open.
func accumulatingPortfolioRequest(t *testing.T, to string, symbols []string, weights ...string) backtest.BacktestRunRequestDto {
	t.Helper()
	scriptRequest := dcaRequest(t, "2025-01-01", to)
	scriptRequest.Symbol = ""

	return backtest.BacktestRunRequestDto{
		SpotScript: &scriptRequest, Portfolio: &backtest.BacktestPortfolioDto{Symbols: symbols, Weights: weightsOf(weights...)}}
}

// replayPortfolio takes one list of candles per symbol, in the portfolio's order.
func replayPortfolio(
	t *testing.T, request backtest.BacktestRunRequestDto, market market.MarketDomain, barsBySymbol ...[]dcaBar,
) backtest.BacktestResultDto {
	t.Helper()

	portfolio, portfolioError := domains.NewBacktestPortfolioDomain(request)
	require.NoError(t, portfolioError)
	sleeves := make([]domains.BacktestSleeveDomain, 0, len(barsBySymbol))
	for symbolIndex, bars := range barsBySymbol {
		backtest, validationError := domains.NewBacktestDomain(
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

func TestPortfolioWeightsMayMissOneByAThousandth(t *testing.T) {
	for _, testCase := range []struct {
		lastWeight  string
		expectedSum string
	}{{"0.499", ""}, {"0.501", ""}, {"0.4989", "0.9989"}, {"0.5011", "1.0011"}} {
		t.Run(testCase.lastWeight, func(t *testing.T) {
			_, portfolioError := domains.NewBacktestPortfolioDomain(
				portfolioRequest(t, []string{"0050", "2330"}, "0.5", testCase.lastWeight))

			if testCase.expectedSum == "" {
				require.NoError(t, portfolioError)
				return
			}
			assertRefusal(t, portfolioError, "portfolio.weights", testCase.expectedSum)
		})
	}
}

func assertRefusal(t *testing.T, refusal error, expectedField string, expectedMessage string) {
	t.Helper()

	require.ErrorIs(t, refusal, domains.ErrBacktestValidation)
	field, isNamed := domains.BacktestFieldName(refusal)
	assert.True(t, isNamed)
	assert.Equal(t, expectedField, field)
	assert.ErrorContains(t, refusal, expectedMessage)
}

func TestPortfoliosThatCannotBeReplayedAreRefusedByName(t *testing.T) {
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
		change          func(*backtest.BacktestRunRequestDto)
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
		{"another symbol beside it", []string{"0050"}, []string{"1"}, func(request *backtest.BacktestRunRequestDto) {
			request.SpotScript.Symbol = "2454"
		}, "portfolio.symbols", "2454"},
		{"another symbol beside it, on a trading strategy", []string{"0050"}, []string{"1"}, func(request *backtest.BacktestRunRequestDto) {
			request.SpotScript, request.SpotTradingStrategy = nil, &backtest.TradingStrategyBacktestRequestDto{Symbol: "2454"}
		}, "portfolio.symbols", "2454"},
		{"a validation start", []string{"0050"}, []string{"1"}, func(request *backtest.BacktestRunRequestDto) {
			request.SpotScript.ValidationStartTime = request.SpotScript.StartTime.AddDate(0, 1, 0)
		}, "validationStartTime", "投資組合"},
		{"a validation start, on a trading strategy", []string{"0050"}, []string{"1"}, func(request *backtest.BacktestRunRequestDto) {
			request.SpotScript, request.SpotTradingStrategy = nil,
				&backtest.TradingStrategyBacktestRequestDto{ValidationStartTime: request.SpotScript.EndTime}
		}, "validationStartTime", "投資組合"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := portfolioRequest(t, testCase.symbols, testCase.weights...)
			if testCase.change != nil {
				testCase.change(&request)
			}

			_, portfolioError := domains.NewBacktestPortfolioDomain(request)

			assertRefusal(t, portfolioError, testCase.expectedField, testCase.expectedMessage)
		})
	}
}

func TestTheLargestPortfolioIsAccepted(t *testing.T) {
	symbols := make([]string, 0, 10)
	for symbolIndex := range 10 {
		symbols = append(symbols, strings.Repeat("A", 23)+fmt.Sprintf("%d", symbolIndex))
	}
	symbols[0] += "BBBBBB"
	request := portfolioRequest(t, symbols, "0.1", "0.1", "0.1", "0.1", "0.1", "0.1", "0.1", "0.1", "0.1", "0.1")

	portfolio, portfolioError := domains.NewBacktestPortfolioDomain(request)

	require.NoError(t, portfolioError)
	assert.Len(t, portfolio.JoinedSymbol(), 255)
}

func TestEverySymbolGetsItsShareOfEveryAmount(t *testing.T) {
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
			strategy := backtest.BacktestRunRequestDto{Portfolio: script.Portfolio, SpotTradingStrategy: &backtest.TradingStrategyBacktestRequestDto{
				InitialCapital: script.SpotScript.InitialCapital, PositionSizingMode: testCase.sizingMode,
				PositionSizingValue: decimal.NewFromInt(6000), Execution: execution,
			}}

			scriptPortfolio, scriptError := domains.NewBacktestPortfolioDomain(script)
			require.NoError(t, scriptError)
			strategyPortfolio, strategyError := domains.NewBacktestPortfolioDomain(strategy)
			require.NoError(t, strategyError)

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
				for _, sleeveExecution := range []backtest.BacktestExecutionDto{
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

func TestSharesAddUpToTheWholeAmount(t *testing.T) {
	portfolio, portfolioError := domains.NewBacktestPortfolioDomain(
		portfolioRequest(t, []string{"0050", "2330", "2454"}, "0.333", "0.333", "0.333"))
	require.NoError(t, portfolioError)

	handedOut := decimal.Zero
	for symbolIndex := range 3 {
		share := portfolio.SleeveRequest(symbolIndex).SpotScript.InitialCapital
		assert.Equal(t, "33333.3333", share.StringFixed(4))
		handedOut = handedOut.Add(share)
	}

	assertDecimalEqual(t, "100000", handedOut)
}

func TestAPortfolioStaysInOneMarket(t *testing.T) {
	portfolio, portfolioError := domains.NewBacktestPortfolioDomain(
		portfolioRequest(t, []string{"0050", "2330", "BTCUSDT"}, "0.5", "0.3", "0.2"))
	require.NoError(t, portfolioError)

	require.NoError(t, portfolio.RequireOneMarket(
		[]market.MarketDomain{testsupport.TaiwanStockMarket(), testsupport.TaiwanStockMarket(), testsupport.TaiwanStockMarket()}))
	assertRefusal(t, portfolio.RequireOneMarket(
		[]market.MarketDomain{testsupport.TaiwanStockMarket(), testsupport.TaiwanStockMarket(), testsupport.CryptoMarket()}), "portfolio.symbols", "0050 和 BTCUSDT")
}
