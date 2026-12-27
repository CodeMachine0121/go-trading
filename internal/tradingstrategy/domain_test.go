package tradingstrategy

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// sourceNamed declares one parameter and names a signal-producing script.
func sourceNamed(label string, strategyScriptID uint) TradingStrategySignalSourceWriteDto {
	return TradingStrategySignalSourceWriteDto{
		Label:               label,
		StrategyScriptID:    strategyScriptID,
		AggregationInterval: string(market.AggregationIntervalOneHour),
		DeclaredParameters:  []strategyscript.StrategyScriptParameterWriteDto{{Name: "回看根數", Kind: "lookbackCount"}},
		DeclaredResultType:  string(strategyscript.IndicatorResultTypeSignal),
	}
}

// aTradingStrategyWriteDto passes every rule, so each test changes only the field under test.
func aTradingStrategyWriteDto() TradingStrategyWriteDto {
	return TradingStrategyWriteDto{
		OwnerID: 7,
		Name:    "黃金交叉",
		SignalSources: []TradingStrategySignalSourceWriteDto{
			sourceNamed("A", 1), sourceNamed("B", 2),
		},
		BuyCondition: joining(ConditionOperatorAnd,
			comparing("A", position.SignalBuy), comparing("B", position.SignalBuy)),
		SellCondition: comparing("A", position.SignalSell),
	}
}

func TestNewTradingStrategyDomainAcceptsAWellFormedOne(t *testing.T) {
	tradingStrategy, buildError := NewTradingStrategyDomain(aTradingStrategyWriteDto())
	require.NoError(t, buildError)

	tradingStrategyEntity := tradingStrategy.ToEntity()

	assert.Equal(t, uint(7), tradingStrategyEntity.OwnerID)
	assert.Equal(t, "黃金交叉", tradingStrategyEntity.Name)
	assert.Len(t, tradingStrategyEntity.SignalSources, 2)
	require.Len(t, tradingStrategyEntity.ConditionNodes, 2)
	assert.Equal(t,
		string(TradingStrategyConditionSideBuy), tradingStrategyEntity.ConditionNodes[0].Side)
	assert.Equal(t,
		string(TradingStrategyConditionSideSell), tradingStrategyEntity.ConditionNodes[1].Side)
}

func TestNewTradingStrategyDomainKeepsNoBlanks(t *testing.T) {
	writeDto := aTradingStrategyWriteDto()
	writeDto.Name = "  黃金交叉  "
	writeDto.SignalSources[0].Label = "  A  "

	tradingStrategy, buildError := NewTradingStrategyDomain(writeDto)
	require.NoError(t, buildError)

	tradingStrategyEntity := tradingStrategy.ToEntity()
	assert.Equal(t, "黃金交叉", tradingStrategyEntity.Name)
	assert.Equal(t, "A", tradingStrategyEntity.SignalSources[0].Label)
}

// A trading strategy holds no market, interval or run state, so several bots can follow it.
func TestNewTradingStrategyDomainHoldsNothingAboutAnyMachine(t *testing.T) {
	tradingStrategy, buildError := NewTradingStrategyDomain(aTradingStrategyWriteDto())
	require.NoError(t, buildError)

	tradingStrategyEntity := tradingStrategy.ToEntity()

	assert.Zero(t, tradingStrategyEntity.ID)
	assert.NotEmpty(t, tradingStrategyEntity.SignalSources)
	assert.NotEmpty(t, tradingStrategyEntity.ConditionNodes)
}

