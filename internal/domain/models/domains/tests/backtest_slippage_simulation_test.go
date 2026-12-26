package domains_test

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// slippedSpotRequest stakes everything from 10100 at one percent of slippage, so a first close of 100 buys 100 units at 101.
func slippedSpotRequest(slippagePercentage string) backtest.BacktestRequestDto {
	requestDto := backtestRequest()
	requestDto.EndTime = submittedBacktestStart.Add(24 * time.Hour)
	requestDto.InitialCapital = decimal.NewFromInt(10100)
	requestDto.SlippagePercentage = decimal.RequireFromString(slippagePercentage)

	return requestDto
}

func spotReplayRefusal(t *testing.T, requestDto backtest.BacktestRequestDto) (string, string) {
	t.Helper()

	_, buildError := domains.NewBacktestDomain(requestDto, backtestMaxCandleCount, submittedBacktestNow)
	require.ErrorIs(t, buildError, domains.ErrBacktestValidation)

	fieldName, _ := domains.BacktestFieldName(buildError)

	return fieldName, buildError.Error()
}

func TestSpotReplaySlipsEverySignalFillAgainstTheTrader(t *testing.T) {
	testCases := []struct {
		name               string
		slippage           string
		exitClose          float64
		expectedEntryPrice string
		expectedExitPrice  string
		expectedProfit     string
		expectedFinal      string
		expectedWinRate    float64
	}{
		{
			name:     "one percent buys dearer and sells cheaper",
			slippage: "1", exitClose: 110,
			expectedEntryPrice: "101", expectedExitPrice: "108.9",
			expectedProfit: "790", expectedFinal: "10890", expectedWinRate: 1,
		},
		{
			name:     "left blank the same bars fill at their own prices",
			slippage: "0", exitClose: 110,
			expectedEntryPrice: "100", expectedExitPrice: "110",
			expectedProfit: "1010", expectedFinal: "11110", expectedWinRate: 1,
		},
		{
			name:     "a round trip that goes nowhere turns into a loss",
			slippage: "1", exitClose: 100,
			expectedEntryPrice: "101", expectedExitPrice: "99",
			expectedProfit: "-200", expectedFinal: "9900", expectedWinRate: 0,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			resultDto := replaySpotBars(t, slippedSpotRequest(testCase.slippage), []shortTermBar{
				{close: 100, signal: position.SignalBuy}, {close: 105}, {close: testCase.exitClose, signal: position.SignalSell}})

			require.Len(t, resultDto.ClosedTrades, 1)
			closedTrade := resultDto.ClosedTrades[0]
			assertDecimalEqual(t, testCase.expectedEntryPrice, closedTrade.EntryPrice)
			assertDecimalEqual(t, testCase.expectedExitPrice, closedTrade.ExitPrice)
			assertDecimalEqual(t, testCase.expectedProfit, closedTrade.Profit)
			assert.Equal(t, string(position.TradeExitReasonSignal), closedTrade.ExitReason)
			assertDecimalEqual(t, testCase.expectedFinal, resultDto.Summary.FinalEquity)
			require.NotNil(t, resultDto.Summary.WinRate)
			assert.InDelta(t, testCase.expectedWinRate, *resultDto.Summary.WinRate, 1e-9)
		})
	}
}

func TestSpotReplaySlipsTheNextOpenWhenFillingThere(t *testing.T) {
	requestDto := slippedSpotRequest("1")
	requestDto.FillTiming = "nextOpen"

	resultDto := replaySpotBars(t, requestDto, []shortTermBar{
		{close: 90, signal: position.SignalBuy}, {open: 100, close: 102, signal: position.SignalSell}, {open: 110, close: 111}})

	require.Len(t, resultDto.ClosedTrades, 1)
	assertDecimalEqual(t, "101", resultDto.ClosedTrades[0].EntryPrice)
	assertDecimalEqual(t, "108.9", resultDto.ClosedTrades[0].ExitPrice)
}

