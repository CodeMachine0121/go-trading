package backtest

import (
	"encoding/json"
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

func aPacedReplayRequest(
	replayStart time.Time, sources ...ResolvedSignalSourceDto,
) TradingStrategyBacktestRequestDto {
	return TradingStrategyBacktestRequestDto{
		Symbol:                        "BTCUSDT",
		StartTime:                     replayStart,
		EndTime:                       replayStart.Add(24 * time.Hour),
		SignalSources:                 sources,
		BuyCondition:                  tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: string(position.SignalBuy)},
		SellCondition:                 tradingstrategy.TradingStrategyConditionDto{SourceLabel: "A", Signal: string(position.SignalSell)},
		InitialCapital:                decimal.NewFromInt(10000),
		PositionSizingMode:            string(position.PositionSizingModeAllIn),
		TradingStrategyMarketDataKind: string(market.MarketDataKindKCandle),
	}
}

func aSourceLookingBack(label string, interval market.AggregationIntervalVo, lookbackCount int) ResolvedSignalSourceDto {
	source := ResolvedSignalSourceDto{
		Label:               label,
		AggregationInterval: string(interval),
		Script:              "//",
		MarketDataKind:      string(market.MarketDataKindKCandle),
	}
	if lookbackCount > 0 {
		source.Parameters = []strategyscript.StrategyScriptParameterWriteDto{
			{Name: "回看", Kind: "lookbackCount", DefaultValue: float64(lookbackCount)},
		}
	}

	return source
}

func TestTradingStrategyBacktestDomain_ReadsEnoughForTheCoarsestSourceOnItsFirstPaceBar(t *testing.T) {
	replayStart := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)

	backtestDomain, err := NewTradingStrategyBacktestDomain(aPacedReplayRequest(replayStart,
		aSourceLookingBack("A", market.AggregationIntervalFifteenMinutes, 100),
		aSourceLookingBack("B", market.AggregationIntervalOneDay, 80),
	), 50000, replayStart.Add(48*time.Hour))

	require.NoError(t, err)
	assert.Equal(t, replayStart.Add(-80*24*time.Hour), backtestDomain.Backtest().KCandleQuery().StartTime())
}

func TestTradingStrategyBacktestDomain_StartsTheReadOnAWholeCoarsestBar(t *testing.T) {
	replayStart := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)

	backtestDomain, err := NewTradingStrategyBacktestDomain(aPacedReplayRequest(replayStart,
		aSourceLookingBack("A", market.AggregationIntervalFifteenMinutes, 10),
		aSourceLookingBack("B", market.AggregationIntervalOneDay, 0),
	), 50000, replayStart.Add(48*time.Hour))

	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC), backtestDomain.Backtest().KCandleQuery().StartTime())
}

func TestTradingStrategyBacktestDomain_OnOneIntervalReadsAsBefore(t *testing.T) {
	replayStart := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)

	backtestDomain, err := NewTradingStrategyBacktestDomain(aPacedReplayRequest(replayStart,
		aSourceLookingBack("A", market.AggregationIntervalFifteenMinutes, 100),
		aSourceLookingBack("B", market.AggregationIntervalFifteenMinutes, 40),
	), 50000, replayStart.Add(48*time.Hour))

	require.NoError(t, err)
	assert.Equal(t, replayStart.Add(-100*15*time.Minute), backtestDomain.Backtest().KCandleQuery().StartTime())
}

func TestTradingStrategyBacktestDomain_RefusesACoarseLookbackBeyondOneReplay(t *testing.T) {
	replayStart := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)

	_, err := NewTradingStrategyBacktestDomain(aPacedReplayRequest(replayStart,
		aSourceLookingBack("A", market.AggregationIntervalFifteenMinutes, 10),
		aSourceLookingBack("B", market.AggregationIntervalOneDay, 600),
	), 50000, replayStart.Add(48*time.Hour))

	require.ErrorIs(t, err, ErrBacktestValidation)
	assert.ErrorContains(t, err, "57600")
	assert.ErrorContains(t, err, "最多 50000 根")
	assert.ErrorContains(t, err, "回看根數")
	assert.ErrorContains(t, err, "縮短重演期間")
}

