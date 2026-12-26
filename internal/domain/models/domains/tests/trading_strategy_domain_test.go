package domains_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// sourceNamed declares one parameter and names a signal-producing script.
func sourceNamed(label string, strategyScriptID uint) dto.TradingStrategySignalSourceWriteDto {
	return dto.TradingStrategySignalSourceWriteDto{
		Label:               label,
		StrategyScriptID:    strategyScriptID,
		AggregationInterval: string(market.AggregationIntervalOneHour),
		DeclaredParameters:  []strategyscript.StrategyScriptParameterWriteDto{{Name: "回看根數", Kind: "lookbackCount"}},
		DeclaredResultType:  string(strategyscript.IndicatorResultTypeSignal),
	}
}

// aTradingStrategyWriteDto passes every rule, so each test changes only the field under test.
func aTradingStrategyWriteDto() dto.TradingStrategyWriteDto {
	return dto.TradingStrategyWriteDto{
		OwnerID: 7,
		Name:    "黃金交叉",
		SignalSources: []dto.TradingStrategySignalSourceWriteDto{
			sourceNamed("A", 1), sourceNamed("B", 2),
		},
		BuyCondition: joining(vo.ConditionOperatorAnd,
			comparing("A", position.SignalBuy), comparing("B", position.SignalBuy)),
		SellCondition: comparing("A", position.SignalSell),
	}
}

func TestNewTradingStrategyDomainAcceptsAWellFormedOne(t *testing.T) {
	tradingStrategy, buildError := domains.NewTradingStrategyDomain(aTradingStrategyWriteDto())
	require.NoError(t, buildError)

	tradingStrategyEntity := tradingStrategy.ToEntity()

	assert.Equal(t, uint(7), tradingStrategyEntity.OwnerID)
	assert.Equal(t, "黃金交叉", tradingStrategyEntity.Name)
	assert.Len(t, tradingStrategyEntity.SignalSources, 2)
	require.Len(t, tradingStrategyEntity.ConditionNodes, 2)
	assert.Equal(t,
		string(vo.TradingStrategyConditionSideBuy), tradingStrategyEntity.ConditionNodes[0].Side)
	assert.Equal(t,
		string(vo.TradingStrategyConditionSideSell), tradingStrategyEntity.ConditionNodes[1].Side)
}

func TestNewTradingStrategyDomainKeepsNoBlanks(t *testing.T) {
	writeDto := aTradingStrategyWriteDto()
	writeDto.Name = "  黃金交叉  "
	writeDto.SignalSources[0].Label = "  A  "

	tradingStrategy, buildError := domains.NewTradingStrategyDomain(writeDto)
	require.NoError(t, buildError)

	tradingStrategyEntity := tradingStrategy.ToEntity()
	assert.Equal(t, "黃金交叉", tradingStrategyEntity.Name)
	assert.Equal(t, "A", tradingStrategyEntity.SignalSources[0].Label)
}

// A trading strategy holds no market, interval or run state, so several bots can follow it.
func TestNewTradingStrategyDomainHoldsNothingAboutAnyMachine(t *testing.T) {
	tradingStrategy, buildError := domains.NewTradingStrategyDomain(aTradingStrategyWriteDto())
	require.NoError(t, buildError)

	tradingStrategyEntity := tradingStrategy.ToEntity()

	assert.Zero(t, tradingStrategyEntity.ID)
	assert.NotEmpty(t, tradingStrategyEntity.SignalSources)
	assert.NotEmpty(t, tradingStrategyEntity.ConditionNodes)
}

