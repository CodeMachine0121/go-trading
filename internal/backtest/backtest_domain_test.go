package backtest

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

const backtestMaxCandleCount = 1000

// submittedBacktestNow is after every replayed stretch so no bucket is refused as unfinished.
var submittedBacktestNow = time.Date(2026, 9, 5, 0, 0, 0, 0, time.UTC)

var submittedBacktestStart = time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)

func backtestRequest() BacktestRequestDto {
	return BacktestRequestDto{
		Symbol:              "BTCUSDT",
		AggregationInterval: "1h",
		StartTime:           submittedBacktestStart,
		EndTime:             submittedBacktestStart.Add(5 * time.Hour),
		Script:              "the script",
		InitialCapital:      decimal.NewFromInt(10000),
		PositionSizingMode:  "allIn",
	}
}

// storedBacktestCandleAt builds a stored five-minute candle hours after the stretch start.
func storedBacktestCandleAt(hour int, closePrice int64) kcandle.KCandle {
	return kcandle.KCandle{
		Symbol:   "BTCUSDT",
		OpenTime: submittedBacktestStart.Add(time.Duration(hour) * time.Hour),
		Open:     decimal.NewFromInt(closePrice),
		High:     decimal.NewFromInt(closePrice),
		Low:      decimal.NewFromInt(closePrice),
		Close:    decimal.NewFromInt(closePrice),
	}
}

func tradingStrategyBacktestRequest() TradingStrategyBacktestRequestDto {
	return TradingStrategyBacktestRequestDto{
		Symbol:    "BTCUSDT",
		StartTime: submittedBacktestStart,
		EndTime:   submittedBacktestStart.Add(5 * time.Hour),
		SignalSources: []ResolvedSignalSourceDto{
			{Label: "A", AggregationInterval: "1h", Script: "//"},
		},
		BuyCondition:       tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "buy"},
		SellCondition:      tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "sell"},
		InitialCapital:     decimal.NewFromInt(10000),
		PositionSizingMode: "allIn",
	}
}

func TestNewBacktestDomain(t *testing.T) {
	testCases := []struct {
		name          string
		mutateRequest func(*BacktestRequestDto)
		expectsError  bool
	}{
		{name: "a well formed request is accepted", mutateRequest: func(*BacktestRequestDto) {}},
		{
			name: "a missing symbol is refused",
			mutateRequest: func(requestDto *BacktestRequestDto) {
				requestDto.Symbol = ""
			},
			expectsError: true,
		},
		{
			name: "an unrecognised aggregation interval is refused",
			mutateRequest: func(requestDto *BacktestRequestDto) {
				requestDto.AggregationInterval = "3h"
			},
			expectsError: true,
		},
		{
			name: "starting capital of zero is refused",
			mutateRequest: func(requestDto *BacktestRequestDto) {
				requestDto.InitialCapital = decimal.Zero
			},
			expectsError: true,
		},
		{
			name: "negative starting capital is refused",
			mutateRequest: func(requestDto *BacktestRequestDto) {
				requestDto.InitialCapital = decimal.NewFromInt(-1)
			},
			expectsError: true,
		},
		{
			name: "a stretch that ends before it starts is refused",
			mutateRequest: func(requestDto *BacktestRequestDto) {
				requestDto.StartTime = submittedBacktestStart.Add(10 * time.Hour)
				requestDto.EndTime = submittedBacktestStart
			},
			expectsError: true,
		},
		{
			name: "a stretch shorter than one bucket is refused",
			mutateRequest: func(requestDto *BacktestRequestDto) {
				requestDto.EndTime = submittedBacktestStart.Add(30 * time.Minute)
			},
			expectsError: true,
		},
		{
			name: "a stretch needing more buckets than one read allows is refused",
			mutateRequest: func(requestDto *BacktestRequestDto) {
				requestDto.AggregationInterval = "5m"
				requestDto.EndTime = submittedBacktestStart.Add(2000 * 5 * time.Minute)
			},
			expectsError: true,
		},
		{
			name: "an unusable position sizing figure is refused",
			mutateRequest: func(requestDto *BacktestRequestDto) {
				requestDto.PositionSizingMode = "percentage"
				requestDto.PositionSizingValue = decimal.Zero
			},
			expectsError: true,
		},
		{
			name: "a knob declared twice is refused",
			mutateRequest: func(requestDto *BacktestRequestDto) {
				requestDto.Parameters = []strategyscript.StrategyScriptParameterWriteDto{
					{Name: "period", Kind: "lookbackCount", DefaultValue: 5},
					{Name: "period", Kind: "lookbackCount", DefaultValue: 9},
				}
			},
			expectsError: true,
		},
		{
			name: "a value for a knob nobody declared is refused",
			mutateRequest: func(requestDto *BacktestRequestDto) {
				requestDto.ParameterValues = []strategyscript.StrategyScriptParameterValueDto{
					{Name: "period", Value: 9},
				}
			},
			expectsError: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			requestDto := backtestRequest()
			testCase.mutateRequest(&requestDto)

			_, err := NewBacktestDomain(requestDto, backtestMaxCandleCount, submittedBacktestNow)

			if testCase.expectsError {
				assert.ErrorIs(t, err, ErrBacktestValidation)
				return
			}

			assert.NoError(t, err)
		})
	}
}

