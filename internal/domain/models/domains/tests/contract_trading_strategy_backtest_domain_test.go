package domains_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

func TestSpotTradingStrategyReplayRefusesContractRules(t *testing.T) {
	t.Run("a contract trading strategy cannot be replayed on spot", func(t *testing.T) {
		requestDto := tradingStrategyBacktestRequest()
		requestDto.TradingStrategyMarketDataKind = "contractKCandle"

		_, err := domains.NewTradingStrategyBacktestDomain(requestDto, 1000, submittedBacktestStart.Add(30*24*time.Hour))

		require.ErrorIs(t, err, domains.ErrBacktestValidation)
		assert.Contains(t, err.Error(), "吃的是合約行情")
	})

	t.Run("a source saved eating contract bars is refused by name", func(t *testing.T) {
		requestDto := tradingStrategyBacktestRequest()
		requestDto.SignalSources[0].MarketDataKind = "contractKCandle"

		_, err := domains.NewTradingStrategyBacktestDomain(requestDto, 1000, submittedBacktestStart.Add(30*24*time.Hour))

		require.ErrorIs(t, err, domains.ErrBacktestValidation)
		assert.Contains(t, err.Error(), `信號來源 "A"`)
	})
}

// contractTradingStrategyReplayRequest replays a one-source strategy whose conditions are that source's own signal.
func contractTradingStrategyReplayRequest() backtest.ContractTradingStrategyBacktestRequestDto {
	return backtest.ContractTradingStrategyBacktestRequestDto{
		Symbol:    "BTCUSDT",
		StartTime: contractReplayStart,
		EndTime:   contractReplayStart.Add(24 * time.Hour),
		SignalSources: []backtest.ResolvedSignalSourceDto{
			{Label: "A", AggregationInterval: "1m", Script: "//", MarketDataKind: "contractKCandle"},
		},
		BuyCondition:                  tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "buy"},
		SellCondition:                 tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: "sell"},
		TradingStrategyMarketDataKind: "contractKCandle",
		TradingMode:                   "longOnly",
		InitialCapital:                decimal.NewFromInt(10000),
		Leverage:                      decimal.NewFromInt(5),
	}
}