func TestNewTradingStrategyDomainRefusals(t *testing.T) {
	testCases := []struct {
		name            string
		mutate          func(writeDto *dto.TradingStrategyWriteDto)
		expectedMessage string
	}{
		{
			name:            "one with nobody behind it",
			mutate:          func(writeDto *dto.TradingStrategyWriteDto) { writeDto.OwnerID = 0 },
			expectedMessage: "必須屬於一位使用者",
		},
		{
			name:            "a name of only blanks",
			mutate:          func(writeDto *dto.TradingStrategyWriteDto) { writeDto.Name = "   " },
			expectedMessage: "取一個名稱",
		},
		{
			name: "a name one character over the limit",
			mutate: func(writeDto *dto.TradingStrategyWriteDto) {
				writeDto.Name = strings.Repeat("名", 129)
			},
			expectedMessage: "長度上限為 128 個字",
		},
		{
			// PostgreSQL cannot store NUL in text, so it is refused as a bad name rather
			// than failing at storage.
			name:            "a name carrying a null character",
			mutate:          func(writeDto *dto.TradingStrategyWriteDto) { writeDto.Name = "黃金\x00交叉" },
			expectedMessage: "不得包含空字元",
		},
		{
			name: "a source label longer than allowed",
			mutate: func(writeDto *dto.TradingStrategyWriteDto) {
				writeDto.SignalSources[0].Label = strings.Repeat("代", 33)
			},
			expectedMessage: "代號長度上限為 32 個字",
		},
		{
			name: "a source label of only blanks",
			mutate: func(writeDto *dto.TradingStrategyWriteDto) {
				writeDto.SignalSources[0].Label = "   "
			},
			expectedMessage: "都要有一個代號",
		},
		{
			name: "no signal sources at all",
			mutate: func(writeDto *dto.TradingStrategyWriteDto) {
				writeDto.SignalSources = nil
			},
			expectedMessage: "至少要有一個信號來源",
		},
		{
			name: "two sources answering to one label",
			mutate: func(writeDto *dto.TradingStrategyWriteDto) {
				writeDto.SignalSources[1].Label = "A"
			},
			expectedMessage: "代號 \"A\" 重複了",
		},
		{
			name: "a source naming no strategy script",
			mutate: func(writeDto *dto.TradingStrategyWriteDto) {
				writeDto.SignalSources[0].StrategyScriptID = 0
			},
			expectedMessage: "必須指名一支策略腳本",
		},
		{
			name: "a coarseness that is not one of the six",
			mutate: func(writeDto *dto.TradingStrategyWriteDto) {
				writeDto.SignalSources[0].AggregationInterval = "3m"
			},
			expectedMessage: "彙總刻度不對",
		},
		{
			// Caught at save time rather than as a script failure that stops every bot at run time.
			name: "a value set on a knob the strategy script never declared",
			mutate: func(writeDto *dto.TradingStrategyWriteDto) {
				writeDto.SignalSources[0].ParameterValues = []strategyscript.StrategyScriptParameterValueDto{
					{Name: "週期", Value: 20},
				}
			},
			expectedMessage: "沒有宣告這個名字",
		},
		{
			name: "no buy condition",
			mutate: func(writeDto *dto.TradingStrategyWriteDto) {
				writeDto.BuyCondition = dto.TradingStrategyConditionDto{}
			},
			expectedMessage: "買入條件",
		},
		{
			name: "no sell condition",
			mutate: func(writeDto *dto.TradingStrategyWriteDto) {
				writeDto.SellCondition = dto.TradingStrategyConditionDto{}
			},
			expectedMessage: "賣出條件",
		},
		{
			name: "a condition naming a source this trading strategy never declared",
			mutate: func(writeDto *dto.TradingStrategyWriteDto) {
				writeDto.BuyCondition = comparing("D", position.SignalBuy)
			},
			expectedMessage: "沒有宣告的信號來源 \"D\"",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := aTradingStrategyWriteDto()
			testCase.mutate(&writeDto)

			_, buildError := domains.NewTradingStrategyDomain(writeDto)

			require.ErrorIs(t, buildError, domains.ErrTradingStrategyValidation)
			assert.ErrorContains(t, buildError, testCase.expectedMessage)
		})
	}
}

func TestNewTradingStrategyDomainRefusesMoreSignalSourcesThanAllowed(t *testing.T) {
	writeDto := aTradingStrategyWriteDto()
	writeDto.SignalSources = nil
	for index := range 11 {
		writeDto.SignalSources = append(
			writeDto.SignalSources, sourceNamed(string(rune('A'+index)), uint(index+1)))
	}

	_, buildError := domains.NewTradingStrategyDomain(writeDto)

	require.ErrorIs(t, buildError, domains.ErrTradingStrategyValidation)
	assert.ErrorContains(t, buildError, "信號來源上限是 10 個")
}