func TestTradingStrategyBacktestDomain_HandsACoarserSourceOnlyItsFinishedBars(t *testing.T) {
	replayStart := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	requestDto := aPacedReplayRequest(replayStart,
		aSourceLookingBack("A", market.AggregationIntervalOneHour, 1),
		aSourceLookingBack("B", market.AggregationIntervalFourHours, 0),
	)
	requestDto.EndTime = replayStart.Add(7 * time.Hour)
	backtestDomain, err := NewTradingStrategyBacktestDomain(requestDto, 50000, replayStart.Add(48*time.Hour))
	require.NoError(t, err)

	kCandles := []kcandle.KCandle{}
	for hour := range 7 {
		price := decimal.NewFromInt(int64(100 + hour))
		kCandles = append(kCandles, kcandle.KCandle{
			Symbol: "BTCUSDT", OpenTime: replayStart.Add(time.Duration(hour) * time.Hour),
			Open: price, High: price, Low: price, Close: price,
		})
	}

	fourHourCandles := backtestDomain.SourceCandles(1, SpotReplayCandlesVo{KCandles: kCandles})

	require.Len(t, fourHourCandles, 1)
	assert.Equal(t, replayStart.Unix(), fourHourCandles[0].OpenTimeUnixSeconds)
}

func TestTradingStrategyBacktestDomain_RefusesAStrategyWithoutSources(t *testing.T) {
	replayStart := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)

	_, err := NewTradingStrategyBacktestDomain(
		aPacedReplayRequest(replayStart), 50000, replayStart.Add(48*time.Hour))

	require.ErrorIs(t, err, ErrBacktestValidation)
	assert.ErrorContains(t, err, "這一份交易策略沒有任何信號來源")
}

func intervalOf(t *testing.T, declared market.AggregationIntervalVo) market.AggregationIntervalDomain {
	t.Helper()
	interval, err := market.NewAggregationIntervalDomain(string(declared))
	require.NoError(t, err)

	return interval
}

func TestReplayPaceDomain_IsTheFinestSourceInterval(t *testing.T) {
	testCases := []struct {
		name              string
		sourceIntervals   []market.AggregationIntervalVo
		expectedPace      market.AggregationIntervalVo
		expectedCoarsest  market.AggregationIntervalVo
		expectedMixesThem bool
	}{
		{
			name:              "a day, four hours and fifteen minutes pace at fifteen minutes",
			sourceIntervals:   []market.AggregationIntervalVo{market.AggregationIntervalOneDay, market.AggregationIntervalFourHours, market.AggregationIntervalFifteenMinutes},
			expectedPace:      market.AggregationIntervalFifteenMinutes,
			expectedCoarsest:  market.AggregationIntervalOneDay,
			expectedMixesThem: true,
		},
		{
			name:              "a day and four hours pace at four hours",
			sourceIntervals:   []market.AggregationIntervalVo{market.AggregationIntervalOneDay, market.AggregationIntervalFourHours},
			expectedPace:      market.AggregationIntervalFourHours,
			expectedCoarsest:  market.AggregationIntervalOneDay,
			expectedMixesThem: true,
		},
		{
			name:              "all on one hour pace at one hour",
			sourceIntervals:   []market.AggregationIntervalVo{market.AggregationIntervalOneHour, market.AggregationIntervalOneHour},
			expectedPace:      market.AggregationIntervalOneHour,
			expectedCoarsest:  market.AggregationIntervalOneHour,
			expectedMixesThem: false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			intervals := []market.AggregationIntervalDomain{}
			lookbackCounts := []int{}
			for _, declared := range testCase.sourceIntervals {
				intervals = append(intervals, intervalOf(t, declared))
				lookbackCounts = append(lookbackCounts, 0)
			}

			pace := NewReplayPaceDomain(intervals, lookbackCounts)

			assert.Equal(t, testCase.expectedPace, pace.Interval().Value())
			assert.Equal(t, testCase.expectedCoarsest, pace.CoarsestInterval().Value())
			assert.Equal(t, testCase.expectedMixesThem, pace.MixesIntervals())
		})
	}
}