func TestSpotReplayMeasuresExitLevelsFromTheSlippedEntry(t *testing.T) {
	testCases := []struct {
		name                 string
		stopLossPercentage   int64
		takeProfitPercentage int64
		exitBar              shortTermBar
		expectedExitReason   string
		expectedExitPrice    string
		expectedProfit       string
	}{
		{
			name:               "the stop sits at 90.9, so a low of 90.91 leaves it alone",
			stopLossPercentage: 10,
			exitBar:            shortTermBar{open: 95, high: 95, low: 90.91, close: 95, signal: position.SignalSell},
			expectedExitReason: string(position.TradeExitReasonSignal),
			expectedExitPrice:  "94.05",
			expectedProfit:     "-695",
		},
		{
			name:               "a stop touched inside the bar fills a percent under 90.9",
			stopLossPercentage: 10,
			exitBar:            shortTermBar{open: 95, high: 95, low: 85, close: 90},
			expectedExitReason: string(position.TradeExitReasonStopLoss),
			expectedExitPrice:  "89.991",
			expectedProfit:     "-1100.9",
		},
		{
			name:               "a stop gapped through takes the open first, then slips it",
			stopLossPercentage: 10,
			exitBar:            shortTermBar{open: 80, high: 80, low: 75, close: 78},
			expectedExitReason: string(position.TradeExitReasonStopLoss),
			expectedExitPrice:  "79.2",
			expectedProfit:     "-2180",
		},
		{
			name:                 "the take profit sits at 111.1, so a high of 111.09 leaves it alone",
			takeProfitPercentage: 10,
			exitBar:              shortTermBar{open: 105, high: 111.09, low: 105, close: 110, signal: position.SignalSell},
			expectedExitReason:   string(position.TradeExitReasonSignal),
			expectedExitPrice:    "108.9",
			expectedProfit:       "790",
		},
		{
			name:                 "a take profit fills a percent under 111.1",
			takeProfitPercentage: 10,
			exitBar:              shortTermBar{open: 105, high: 115, low: 105, close: 112},
			expectedExitReason:   string(position.TradeExitReasonTakeProfit),
			expectedExitPrice:    "109.989",
			expectedProfit:       "898.9",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			requestDto := slippedSpotRequest("1")
			requestDto.StopLossPercentage = decimal.NewFromInt(testCase.stopLossPercentage)
			requestDto.TakeProfitPercentage = decimal.NewFromInt(testCase.takeProfitPercentage)

			resultDto := replaySpotBars(t, requestDto, []shortTermBar{
				{close: 100, signal: position.SignalBuy}, testCase.exitBar})

			require.Len(t, resultDto.ClosedTrades, 1)
			closedTrade := resultDto.ClosedTrades[0]
			assert.Equal(t, testCase.expectedExitReason, closedTrade.ExitReason)
			assertDecimalEqual(t, "101", closedTrade.EntryPrice)
			assertDecimalEqual(t, testCase.expectedExitPrice, closedTrade.ExitPrice)
			assertDecimalEqual(t, testCase.expectedProfit, closedTrade.Profit)
		})
	}
}

func TestSpotReplayChargesCostsAndSlippageEachOnItsOwnTerms(t *testing.T) {
	requestDto := slippedSpotRequest("1")
	requestDto.InitialCapital = decimal.NewFromInt(10201)
	requestDto.EntryCostPercentage = decimal.NewFromInt(1)
	requestDto.ExitCostPercentage = decimal.NewFromInt(1)

	resultDto := replaySpotBars(t, requestDto, []shortTermBar{
		{close: 100, signal: position.SignalBuy}, {close: 105}, {close: 110, signal: position.SignalSell}})

	require.Len(t, resultDto.ClosedTrades, 1)
	closedTrade := resultDto.ClosedTrades[0]
	assertDecimalEqual(t, "10100", closedTrade.Stake)
	assertDecimalEqual(t, "101", closedTrade.EntryCost)
	assertDecimalEqual(t, "101", closedTrade.EntryPrice)
	assertDecimalEqual(t, "108.9", closedTrade.ExitPrice)
	assertDecimalEqual(t, "108.9", closedTrade.ExitCost)
	assertDecimalEqual(t, "580.1", closedTrade.Profit)
	assertDecimalEqual(t, "10781.1", resultDto.Summary.FinalEquity)
	assertDecimalEqual(t, "209.9", resultDto.Summary.TotalTransactionCost)
	require.NotEmpty(t, resultDto.EquityCurve)
	assertDecimalEqual(t, "10000", resultDto.EquityCurve[0].Equity)
}

func TestSpotReplayValuesAtPricesNotYetSlipped(t *testing.T) {
	resultDto := replaySpotBars(t, slippedSpotRequest("1"), []shortTermBar{
		{close: 100, signal: position.SignalBuy}, {close: 110}})

	assert.Empty(t, resultDto.ClosedTrades)
	require.NotEmpty(t, resultDto.EquityCurve)
	assertDecimalEqual(t, "10000", resultDto.EquityCurve[0].Equity)
	assertDecimalEqual(t, "11000", resultDto.Summary.FinalEquity)
}