func TestNewTradingStrategyDomainLetsOneStrategyScriptBeTwoSources(t *testing.T) {
	writeDto := aTradingStrategyWriteDto()
	writeDto.SignalSources = []dto.TradingStrategySignalSourceWriteDto{
		sourceNamed("A", 1), sourceNamed("B", 1),
	}
	writeDto.SignalSources[0].ParameterValues = []strategyscript.StrategyScriptParameterValueDto{{Name: "回看根數", Value: 20}}
	writeDto.SignalSources[1].ParameterValues = []strategyscript.StrategyScriptParameterValueDto{{Name: "回看根數", Value: 60}}

	tradingStrategy, buildError := domains.NewTradingStrategyDomain(writeDto)
	require.NoError(t, buildError)

	signalSources := tradingStrategy.ToEntity().SignalSources
	require.Len(t, signalSources, 2)
	assert.Equal(t, uint(1), signalSources[0].StrategyScriptID)
	assert.Equal(t, uint(1), signalSources[1].StrategyScriptID)
	assert.Equal(t, 20.0, signalSources[0].ParameterValues[0].Value)
	assert.Equal(t, 60.0, signalSources[1].ParameterValues[0].Value)
}

// Only signal-kind scripts produce buy, sell or hold, so other kinds are refused as sources.
func TestNewTradingStrategyDomainRefusesASourceThatDoesNotSpeakInSignals(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		resultType string
	}{
		{name: "一個數字", resultType: string(strategyscript.IndicatorResultTypeFloat)},
		{name: "一串數字", resultType: string(strategyscript.IndicatorResultTypeFloatList)},
		{name: "一個是非", resultType: string(strategyscript.IndicatorResultTypeBool)},
		{name: "一串是非", resultType: string(strategyscript.IndicatorResultTypeBoolList)},
		{name: "什麼都沒宣告", resultType: ""},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := aTradingStrategyWriteDto()
			writeDto.SignalSources[0].DeclaredResultType = testCase.resultType

			_, buildError := domains.NewTradingStrategyDomain(writeDto)

			require.ErrorIs(t, buildError, domains.ErrTradingStrategyValidation)
			// The refusal names the source, since there may be ten of them.
			assert.ErrorContains(t, buildError, "A")
			assert.ErrorContains(t, buildError, "signal")
		})
	}
}

func TestNewTradingStrategyDomainKeepsEachSourcesOwnInterval(t *testing.T) {
	testCases := []struct {
		name              string
		intervals         []market.AggregationIntervalVo
		expectedIntervals []string
	}{
		{
			name:              "a day, four hours and fifteen minutes",
			intervals:         []market.AggregationIntervalVo{market.AggregationIntervalOneDay, market.AggregationIntervalFourHours, market.AggregationIntervalFifteenMinutes},
			expectedIntervals: []string{"1d", "4h", "15m"},
		},
		{
			name:              "two sources on one hour",
			intervals:         []market.AggregationIntervalVo{market.AggregationIntervalOneHour, market.AggregationIntervalOneHour},
			expectedIntervals: []string{"1h", "1h"},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := aTradingStrategyWriteDto()
			writeDto.SignalSources = nil
			for index, interval := range testCase.intervals {
				source := sourceNamed(string(rune('A'+index)), uint(index+1))
				source.AggregationInterval = string(interval)
				writeDto.SignalSources = append(writeDto.SignalSources, source)
			}
			writeDto.BuyCondition = comparing("A", position.SignalBuy)
			writeDto.SellCondition = comparing("A", position.SignalSell)

			tradingStrategyDomain, buildError := domains.NewTradingStrategyDomain(writeDto)

			require.NoError(t, buildError)
			savedIntervals := []string{}
			for _, source := range tradingStrategyDomain.ToEntity().SignalSources {
				savedIntervals = append(savedIntervals, source.AggregationInterval)
			}
			assert.Equal(t, testCase.expectedIntervals, savedIntervals)
		})
	}
}

func TestNewTradingStrategyDomainRefusesAnIntervalOutsideTheSix(t *testing.T) {
	writeDto := aTradingStrategyWriteDto()
	writeDto.SignalSources[1].AggregationInterval = "3h"

	_, buildError := domains.NewTradingStrategyDomain(writeDto)

	require.ErrorIs(t, buildError, domains.ErrTradingStrategyValidation)
	assert.ErrorContains(t, buildError, `信號來源 "B" 的彙總刻度不對`)
	assert.ErrorContains(t, buildError, "1m、5m、15m、1h、4h、1d")
}