func TestNewTradingStrategyDomainRefusals(t *testing.T) {
	testCases := []struct {
		name            string
		mutate          func(writeDto *TradingStrategyWriteDto)
		expectedMessage string
	}{
		{
			name:            "one with nobody behind it",
			mutate:          func(writeDto *TradingStrategyWriteDto) { writeDto.OwnerID = 0 },
			expectedMessage: "必須屬於一位使用者",
		},
		{
			name:            "a name of only blanks",
			mutate:          func(writeDto *TradingStrategyWriteDto) { writeDto.Name = "   " },
			expectedMessage: "取一個名稱",
		},
		{
			name: "a name one character over the limit",
			mutate: func(writeDto *TradingStrategyWriteDto) {
				writeDto.Name = strings.Repeat("名", 129)
			},
			expectedMessage: "長度上限為 128 個字",
		},
		{
			// PostgreSQL cannot store NUL in text, so it is refused as a bad name rather
			// than failing at storage.
			name:            "a name carrying a null character",
			mutate:          func(writeDto *TradingStrategyWriteDto) { writeDto.Name = "黃金\x00交叉" },
			expectedMessage: "不得包含空字元",
		},
		{
			name: "a source label longer than allowed",
			mutate: func(writeDto *TradingStrategyWriteDto) {
				writeDto.SignalSources[0].Label = strings.Repeat("代", 33)
			},
			expectedMessage: "代號長度上限為 32 個字",
		},
		{
			name: "a source label of only blanks",
			mutate: func(writeDto *TradingStrategyWriteDto) {
				writeDto.SignalSources[0].Label = "   "
			},
			expectedMessage: "都要有一個代號",
		},
		{
			name: "no signal sources at all",
			mutate: func(writeDto *TradingStrategyWriteDto) {
				writeDto.SignalSources = nil
			},
			expectedMessage: "至少要有一個信號來源",
		},
		{
			name: "two sources answering to one label",
			mutate: func(writeDto *TradingStrategyWriteDto) {
				writeDto.SignalSources[1].Label = "A"
			},
			expectedMessage: "代號 \"A\" 重複了",
		},
		{
			name: "a source naming no strategy script",
			mutate: func(writeDto *TradingStrategyWriteDto) {
				writeDto.SignalSources[0].StrategyScriptID = 0
			},
			expectedMessage: "必須指名一支策略腳本",
		},
		{
			name: "a coarseness that is not one of the six",
			mutate: func(writeDto *TradingStrategyWriteDto) {
				writeDto.SignalSources[0].AggregationInterval = "3m"
			},
			expectedMessage: "彙總刻度不對",
		},
		{
			// Caught at save time rather than as a script failure that stops every bot at run time.
			name: "a value set on a knob the strategy script never declared",
			mutate: func(writeDto *TradingStrategyWriteDto) {
				writeDto.SignalSources[0].ParameterValues = []strategyscript.StrategyScriptParameterValueDto{
					{Name: "週期", Value: 20},
				}
			},
			expectedMessage: "沒有宣告這個名字",
		},
		{
			name: "no buy condition",
			mutate: func(writeDto *TradingStrategyWriteDto) {
				writeDto.BuyCondition = TradingStrategyConditionDto{}
			},
			expectedMessage: "買入條件",
		},
		{
			name: "no sell condition",
			mutate: func(writeDto *TradingStrategyWriteDto) {
				writeDto.SellCondition = TradingStrategyConditionDto{}
			},
			expectedMessage: "賣出條件",
		},
		{
			name: "a condition naming a source this trading strategy never declared",
			mutate: func(writeDto *TradingStrategyWriteDto) {
				writeDto.BuyCondition = comparing("D", position.SignalBuy)
			},
			expectedMessage: "沒有宣告的信號來源 \"D\"",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := aTradingStrategyWriteDto()
			testCase.mutate(&writeDto)

			_, buildError := NewTradingStrategyDomain(writeDto)

			require.ErrorIs(t, buildError, ErrTradingStrategyValidation)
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

	_, buildError := NewTradingStrategyDomain(writeDto)

	require.ErrorIs(t, buildError, ErrTradingStrategyValidation)
	assert.ErrorContains(t, buildError, "信號來源上限是 10 個")
}

func TestNewTradingStrategyDomainLetsOneStrategyScriptBeTwoSources(t *testing.T) {
	writeDto := aTradingStrategyWriteDto()
	writeDto.SignalSources = []TradingStrategySignalSourceWriteDto{
		sourceNamed("A", 1), sourceNamed("B", 1),
	}
	writeDto.SignalSources[0].ParameterValues = []strategyscript.StrategyScriptParameterValueDto{{Name: "回看根數", Value: 20}}
	writeDto.SignalSources[1].ParameterValues = []strategyscript.StrategyScriptParameterValueDto{{Name: "回看根數", Value: 60}}

	tradingStrategy, buildError := NewTradingStrategyDomain(writeDto)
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

			_, buildError := NewTradingStrategyDomain(writeDto)

			require.ErrorIs(t, buildError, ErrTradingStrategyValidation)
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

			tradingStrategyDomain, buildError := NewTradingStrategyDomain(writeDto)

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

	_, buildError := NewTradingStrategyDomain(writeDto)

	require.ErrorIs(t, buildError, ErrTradingStrategyValidation)
	assert.ErrorContains(t, buildError, `信號來源 "B" 的彙總刻度不對`)
	assert.ErrorContains(t, buildError, "1m、5m、15m、1h、4h、1d")
}

func TestNewTradingStrategyDomainAcceptsASingleSourceWhateverItReads(t *testing.T) {
	writeDto := aTradingStrategyWriteDto()
	writeDto.SignalSources = []TradingStrategySignalSourceWriteDto{sourceNamed("A", 1)}
	writeDto.SignalSources[0].AggregationInterval = string(market.AggregationIntervalFiveMinutes)
	writeDto.BuyCondition = comparing("A", position.SignalBuy)

	tradingStrategy, buildError := NewTradingStrategyDomain(writeDto)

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

		_, buildError := NewTradingStrategyDomain(writeDto)

		assert.NoError(t, buildError, declaredMode)
	}
}

// Even spot, which used to be accepted on a K candle strategy, is refused: a strategy no longer holds a mode of any kind.
func TestNewTradingStrategyDomainRefusesEveryMode(t *testing.T) {
	for _, declaredMode := range []string{"spot", "SPOT", "longShort", "shortOnly", "dayTrade"} {
		writeDto := aTradingStrategyWriteDto()
		writeDto.DeclaredTradingMode = declaredMode

		_, buildError := NewTradingStrategyDomain(writeDto)

		require.Error(t, buildError, declaredMode)
		assert.ErrorIs(t, buildError, ErrTradingStrategyValidation)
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

			_, buildError := NewTradingStrategyDomain(writeDto)

			if !testCase.expectRefuse {
				assert.NoError(t, buildError)
				return
			}
			require.ErrorIs(t, buildError, ErrTradingStrategyValidation)
			assert.Contains(t, buildError.Error(), "這支策略腳本是圖表用，不能當信號來源")
		})
	}
}