func TestBacktestDomainReadPlan(t *testing.T) {
	t.Run("the read stops where the bucket the stretch ends in begins", func(t *testing.T) {
		requestDto := backtestRequest()
		requestDto.EndTime = submittedBacktestStart.Add(5*time.Hour + 35*time.Minute)

		backtestDomain, err := NewBacktestDomain(
			requestDto, backtestMaxCandleCount, submittedBacktestNow)
		require.NoError(t, err)

		assert.Equal(t, submittedBacktestStart, backtestDomain.KCandleQuery().StartTime())
		assert.Equal(t, submittedBacktestStart.Add(5*time.Hour), backtestDomain.KCandleQuery().EndTime())
	})

	t.Run("an end that has not arrived is read as now", func(t *testing.T) {
		requestDto := backtestRequest()
		requestDto.EndTime = submittedBacktestNow.Add(72 * time.Hour)

		backtestDomain, err := NewBacktestDomain(
			requestDto, backtestMaxCandleCount, submittedBacktestNow)
		require.NoError(t, err)

		assert.Equal(t, submittedBacktestNow, backtestDomain.KCandleQuery().EndTime())
	})

	t.Run("the read limit covers every candle those buckets could hold", func(t *testing.T) {
		backtestDomain, err := NewBacktestDomain(
			backtestRequest(), backtestMaxCandleCount, submittedBacktestNow)
		require.NoError(t, err)

		// Six one-hour buckets from 00:00 to 05:00 inclusive plus one spare, sixty one-minute candles each.
		assert.Equal(t, 7*60, backtestDomain.SourceCandleLimit())
	})

	t.Run("a replayed script always runs under the signal kind", func(t *testing.T) {
		backtestDomain, err := NewBacktestDomain(
			backtestRequest(), backtestMaxCandleCount, submittedBacktestNow)
		require.NoError(t, err)

		assert.Equal(t, strategyscript.IndicatorResultTypeSignal, backtestDomain.ResultType().Value())
		assert.True(t, backtestDomain.ResultType().IsSignal())
	})
}