func TestNewTradingStrategyDomainAcceptsASingleSourceWhateverItReads(t *testing.T) {
	writeDto := aTradingStrategyWriteDto()
	writeDto.SignalSources = []dto.TradingStrategySignalSourceWriteDto{sourceNamed("A", 1)}
	writeDto.SignalSources[0].AggregationInterval = string(market.AggregationIntervalFiveMinutes)
	writeDto.BuyCondition = comparing("A", position.SignalBuy)

	tradingStrategy, buildError := domains.NewTradingStrategyDomain(writeDto)

	require.NoError(t, buildError)
	assert.Equal(t,
		string(market.AggregationIntervalFiveMinutes),
		tradingStrategy.ToEntity().SignalSources[0].AggregationInterval)
}

// Saying nothing about a mode is the only acceptable thing to say: blanks read as nothing.
func TestNewTradingStrategyDomainAcceptsOnlySilenceAboutAMode(t *testing.T) {
	for _, declaredMode := range []string{"", "   "} {
		writeDto := aTradingStrategyWriteDto()
		writeDto.DeclaredTradingMode = declaredMode

		_, buildError := domains.NewTradingStrategyDomain(writeDto)

		assert.NoError(t, buildError, declaredMode)
	}
}

// Even spot, which used to be accepted on a K candle strategy, is refused: a strategy no longer holds a mode of any kind.
func TestNewTradingStrategyDomainRefusesEveryMode(t *testing.T) {
	for _, declaredMode := range []string{"spot", "SPOT", "longShort", "shortOnly", "dayTrade"} {
		writeDto := aTradingStrategyWriteDto()
		writeDto.DeclaredTradingMode = declaredMode

		_, buildError := domains.NewTradingStrategyDomain(writeDto)

		require.Error(t, buildError, declaredMode)
		assert.ErrorIs(t, buildError, domains.ErrTradingStrategyValidation)
		assert.Contains(t, buildError.Error(), "交易策略不再記交易模式")
	}
}

func TestNewTradingStrategyDomainRefusesAChartScriptAsASignalSource(t *testing.T) {
	testCases := []struct {
		name         string
		usage        string
		expectRefuse bool
	}{
		{name: "a calculation signal script is a source", usage: "calculation", expectRefuse: false},
		{name: "a chart script is not", usage: "chart", expectRefuse: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := aTradingStrategyWriteDto()
			writeDto.SignalSources[0].DeclaredUsage = testCase.usage

			_, buildError := domains.NewTradingStrategyDomain(writeDto)

			if !testCase.expectRefuse {
				assert.NoError(t, buildError)
				return
			}
			require.ErrorIs(t, buildError, domains.ErrTradingStrategyValidation)
			assert.Contains(t, buildError.Error(), "這支策略腳本是圖表用，不能當信號來源")
		})
	}
}

// The kind rule is checked first, so a calculation script that does not speak in signals keeps its old refusal.
func TestNewTradingStrategyDomainRefusesACalculationScriptWithoutSignalsAsBefore(t *testing.T) {
	writeDto := aTradingStrategyWriteDto()
	writeDto.SignalSources[0].DeclaredUsage = "calculation"
	writeDto.SignalSources[0].DeclaredResultType = string(strategyscript.IndicatorResultTypeFloatList)

	_, buildError := domains.NewTradingStrategyDomain(writeDto)

	require.ErrorIs(t, buildError, domains.ErrTradingStrategyValidation)
	assert.Contains(t, buildError.Error(), "不吐訊號")
	assert.NotContains(t, buildError.Error(), "圖表用")
}

// A stored usage no one can read is refused too, rather than read as either usage.
func TestAnUnreadableStoredUsageIsRefusedAsASignalSource(t *testing.T) {
	writeDto := aTradingStrategyWriteDto()
	writeDto.SignalSources[0].DeclaredUsage = "sideways"

	_, buildError := domains.NewTradingStrategyDomain(writeDto)

	require.ErrorIs(t, buildError, domains.ErrTradingStrategyValidation)
	assert.Contains(t, buildError.Error(), "用途不對")
}