// The kind rule is checked first, so a calculation script that does not speak in signals keeps its old refusal.
func TestNewTradingStrategyDomainRefusesACalculationScriptWithoutSignalsAsBefore(t *testing.T) {
	writeDto := aTradingStrategyWriteDto()
	writeDto.SignalSources[0].DeclaredUsage = "calculation"
	writeDto.SignalSources[0].DeclaredResultType = string(strategyscript.IndicatorResultTypeFloatList)

	_, buildError := NewTradingStrategyDomain(writeDto)

	require.ErrorIs(t, buildError, ErrTradingStrategyValidation)
	assert.Contains(t, buildError.Error(), "不吐訊號")
	assert.NotContains(t, buildError.Error(), "圖表用")
}

// A stored usage no one can read is refused too, rather than read as either usage.
func TestAnUnreadableStoredUsageIsRefusedAsASignalSource(t *testing.T) {
	writeDto := aTradingStrategyWriteDto()
	writeDto.SignalSources[0].DeclaredUsage = "sideways"

	_, buildError := NewTradingStrategyDomain(writeDto)

	require.ErrorIs(t, buildError, ErrTradingStrategyValidation)
	assert.Contains(t, buildError.Error(), "用途不對")
}

func contractSourceNamed(label string, strategyScriptID uint) TradingStrategySignalSourceWriteDto {
	source := sourceNamed(label, strategyScriptID)
	source.DeclaredMarketDataKind = string(market.MarketDataKindContractKCandle)

	return source
}

func aContractTradingStrategyWriteDto() TradingStrategyWriteDto {
	writeDto := aTradingStrategyWriteDto()
	writeDto.MarketDataKind = string(market.MarketDataKindContractKCandle)
	writeDto.SignalSources = []TradingStrategySignalSourceWriteDto{
		contractSourceNamed("A", 1), contractSourceNamed("B", 2),
	}

	return writeDto
}