func TestBacktestDomainSelectInputCandles(t *testing.T) {
	t.Run("finished buckets become the candles replayed, oldest first", func(t *testing.T) {
		backtestDomain, err := NewBacktestDomain(
			backtestRequest(), backtestMaxCandleCount, submittedBacktestNow)
		require.NoError(t, err)

		inputKCandles, selectionError := backtestDomain.SelectInputCandles([]kcandle.KCandle{
			storedBacktestCandleAt(0, 100),
			storedBacktestCandleAt(1, 110),
			storedBacktestCandleAt(2, 120),
		})

		require.NoError(t, selectionError)
		require.Len(t, inputKCandles, 3)
		assert.Equal(t, submittedBacktestStart.Unix(), inputKCandles[0].OpenTimeUnixSeconds)
		assert.Equal(t, 100.0, inputKCandles[0].Close)
		assert.Equal(t, 120.0, inputKCandles[2].Close)
	})

	t.Run("the bucket the stretch ends in is left out", func(t *testing.T) {
		requestDto := backtestRequest()
		requestDto.EndTime = submittedBacktestStart.Add(2 * time.Hour)

		backtestDomain, err := NewBacktestDomain(
			requestDto, backtestMaxCandleCount, submittedBacktestNow)
		require.NoError(t, err)

		inputKCandles, selectionError := backtestDomain.SelectInputCandles([]kcandle.KCandle{
			storedBacktestCandleAt(0, 100),
			storedBacktestCandleAt(1, 110),
			storedBacktestCandleAt(2, 120),
		})

		require.NoError(t, selectionError)
		assert.Len(t, inputKCandles, 2)
	})

	t.Run("exactly two candles is enough to replay", func(t *testing.T) {
		backtestDomain, err := NewBacktestDomain(
			backtestRequest(), backtestMaxCandleCount, submittedBacktestNow)
		require.NoError(t, err)

		inputKCandles, selectionError := backtestDomain.SelectInputCandles([]kcandle.KCandle{
			storedBacktestCandleAt(0, 100),
			storedBacktestCandleAt(1, 110),
		})

		require.NoError(t, selectionError)
		assert.Len(t, inputKCandles, 2)
	})

	t.Run("one candle is not enough", func(t *testing.T) {
		backtestDomain, err := NewBacktestDomain(
			backtestRequest(), backtestMaxCandleCount, submittedBacktestNow)
		require.NoError(t, err)

		_, selectionError := backtestDomain.SelectInputCandles([]kcandle.KCandle{
			storedBacktestCandleAt(0, 100),
		})

		assert.ErrorIs(t, selectionError, ErrBacktestValidation)
	})

	t.Run("no candles at all is not enough", func(t *testing.T) {
		backtestDomain, err := NewBacktestDomain(
			backtestRequest(), backtestMaxCandleCount, submittedBacktestNow)
		require.NoError(t, err)

		_, selectionError := backtestDomain.SelectInputCandles(nil)

		assert.ErrorIs(t, selectionError, ErrBacktestValidation)
	})
}

func TestBacktestDomainSimulation(t *testing.T) {
	t.Run("the conditions travel with the walk", func(t *testing.T) {
		requestDto := backtestRequest()
		requestDto.InitialCapital = decimal.NewFromInt(20000)

		backtestDomain, err := NewBacktestDomain(
			requestDto, backtestMaxCandleCount, submittedBacktestNow)
		require.NoError(t, err)

		result := backtestDomain.ReplayOver(
			[]kcandle.KCandleVo{replayedCandleAt(0, 100), replayedCandleAt(1, 110)},
			signalDomainsSaying(position.SignalBuy, position.SignalHold), nil, market.MarketDomain{})

		assert.True(t, decimal.NewFromInt(20000).Equal(result.Summary.InitialCapital))
		assert.True(t, decimal.NewFromInt(22000).Equal(result.Summary.FinalEquity),
			"final equity was %s", result.Summary.FinalEquity)
	})

	t.Run("the result says which market and stretch it actually replayed", func(t *testing.T) {
		backtestDomain, err := NewBacktestDomain(
			backtestRequest(), backtestMaxCandleCount, submittedBacktestNow)
		require.NoError(t, err)

		result := backtestDomain.ReplayOver(
			[]kcandle.KCandleVo{replayedCandleAt(0, 100), replayedCandleAt(1, 110)},
			signalDomainsSaying(position.SignalHold, position.SignalHold), nil, market.MarketDomain{})

		assert.Equal(t, "BTCUSDT", result.Symbol)
		assert.Equal(t, "1h", result.Interval)
		assert.Equal(t, replayStart, result.StartTime)
		assert.Equal(t, replayStart.Add(time.Hour), result.EndTime)
	})
}