func TestReplayPaceDomain_CountsEachLookbackInItsOwnInterval(t *testing.T) {
	testCases := []struct {
		name            string
		sourceIntervals []market.AggregationIntervalVo
		lookbackCounts  []int
		expectedWarmup  int
	}{
		{
			name:            "eighty days outweigh a hundred quarter hours",
			sourceIntervals: []market.AggregationIntervalVo{market.AggregationIntervalOneDay, market.AggregationIntervalFifteenMinutes},
			lookbackCounts:  []int{80, 100},
			expectedWarmup:  80 * 96,
		},
		{
			name:            "on one interval the warm-up is the largest look-back",
			sourceIntervals: []market.AggregationIntervalVo{market.AggregationIntervalFifteenMinutes, market.AggregationIntervalFifteenMinutes},
			lookbackCounts:  []int{100, 40},
			expectedWarmup:  100,
		},
		{
			name:            "nothing declared needs no warm-up",
			sourceIntervals: []market.AggregationIntervalVo{market.AggregationIntervalOneDay, market.AggregationIntervalOneHour},
			lookbackCounts:  []int{0, 0},
			expectedWarmup:  0,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			intervals := []market.AggregationIntervalDomain{}
			for _, declared := range testCase.sourceIntervals {
				intervals = append(intervals, intervalOf(t, declared))
			}

			pace := NewReplayPaceDomain(intervals, testCase.lookbackCounts)

			assert.Equal(t, testCase.expectedWarmup, pace.WarmupBarCount())
		})
	}
}

func TestReplayPaceDomain_HearsACoarserSourceOnlyFromItsFinishedBars(t *testing.T) {
	day := intervalOf(t, market.AggregationIntervalOneDay)
	quarterHour := intervalOf(t, market.AggregationIntervalFifteenMinutes)
	pace := NewReplayPaceDomain(
		[]market.AggregationIntervalDomain{day, quarterHour}, []int{0, 0})

	marchSecond := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	marchThird := time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC)
	dailyOpenTimes := []time.Time{marchSecond, marchThird}
	dailySignals := []position.SignalDomain{
		position.NewSignalDomain(position.SignalBuy), position.NewSignalDomain(position.SignalSell),
	}

	testCases := []struct {
		name           string
		paceBarOpen    time.Time
		expectedSignal position.SignalVo
	}{
		{
			name:           "the first quarter of a new day hears the day just finished",
			paceBarOpen:    marchThird,
			expectedSignal: position.SignalBuy,
		},
		{
			name:           "the last quarter of a day closes that very day",
			paceBarOpen:    marchThird.Add(23*time.Hour + 45*time.Minute),
			expectedSignal: position.SignalSell,
		},
		{
			name:           "the quarter before the last still hears the day before",
			paceBarOpen:    marchThird.Add(23*time.Hour + 30*time.Minute),
			expectedSignal: position.SignalBuy,
		},
		{
			name:           "before any daily bar has finished it holds",
			paceBarOpen:    marchSecond.Add(23*time.Hour + 30*time.Minute),
			expectedSignal: position.SignalHold,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			signals := pace.SignalsAtPace(day, dailyOpenTimes, dailySignals, []time.Time{testCase.paceBarOpen})

			require.Len(t, signals, 1)
			assert.Equal(t, testCase.expectedSignal, signals[0].Value())
		})
	}
}