func TestTradingStrategyMarketDataKind(t *testing.T) {
	t.Run("a contract trading strategy of contract sources is accepted", func(t *testing.T) {
		tradingStrategy, err := NewTradingStrategyDomain(aContractTradingStrategyWriteDto())

		require.NoError(t, err)
		assert.Equal(t, "contractKCandle", tradingStrategy.ToEntity().MarketDataKind)
	})

	t.Run("saying nothing about the kind is the K candle, as every trading strategy was", func(t *testing.T) {
		tradingStrategy, err := NewTradingStrategyDomain(aTradingStrategyWriteDto())

		require.NoError(t, err)
		assert.Equal(t, "kCandle", tradingStrategy.ToEntity().MarketDataKind)
	})

	testCases := []struct {
		name     string
		writeDto func() TradingStrategyWriteDto
	}{
		{
			name: "a contract trading strategy with a K candle source is refused naming it",
			writeDto: func() TradingStrategyWriteDto {
				writeDto := aContractTradingStrategyWriteDto()
				writeDto.SignalSources[0] = sourceNamed("A", 1)

				return writeDto
			},
		},
		{
			name: "a K candle trading strategy with a contract source is refused naming it",
			writeDto: func() TradingStrategyWriteDto {
				writeDto := aTradingStrategyWriteDto()
				writeDto.SignalSources[0] = contractSourceNamed("A", 1)

				return writeDto
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewTradingStrategyDomain(testCase.writeDto())

			require.ErrorIs(t, err, ErrTradingStrategyValidation)
			assert.Contains(t, err.Error(), `信號來源 "A"`)
			assert.Contains(t, err.Error(), "都要吃同一種行情")
		})
	}

	t.Run("a kind that does not exist is refused", func(t *testing.T) {
		writeDto := aTradingStrategyWriteDto()
		writeDto.MarketDataKind = "option"

		_, err := NewTradingStrategyDomain(writeDto)

		require.ErrorIs(t, err, ErrTradingStrategyValidation)
	})
}

// A trading strategy only answers buy, sell or hold; a trading mode sent with it is refused, never dropped in silence.
func TestTradingStrategyRefusesATradingMode(t *testing.T) {
	testCases := []struct {
		name         string
		writeDto     func() TradingStrategyWriteDto
		declaredMode string
	}{
		{name: "a contract trading strategy sent short only", writeDto: aContractTradingStrategyWriteDto, declaredMode: "shortOnly"},
		{name: "a contract trading strategy sent long and short", writeDto: aContractTradingStrategyWriteDto, declaredMode: "longShort"},
		{name: "a K candle trading strategy sent a mode", writeDto: aTradingStrategyWriteDto, declaredMode: "longOnly"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := testCase.writeDto()
			writeDto.DeclaredTradingMode = testCase.declaredMode

			_, err := NewTradingStrategyDomain(writeDto)

			require.ErrorIs(t, err, ErrTradingStrategyValidation)
			assert.Contains(t, err.Error(), "交易方向改由機器人在自己身上選，回測時由那一次說")
		})
	}

	t.Run("a contract trading strategy saying nothing about a mode is accepted", func(t *testing.T) {
		_, err := NewTradingStrategyDomain(aContractTradingStrategyWriteDto())

		require.NoError(t, err)
	})
}

func TestMarketDataKindOfARewrittenTradingStrategy(t *testing.T) {
	kCandleKind, err := market.NewMarketDataKindDomain("kCandle")
	require.NoError(t, err)
	contractKind, err := market.NewMarketDataKindDomain("contractKCandle")
	require.NoError(t, err)

	t.Run("a rewrite saying nothing keeps the stored kind", func(t *testing.T) {
		retained, retainError := NewTradingStrategyMarketDataKindDomain(contractKind).Retaining("")

		require.NoError(t, retainError)
		assert.Equal(t, market.MarketDataKindContractKCandle, retained.Value())
	})

	t.Run("a rewrite restating the kind changes nothing", func(t *testing.T) {
		retained, retainError := NewTradingStrategyMarketDataKindDomain(kCandleKind).Retaining("kCandle")

		require.NoError(t, retainError)
		assert.Equal(t, market.MarketDataKindKCandle, retained.Value())
	})

	t.Run("a rewrite naming the other kind is refused", func(t *testing.T) {
		_, retainError := NewTradingStrategyMarketDataKindDomain(kCandleKind).Retaining("contractKCandle")

		require.ErrorIs(t, retainError, ErrTradingStrategyValidation)
		assert.Contains(t, retainError.Error(), "行情種類建立後不得更換")
	})
}