// Declaring spot is accepted; anything else is refused rather than silently replaying a different run.
func TestBacktestDomainRefusesAnythingOtherThanSpot(t *testing.T) {
	t.Run("a request that names no trading mode is accepted", func(t *testing.T) {
		requestDto := backtestRequest()

		_, err := NewBacktestDomain(requestDto, backtestMaxCandleCount, submittedBacktestNow)

		require.NoError(t, err)
	})

	t.Run("a request saying spot out loud is accepted", func(t *testing.T) {
		requestDto := backtestRequest()
		requestDto.TradingMode = "spot"

		_, err := NewBacktestDomain(requestDto, backtestMaxCandleCount, submittedBacktestNow)

		require.NoError(t, err)
	})

	t.Run("any other set of rules is refused, and the refusal names the box", func(t *testing.T) {
		for _, declaredMode := range []string{"longShort", "leveragedLong", "shortOnly", "dayTrade"} {
			requestDto := backtestRequest()
			requestDto.TradingMode = declaredMode

			_, err := NewBacktestDomain(requestDto, backtestMaxCandleCount, submittedBacktestNow)

			require.Error(t, err, declaredMode)
			assert.ErrorIs(t, err, ErrBacktestValidation)
			fieldName, namesField := BacktestFieldName(err)
			require.True(t, namesField)
			assert.Equal(t, BacktestTradingModeField, fieldName)
		}
	})

	t.Run("borrowing is refused, and that refusal names its own box", func(t *testing.T) {
		requestDto := backtestRequest()
		requestDto.Leverage = decimal.NewFromInt(20)

		_, err := NewBacktestDomain(requestDto, backtestMaxCandleCount, submittedBacktestNow)

		require.Error(t, err)
		assert.ErrorIs(t, err, ErrBacktestValidation)
		fieldName, namesField := BacktestFieldName(err)
		require.True(t, namesField)
		assert.Equal(t, BacktestLeverageField, fieldName)
	})

	t.Run("nothing borrowed is accepted however it was written", func(t *testing.T) {
		for _, declaredLeverage := range []string{"0", "1", "1.0"} {
			requestDto := backtestRequest()
			requestDto.Leverage = decimal.RequireFromString(declaredLeverage)

			_, err := NewBacktestDomain(requestDto, backtestMaxCandleCount, submittedBacktestNow)

			require.NoError(t, err, declaredLeverage)
		}
	})

	// Checks both halves through the shared gate; the mode half matters because an undeclared request field would be silently dropped.
	t.Run("a trading strategy replay refuses another set of rules in the same words", func(t *testing.T) {
		scriptRequestDto := backtestRequest()
		scriptRequestDto.TradingMode = "longShort"
		_, scriptError := NewBacktestDomain(
			scriptRequestDto, backtestMaxCandleCount, submittedBacktestNow)
		require.Error(t, scriptError)

		strategyRequestDto := tradingStrategyBacktestRequest()
		strategyRequestDto.TradingMode = "longShort"
		_, strategyError := NewTradingStrategyBacktestDomain(
			strategyRequestDto, backtestMaxCandleCount, submittedBacktestNow)

		require.Error(t, strategyError)
		assert.Equal(t, scriptError.Error(), strategyError.Error())
		fieldName, namesField := BacktestFieldName(strategyError)
		require.True(t, namesField)
		assert.Equal(t, BacktestTradingModeField, fieldName)
	})

	t.Run("a trading strategy replay refuses borrowing in the same words", func(t *testing.T) {
		scriptRequestDto := backtestRequest()
		scriptRequestDto.Leverage = decimal.NewFromInt(20)
		_, scriptError := NewBacktestDomain(
			scriptRequestDto, backtestMaxCandleCount, submittedBacktestNow)
		require.Error(t, scriptError)

		strategyRequestDto := tradingStrategyBacktestRequest()
		strategyRequestDto.Leverage = decimal.NewFromInt(20)
		_, strategyError := NewTradingStrategyBacktestDomain(
			strategyRequestDto, backtestMaxCandleCount, submittedBacktestNow)

		require.Error(t, strategyError)
		assert.Equal(t, scriptError.Error(), strategyError.Error())
		fieldName, namesField := BacktestFieldName(strategyError)
		require.True(t, namesField)
		assert.Equal(t, BacktestLeverageField, fieldName)
	})
}