func TestSpotReplayDeclaresSlippageAsContractReplaysDo(t *testing.T) {
	t.Run("a negative slippage is refused on the slippage field", func(t *testing.T) {
		fieldName, message := spotReplayRefusal(t, slippedSpotRequest("-1"))

		assert.Equal(t, domains.BacktestSlippageField, fieldName)
		assert.Contains(t, message, "滑點不得為負")
	})

	t.Run("a slippage above a hundred is refused on the slippage field", func(t *testing.T) {
		fieldName, message := spotReplayRefusal(t, slippedSpotRequest("101"))

		assert.Equal(t, domains.BacktestSlippageField, fieldName)
		assert.Contains(t, message, "滑點不得超過 100%")
	})

	t.Run("exactly a hundred still replays, buying at twice the close", func(t *testing.T) {
		resultDto := replaySpotBars(t, slippedSpotRequest("100"), []shortTermBar{
			{close: 100, signal: position.SignalBuy}, {close: 100}})

		assert.Equal(t, 1, resultDto.Summary.PositionOpenCount)
		require.NotEmpty(t, resultDto.EquityCurve)
		// 50.5 units bought at 200 are worth 5050 at the close of 100.
		assertDecimalEqual(t, "5050", resultDto.EquityCurve[0].Equity)
	})

	t.Run("exactly a hundred sells at zero and loses the whole stake", func(t *testing.T) {
		resultDto := replaySpotBars(t, slippedSpotRequest("100"), []shortTermBar{
			{close: 100, signal: position.SignalBuy}, {close: 100, signal: position.SignalSell}})

		require.Len(t, resultDto.ClosedTrades, 1)
		assertDecimalEqual(t, "200", resultDto.ClosedTrades[0].EntryPrice)
		assertDecimalEqual(t, "0", resultDto.ClosedTrades[0].ExitPrice)
		assertDecimalEqual(t, "-10100", resultDto.ClosedTrades[0].Profit)
		assertDecimalEqual(t, "0", resultDto.Summary.FinalEquity)
	})

	t.Run("a contract replay refuses the same slippage in the same words", func(t *testing.T) {
		requestDto := contractReplayRequest()
		requestDto.SlippagePercentage = decimal.NewFromInt(101)

		fieldName, message := contractReplayRefusal(t, requestDto, contractReplayRules(t, contractReplaySpecification()))
		spotFieldName, spotMessage := spotReplayRefusal(t, slippedSpotRequest("101"))

		assert.Equal(t, spotFieldName, fieldName)
		assert.Equal(t, spotMessage, message)
	})
}

func TestSpotReplayOfATradingStrategyCarriesItsSlippage(t *testing.T) {
	bars := []shortTermBar{{close: 100, signal: position.SignalBuy}, {close: 105}, {close: 110, signal: position.SignalSell}}
	candles, signals := shortTermCandles(bars)

	tradingStrategyRequest := tradingStrategyBacktestRequest()
	tradingStrategyRequest.EndTime = submittedBacktestStart.Add(24 * time.Hour)
	tradingStrategyRequest.TradingStrategyMarketDataKind = string(market.MarketDataKindKCandle)
	tradingStrategyRequest.SignalSources[0].MarketDataKind = string(market.MarketDataKindKCandle)
	tradingStrategyRequest.InitialCapital = decimal.NewFromInt(10100)
	tradingStrategyRequest.SlippagePercentage = decimal.NewFromInt(1)

	tradingStrategyBacktest, buildError := domains.NewTradingStrategyBacktestDomain(
		tradingStrategyRequest, backtestMaxCandleCount, submittedBacktestNow)
	require.NoError(t, buildError)

	tradingStrategyResult := tradingStrategyBacktest.ReadyToReplay(
		candles, [][]position.SignalDomain{signals}, market.MarketDomain{}).ToDto()
	scriptResult := replaySpotBars(t, slippedSpotRequest("1"), bars)

	require.Len(t, tradingStrategyResult.ClosedTrades, 1)
	assertDecimalEqual(t, "101", tradingStrategyResult.ClosedTrades[0].EntryPrice)
	assertDecimalEqual(t, "108.9", tradingStrategyResult.ClosedTrades[0].ExitPrice)
	assert.Equal(t, scriptResult.ClosedTrades, tradingStrategyResult.ClosedTrades)
	assertDecimalEqual(t, scriptResult.Summary.FinalEquity.String(), tradingStrategyResult.Summary.FinalEquity)
	assert.Equal(t, scriptResult.EquityCurve, tradingStrategyResult.EquityCurve)
	assert.Equal(t, scriptResult.Summary.MaximumDrawdown, tradingStrategyResult.Summary.MaximumDrawdown)
}

func TestSpotReplayOfATradingStrategyRefusesItsSlippageOnTheSameField(t *testing.T) {
	tradingStrategyRequest := tradingStrategyBacktestRequest()
	tradingStrategyRequest.TradingStrategyMarketDataKind = string(market.MarketDataKindKCandle)
	tradingStrategyRequest.SignalSources[0].MarketDataKind = string(market.MarketDataKindKCandle)
	tradingStrategyRequest.SlippagePercentage = decimal.NewFromInt(-1)

	_, buildError := domains.NewTradingStrategyBacktestDomain(
		tradingStrategyRequest, backtestMaxCandleCount, submittedBacktestNow)

	require.ErrorIs(t, buildError, domains.ErrBacktestValidation)
	fieldName, _ := domains.BacktestFieldName(buildError)
	assert.Equal(t, domains.BacktestSlippageField, fieldName)
}