func TestContractTradingStrategyBacktest(t *testing.T) {
	now := contractReplayStart.Add(30 * 24 * time.Hour)

	t.Run("a single source whose conditions are its own opinion replays exactly as the script", func(t *testing.T) {
		bars := []contractReplayBar{
			{close: 100, signal: position.SignalBuy}, {close: 110, signal: position.SignalSell},
			{close: 105, signal: position.SignalSell}, {close: 120, signal: position.SignalBuy},
		}
		tradingRules := contractReplayRules(t, contractReplaySpecification())
		strategyBacktest, err := domains.NewContractTradingStrategyBacktestDomain(
			contractTradingStrategyReplayRequest(), tradingRules, 100000, now)
		require.NoError(t, err)

		alignment, err := strategyBacktest.ContractBacktest().SelectInput(contractReplayCandles("1m", bars))
		require.NoError(t, err)
		sourceSignals := make([]position.SignalDomain, 0, len(bars))
		for _, bar := range bars {
			sourceSignals = append(sourceSignals, position.NewSignalDomain(bar.signal))
		}

		strategyResult := strategyBacktest.ReplayOver(alignment, [][]position.SignalDomain{sourceSignals}, nil)

		scriptRequest := contractReplayRequest()
		scriptRequest.Leverage = decimal.NewFromInt(5)
		scriptRequest.TradingMode = "longOnly"
		scriptResult := replayContract(t, scriptRequest, tradingRules, bars)

		assert.Equal(t, scriptResult, strategyResult)
		assert.Equal(t, "longOnly", strategyResult.TradingMode)
	})

	t.Run("the replay faces the directions it was sent, long and short when none", func(t *testing.T) {
		// A sell then a buy: short only opens the short and closes it; long-short opens the short, then reverses into a long.
		testCases := []struct {
			declaredMode  string
			wantMode      string
			wantOpenCount int
		}{
			{declaredMode: "shortOnly", wantMode: "shortOnly", wantOpenCount: 1},
			{declaredMode: "", wantMode: "longShort", wantOpenCount: 2},
		}

		for _, testCase := range testCases {
			requestDto := contractTradingStrategyReplayRequest()
			requestDto.TradingMode = testCase.declaredMode
			bars := []contractReplayBar{{close: 100, signal: position.SignalSell}, {close: 90, signal: position.SignalBuy}}
			tradingRules := contractReplayRules(t, contractReplaySpecification())
			strategyBacktest, err := domains.NewContractTradingStrategyBacktestDomain(requestDto, tradingRules, 100000, now)
			require.NoError(t, err)
			alignment, err := strategyBacktest.ContractBacktest().SelectInput(contractReplayCandles("1m", bars))
			require.NoError(t, err)

			resultDto := strategyBacktest.ReplayOver(alignment, [][]position.SignalDomain{{
				position.NewSignalDomain(position.SignalSell), position.NewSignalDomain(position.SignalBuy),
			}}, nil)

			assert.Equal(t, testCase.wantMode, resultDto.TradingMode)
			assert.Equal(t, testCase.wantOpenCount, resultDto.Summary.PositionOpenCount, testCase.wantMode)
		}
	})

	t.Run("a bar both trees hold on is a hold and is counted", func(t *testing.T) {
		requestDto := contractTradingStrategyReplayRequest()
		requestDto.SignalSources = append(requestDto.SignalSources, backtest.ResolvedSignalSourceDto{
			Label: "B", AggregationInterval: "1m", Script: "//", MarketDataKind: "contractKCandle",
		})
		requestDto.SellCondition = tradingstrategy.TradingStrategyConditionDto{SourceLabel: "B", Signal: "sell"}
		strategyBacktest, err := domains.NewContractTradingStrategyBacktestDomain(
			requestDto, contractReplayRules(t, contractReplaySpecification()), 100000, now)
		require.NoError(t, err)

		bars := []contractReplayBar{{close: 100}, {close: 100}}
		alignment, err := strategyBacktest.ContractBacktest().SelectInput(contractReplayCandles("1m", bars))
		require.NoError(t, err)

		resultDto := strategyBacktest.ReplayOver(alignment, [][]position.SignalDomain{
			{position.NewSignalDomain(position.SignalBuy), position.NewSignalDomain(position.SignalHold)},
			{position.NewSignalDomain(position.SignalSell), position.NewSignalDomain(position.SignalHold)},
		}, nil)

		assert.Equal(t, 1, resultDto.Summary.ConflictedCandleCount)
		assert.Equal(t, 0, resultDto.Summary.PositionOpenCount)
	})

	refusals := []struct {
		name          string
		mutateRequest func(*backtest.ContractTradingStrategyBacktestRequestDto)
		wantField     string
		wantText      string
	}{
		{
			name: "a trading mode no replay can face is refused",
			mutateRequest: func(requestDto *backtest.ContractTradingStrategyBacktestRequestDto) {
				requestDto.TradingMode = "sideways"
			},
			wantField: "tradingMode",
			wantText:  "合約的交易模式只能是",
		},
		{
			name: "a K candle trading strategy cannot be replayed on a contract account",
			mutateRequest: func(requestDto *backtest.ContractTradingStrategyBacktestRequestDto) {
				requestDto.TradingStrategyMarketDataKind = "kCandle"
			},
			wantText: "吃的是 K 線",
		},
		{
			name: "a source eating K candles is refused by name",
			mutateRequest: func(requestDto *backtest.ContractTradingStrategyBacktestRequestDto) {
				requestDto.SignalSources[0].MarketDataKind = "kCandle"
			},
			wantField: "signalSources",
			wantText:  `信號來源 "A"`,
		},
	}

	for _, refusal := range refusals {
		t.Run(refusal.name, func(t *testing.T) {
			requestDto := contractTradingStrategyReplayRequest()
			refusal.mutateRequest(&requestDto)

			_, err := domains.NewContractTradingStrategyBacktestDomain(
				requestDto, contractReplayRules(t, contractReplaySpecification()), 100000, now)

			require.ErrorIs(t, err, domains.ErrBacktestValidation)
			assert.Contains(t, err.Error(), refusal.wantText)
			if refusal.wantField != "" {
				fieldName, _ := domains.BacktestFieldName(err)
				assert.Equal(t, refusal.wantField, fieldName)
			}
		})
	}
}