func TestATradingStrategyOfAnUnknownKindIsRefused(t *testing.T) {
	t.Run("a trading strategy saved with a source of an unknown kind", func(t *testing.T) {
		writeDto := aTradingStrategyWriteDto()
		writeDto.SignalSources[0].DeclaredMarketDataKind = "option"

		_, err := NewTradingStrategyDomain(writeDto)

		require.ErrorIs(t, err, ErrTradingStrategyValidation)
	})

	t.Run("a rewrite naming an unknown kind", func(t *testing.T) {
		kCandleKind, err := market.NewMarketDataKindDomain("")
		require.NoError(t, err)

		_, retainError := NewTradingStrategyMarketDataKindDomain(kCandleKind).Retaining("option")

		require.ErrorIs(t, retainError, ErrTradingStrategyValidation)
	})
}

// Where a signal source breaks several rules at once, the first in this order is the one the owner reads.
func TestASignalSourceReportsTheFirstRuleItBreaks(t *testing.T) {
	breaksEverythingAfter := func(settle func(source *TradingStrategySignalSourceWriteDto)) TradingStrategySignalSourceWriteDto {
		source := TradingStrategySignalSourceWriteDto{
			AggregationInterval: "7m", DeclaredResultType: "picture", DeclaredUsage: "somewhere",
			ParameterValues: []strategyscript.StrategyScriptParameterValueDto{{Name: " 倍數 "}},
		}
		settle(&source)

		return source
	}
	named := func(source *TradingStrategySignalSourceWriteDto) { source.Label = " A " }
	withScript := func(source *TradingStrategySignalSourceWriteDto) { named(source); source.StrategyScriptID = 1 }
	withInterval := func(source *TradingStrategySignalSourceWriteDto) {
		withScript(source)
		source.AggregationInterval = "1h"
	}
	withResultType := func(source *TradingStrategySignalSourceWriteDto) {
		withInterval(source)
		source.DeclaredResultType = string(strategyscript.IndicatorResultTypeSignal)
	}
	withUsage := func(source *TradingStrategySignalSourceWriteDto) {
		withResultType(source)
		source.DeclaredUsage = "calculation"
	}
	testCases := []struct {
		name             string
		settle           func(source *TradingStrategySignalSourceWriteDto)
		expectedFragment string
	}{
		{name: "no label", settle: func(*TradingStrategySignalSourceWriteDto) {}, expectedFragment: "每一個信號來源都要有一個代號"},
		{name: "no script", settle: named, expectedFragment: `信號來源 "A" 必須指名一支策略腳本`},
		{name: "an unknown interval", settle: withScript, expectedFragment: `信號來源 "A" 的彙總刻度不對：`},
		{name: "an unknown kind of value", settle: withInterval, expectedFragment: `信號來源 "A" 指名的那支策略腳本的指標值種類不對：`},
		{name: "an unknown usage", settle: withResultType, expectedFragment: `信號來源 "A" 指名的那支策略腳本的用途不對：`},
		{name: "a knob the script does not have", settle: withUsage,
			expectedFragment: `信號來源 "A" 給了參數 " 倍數 " 的值，但它指名的那支策略腳本沒有宣告這個名字`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, refusal := NewTradingStrategySignalSourcesDomain(
				[]TradingStrategySignalSourceWriteDto{breaksEverythingAfter(testCase.settle)})

			require.ErrorIs(t, refusal, ErrTradingStrategyValidation)
			assert.Contains(t, refusal.Error(), testCase.expectedFragment)
		})
	}
}