// Each replay condition is pinned by the refusal it earns, proving the value actually reached the gate instead of silently defaulting.
func TestTradingStrategyBacktestCarriesEveryReplayCondition(t *testing.T) {
	testCases := []struct {
		name           string
		breakCondition func(*TradingStrategyBacktestRequestDto)
		expectedField  string
	}{
		{
			name: "the market it replays",
			breakCondition: func(requestDto *TradingStrategyBacktestRequestDto) {
				requestDto.Symbol = ""
			},
		},
		{
			name: "the stretch it replays",
			breakCondition: func(requestDto *TradingStrategyBacktestRequestDto) {
				requestDto.EndTime = requestDto.StartTime
			},
			expectedField: BacktestTimeRangeField,
		},
		{
			name: "what the account starts with",
			breakCondition: func(requestDto *TradingStrategyBacktestRequestDto) {
				requestDto.InitialCapital = decimal.Zero
			},
			expectedField: BacktestInitialCapitalField,
		},
		{
			name: "how much each opening stakes",
			breakCondition: func(requestDto *TradingStrategyBacktestRequestDto) {
				requestDto.PositionSizingMode = "percentage"
				requestDto.PositionSizingValue = decimal.NewFromInt(500)
			},
			expectedField: BacktestPositionSizingValueField,
		},
		{
			name: "asking to borrow",
			breakCondition: func(requestDto *TradingStrategyBacktestRequestDto) {
				requestDto.Leverage = decimal.NewFromInt(20)
			},
			expectedField: BacktestLeverageField,
		},
		{
			name: "how far it will let a bet be wrong",
			breakCondition: func(requestDto *TradingStrategyBacktestRequestDto) {
				requestDto.StopLossPercentage = decimal.NewFromInt(-2)
			},
			expectedField: BacktestExitLevelsField,
		},
		{
			name: "and how far right is far enough",
			breakCondition: func(requestDto *TradingStrategyBacktestRequestDto) {
				requestDto.TakeProfitPercentage = decimal.NewFromInt(120)
			},
			expectedField: BacktestExitLevelsField,
		},
		{
			name: "what it pays to open",
			breakCondition: func(requestDto *TradingStrategyBacktestRequestDto) {
				requestDto.EntryCostPercentage = decimal.NewFromInt(-1)
			},
			expectedField: BacktestTransactionCostsField,
		},
		{
			name: "and what it pays to close",
			breakCondition: func(requestDto *TradingStrategyBacktestRequestDto) {
				requestDto.ExitCostPercentage = decimal.NewFromInt(101)
			},
			expectedField: BacktestTransactionCostsField,
		},
		{
			// Each figure is valid alone but together nothing can open; the refusal names the percentage because that is the user's knob.
			name: "a percentage that its own entry charge puts out of reach",
			breakCondition: func(requestDto *TradingStrategyBacktestRequestDto) {
				requestDto.PositionSizingMode = "percentage"
				requestDto.PositionSizingValue = decimal.NewFromInt(100)
				requestDto.EntryCostPercentage = decimal.NewFromInt(1)
			},
			expectedField: BacktestPositionSizingValueField,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			requestDto := tradingStrategyBacktestRequest()
			testCase.breakCondition(&requestDto)

			_, err := NewTradingStrategyBacktestDomain(
				requestDto, backtestMaxCandleCount, submittedBacktestNow)

			require.Error(t, err)
			assert.ErrorIs(t, err, ErrBacktestValidation)
			if testCase.expectedField == "" {
				return
			}
			fieldName, namesField := BacktestFieldName(err)
			require.True(t, namesField)
			assert.Equal(t, testCase.expectedField, fieldName)
		})
	}
}

func signalDomainsSaying(signals ...position.SignalVo) []position.SignalDomain {
	signalDomains := make([]position.SignalDomain, 0, len(signals))
	for _, signal := range signals {
		signalDomains = append(signalDomains, position.NewSignalDomain(signal))
	}

	return signalDomains
}

// The rule is shared with the strategy bots and passed on under this feature's own sentinel, which chooses the status code.
func TestABacktestSizedByAnUnknownModeIsRefusedAsABacktest(t *testing.T) {
	requestDto := backtestRequest()
	requestDto.PositionSizingMode = "martingale"

	_, refusal := NewBacktestDomain(requestDto, backtestMaxCandleCount, submittedBacktestNow)

	require.ErrorIs(t, refusal, ErrBacktestValidation)
	assert.Equal(t, "backtest validation failed: 每次開倉押多少只能是 allIn、percentage、fixedAmount 其中之一", refusal.Error())
	_, namesField := BacktestFieldName(refusal)
	assert.False(t, namesField)
}