func TestTradingStrategyBacktestDomain_SpotTradingStrategyReplayRefusesContractRules(t *testing.T) {
	t.Run("a contract trading strategy cannot be replayed on spot", func(t *testing.T) {
		requestDto := tradingStrategyBacktestRequest()
		requestDto.TradingStrategyMarketDataKind = "contractKCandle"

		_, err := NewTradingStrategyBacktestDomain(requestDto, 1000, submittedBacktestStart.Add(30*24*time.Hour))

		require.ErrorIs(t, err, ErrBacktestValidation)
		assert.Contains(t, err.Error(), "吃的是合約行情")
	})

	t.Run("a source saved eating contract bars is refused by name", func(t *testing.T) {
		requestDto := tradingStrategyBacktestRequest()
		requestDto.SignalSources[0].MarketDataKind = "contractKCandle"

		_, err := NewTradingStrategyBacktestDomain(requestDto, 1000, submittedBacktestStart.Add(30*24*time.Hour))

		require.ErrorIs(t, err, ErrBacktestValidation)
		assert.Contains(t, err.Error(), `信號來源 "A"`)
	})
}

// contractTradingStrategyReplayRequest replays a one-source strategy whose conditions are that source's own signal.
func contractTradingStrategyReplayRequest() ContractTradingStrategyBacktestRequestDto {
	return ContractTradingStrategyBacktestRequestDto{
		Symbol:    "BTCUSDT",
		StartTime: contractReplayStart,
		EndTime:   contractReplayStart.Add(24 * time.Hour),
		SignalSources: []ResolvedSignalSourceDto{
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

func TestContractTradingStrategyBacktestDomain_ReplayOver(t *testing.T) {
	now := contractReplayStart.Add(30 * 24 * time.Hour)

	t.Run("a single source whose conditions are its own opinion replays exactly as the script", func(t *testing.T) {
		bars := []contractReplayBar{
			{close: 100, signal: position.SignalBuy}, {close: 110, signal: position.SignalSell},
			{close: 105, signal: position.SignalSell}, {close: 120, signal: position.SignalBuy},
		}
		tradingRules := contractReplayRules(t, contractReplaySpecification())
		strategyBacktest, err := NewContractTradingStrategyBacktestDomain(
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
		// A sell then a buy: short only opens the short and closes it; long-short opens the short, then reverses into a
		// long.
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
			strategyBacktest, err := NewContractTradingStrategyBacktestDomain(requestDto, tradingRules, 100000, now)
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
		requestDto.SignalSources = append(requestDto.SignalSources, ResolvedSignalSourceDto{
			Label: "B", AggregationInterval: "1m", Script: "//", MarketDataKind: "contractKCandle",
		})
		requestDto.SellCondition = tradingstrategy.TradingStrategyConditionDto{SourceLabel: "B", Signal: "sell"}
		strategyBacktest, err := NewContractTradingStrategyBacktestDomain(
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
		mutateRequest func(*ContractTradingStrategyBacktestRequestDto)
		wantField     string
		wantText      string
	}{
		{
			name: "a trading mode no replay can face is refused",
			mutateRequest: func(requestDto *ContractTradingStrategyBacktestRequestDto) {
				requestDto.TradingMode = "sideways"
			},
			wantField: "tradingMode",
			wantText:  "合約的交易模式只能是",
		},
		{
			name: "a K candle trading strategy cannot be replayed on a contract account",
			mutateRequest: func(requestDto *ContractTradingStrategyBacktestRequestDto) {
				requestDto.TradingStrategyMarketDataKind = "kCandle"
			},
			wantText: "吃的是 K 線",
		},
		{
			name: "a source eating K candles is refused by name",
			mutateRequest: func(requestDto *ContractTradingStrategyBacktestRequestDto) {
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

			_, err := NewContractTradingStrategyBacktestDomain(
				requestDto, contractReplayRules(t, contractReplaySpecification()), 100000, now)

			require.ErrorIs(t, err, ErrBacktestValidation)
			assert.Contains(t, err.Error(), refusal.wantText)
			if refusal.wantField != "" {
				fieldName, _ := BacktestFieldName(err)
				assert.Equal(t, refusal.wantField, fieldName)
			}
		})
	}
}

func TestContractTradingStrategyBacktestDomain_UnrecognisedKindsAndBrokenSourcesAreRefused(t *testing.T) {
	now := contractReplayStart.Add(30 * 24 * time.Hour)
	tradingRules := func(t *testing.T) position.ContractTradingRulesDomain {
		return contractReplayRules(t, contractReplaySpecification())
	}

	contractRefusals := []struct {
		name          string
		mutateRequest func(*ContractTradingStrategyBacktestRequestDto)
	}{
		{name: "a trading strategy of an unknown kind", mutateRequest: func(requestDto *ContractTradingStrategyBacktestRequestDto) {
			requestDto.TradingStrategyMarketDataKind = "option"
		}},
		{name: "a source of an unknown kind", mutateRequest: func(requestDto *ContractTradingStrategyBacktestRequestDto) {
			requestDto.SignalSources[0].MarketDataKind = "option"
		}},
		{name: "a source whose knobs cannot be declared", mutateRequest: func(requestDto *ContractTradingStrategyBacktestRequestDto) {
			requestDto.SignalSources[0].Parameters = []strategyscript.StrategyScriptParameterWriteDto{{Name: "", Kind: "lookbackCount"}}
		}},
		{name: "a source given a value for a knob it never declared", mutateRequest: func(requestDto *ContractTradingStrategyBacktestRequestDto) {
			requestDto.SignalSources[0].ParameterValues = []strategyscript.StrategyScriptParameterValueDto{{Name: "週期", Value: 20}}
		}},
		{name: "a buy condition naming an undeclared source", mutateRequest: func(requestDto *ContractTradingStrategyBacktestRequestDto) {
			requestDto.BuyCondition = tradingstrategy.TradingStrategyConditionDto{SourceLabel: "Z", Signal: "buy"}
		}},
		{name: "a sell condition naming an undeclared source", mutateRequest: func(requestDto *ContractTradingStrategyBacktestRequestDto) {
			requestDto.SellCondition = tradingstrategy.TradingStrategyConditionDto{SourceLabel: "Z", Signal: "sell"}
		}},
		{name: "a replay the contract account refuses", mutateRequest: func(requestDto *ContractTradingStrategyBacktestRequestDto) {
			requestDto.InitialCapital = decimal.Zero
		}},
	}

	for _, refusal := range contractRefusals {
		t.Run(refusal.name, func(t *testing.T) {
			requestDto := contractTradingStrategyReplayRequest()
			refusal.mutateRequest(&requestDto)

			_, err := NewContractTradingStrategyBacktestDomain(requestDto, tradingRules(t), 100000, now)

			assert.Error(t, err)
		})
	}

	t.Run("a spot replay of a trading strategy of an unknown kind", func(t *testing.T) {
		requestDto := tradingStrategyBacktestRequest()
		requestDto.TradingStrategyMarketDataKind = "option"

		_, err := NewTradingStrategyBacktestDomain(requestDto, 1000, now)

		require.ErrorIs(t, err, ErrBacktestValidation)
	})
}

// A replay queued before the upgrade stored its mode under the old key; it replays as it was recorded.
func TestContractTradingStrategyBacktestRequestDto_AContractStrategyReplayQueuedBeforeTheUpgradeKeepsItsMode(t *testing.T) {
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
			requestDto := ContractTradingStrategyBacktestRequestDto{}
			require.NoError(t, json.Unmarshal([]byte(testCase.storedJSON), &requestDto))

			assert.Equal(t, testCase.expectedMode, requestDto.ToContractBacktestRequestDto("1h").TradingMode)
		})
	}
}