func TestUnrecognisedKindsAndBrokenSourcesAreRefused(t *testing.T) {
	now := contractReplayStart.Add(30 * 24 * time.Hour)
	tradingRules := func(t *testing.T) position.ContractTradingRulesDomain {
		return contractReplayRules(t, contractReplaySpecification())
	}

	contractRefusals := []struct {
		name          string
		mutateRequest func(*backtest.ContractTradingStrategyBacktestRequestDto)
	}{
		{name: "a trading strategy of an unknown kind", mutateRequest: func(requestDto *backtest.ContractTradingStrategyBacktestRequestDto) {
			requestDto.TradingStrategyMarketDataKind = "option"
		}},
		{name: "a source of an unknown kind", mutateRequest: func(requestDto *backtest.ContractTradingStrategyBacktestRequestDto) {
			requestDto.SignalSources[0].MarketDataKind = "option"
		}},
		{name: "a source whose knobs cannot be declared", mutateRequest: func(requestDto *backtest.ContractTradingStrategyBacktestRequestDto) {
			requestDto.SignalSources[0].Parameters = []strategyscript.StrategyScriptParameterWriteDto{{Name: "", Kind: "lookbackCount"}}
		}},
		{name: "a source given a value for a knob it never declared", mutateRequest: func(requestDto *backtest.ContractTradingStrategyBacktestRequestDto) {
			requestDto.SignalSources[0].ParameterValues = []strategyscript.StrategyScriptParameterValueDto{{Name: "週期", Value: 20}}
		}},
		{name: "a buy condition naming an undeclared source", mutateRequest: func(requestDto *backtest.ContractTradingStrategyBacktestRequestDto) {
			requestDto.BuyCondition = tradingstrategy.TradingStrategyConditionDto{SourceLabel: "Z", Signal: "buy"}
		}},
		{name: "a sell condition naming an undeclared source", mutateRequest: func(requestDto *backtest.ContractTradingStrategyBacktestRequestDto) {
			requestDto.SellCondition = tradingstrategy.TradingStrategyConditionDto{SourceLabel: "Z", Signal: "sell"}
		}},
		{name: "a replay the contract account refuses", mutateRequest: func(requestDto *backtest.ContractTradingStrategyBacktestRequestDto) {
			requestDto.InitialCapital = decimal.Zero
		}},
	}

	for _, refusal := range contractRefusals {
		t.Run(refusal.name, func(t *testing.T) {
			requestDto := contractTradingStrategyReplayRequest()
			refusal.mutateRequest(&requestDto)

			_, err := domains.NewContractTradingStrategyBacktestDomain(requestDto, tradingRules(t), 100000, now)

			assert.Error(t, err)
		})
	}

	t.Run("a spot replay of a trading strategy of an unknown kind", func(t *testing.T) {
		requestDto := tradingStrategyBacktestRequest()
		requestDto.TradingStrategyMarketDataKind = "option"

		_, err := domains.NewTradingStrategyBacktestDomain(requestDto, 1000, now)

		require.ErrorIs(t, err, domains.ErrBacktestValidation)
	})
}

// A replay queued before the upgrade stored its mode under the old key; it replays as it was recorded.
func TestAContractStrategyReplayQueuedBeforeTheUpgradeKeepsItsMode(t *testing.T) {
	testCases := []struct {
		name         string
		storedJSON   string
		expectedMode string
	}{
		{name: "queued before the upgrade", storedJSON: `{"TradingStrategyTradingMode":"shortOnly"}`, expectedMode: "shortOnly"},
		{name: "queued after it", storedJSON: `{"TradingMode":"longOnly"}`, expectedMode: "longOnly"},
		{name: "the request's own mode wins", storedJSON: `{"TradingMode":"longOnly","TradingStrategyTradingMode":"shortOnly"}`, expectedMode: "longOnly"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			requestDto := backtest.ContractTradingStrategyBacktestRequestDto{}
			require.NoError(t, json.Unmarshal([]byte(testCase.storedJSON), &requestDto))

			assert.Equal(t, testCase.expectedMode, requestDto.ToContractBacktestRequestDto("1h").TradingMode)
		})
	}
}
