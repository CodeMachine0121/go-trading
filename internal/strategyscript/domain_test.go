package strategyscript

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// strategyScriptWriteOwnerID is set because an ownerless write is refused before any other rule.
const strategyScriptWriteOwnerID = uint(1)

// aStrategyScriptWriteDto passes every rule, so each test breaks exactly one thing.
func aStrategyScriptWriteDto() StrategyScriptWriteDto {
	return StrategyScriptWriteDto{
		OwnerID:    strategyScriptWriteOwnerID,
		Name:       "二十根均線",
		Script:     "func Calculate(candles []vo.KCandleVo) map[string]float64 { return nil }",
		ResultType: "floatList",
	}
}

func TestStrategyScriptDomain_KeepsWhatItWasGiven(t *testing.T) {
	strategyScriptDomain, err := NewStrategyScriptDomain(aStrategyScriptWriteDto())

	require.NoError(t, err)

	strategyScript := strategyScriptDomain.ToEntity()
	assert.Equal(t, "二十根均線", strategyScript.Name)
	assert.Equal(t, aStrategyScriptWriteDto().Script, strategyScript.Script)
	assert.Equal(t, "floatList", strategyScript.ResultType)
}

func TestStrategyScriptDomain_AppliesTheSameDefaultAsEverywhereElse(t *testing.T) {
	// No declared result type means one number, matching calculations.
	writeDto := aStrategyScriptWriteDto()
	writeDto.ResultType = ""

	strategyScriptDomain, err := NewStrategyScriptDomain(writeDto)

	require.NoError(t, err)
	assert.Equal(t, "float", strategyScriptDomain.ToEntity().ResultType)
}

func TestStrategyScriptDomain_NamesAreJudgedWithoutTheBlanksAroundThem(t *testing.T) {
	testCases := []struct {
		name         string
		declaredName string
		expectedName string
	}{
		{
			name:         "the blanks around a name are not part of it",
			declaredName: "　二十根均線　",
			expectedName: "二十根均線",
		},
		{
			name:         "a name of exactly the maximum length is allowed",
			declaredName: strings.Repeat("均", 128),
			expectedName: strings.Repeat("均", 128),
		},
		{
			name:         "length is counted after the blanks are dropped",
			declaredName: "  " + strings.Repeat("均", 128) + "  ",
			expectedName: strings.Repeat("均", 128),
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := aStrategyScriptWriteDto()
			writeDto.Name = testCase.declaredName

			strategyScriptDomain, err := NewStrategyScriptDomain(writeDto)

			require.NoError(t, err)
			assert.Equal(t, testCase.expectedName, strategyScriptDomain.ToEntity().Name)
		})
	}
}

func TestStrategyScriptDomain_RefusesContentThatBreaksARule(t *testing.T) {
	testCases := []struct {
		name            string
		breakIt         func(writeDto *StrategyScriptWriteDto)
		expectedMessage string
	}{
		{
			name:            "no name at all",
			breakIt:         func(writeDto *StrategyScriptWriteDto) { writeDto.Name = "" },
			expectedMessage: "必須給策略腳本取一個名稱",
		},
		{
			name:            "a name of nothing but blanks is no name",
			breakIt:         func(writeDto *StrategyScriptWriteDto) { writeDto.Name = "  　 " },
			expectedMessage: "必須給策略腳本取一個名稱",
		},
		{
			name: "a name one character over the limit",
			breakIt: func(writeDto *StrategyScriptWriteDto) {
				writeDto.Name = strings.Repeat("均", 129)
			},
			expectedMessage: "策略腳本名稱長度上限為 128 個字",
		},
		{
			name:            "no script",
			breakIt:         func(writeDto *StrategyScriptWriteDto) { writeDto.Script = "" },
			expectedMessage: "策略腳本必須帶一段指標算式",
		},
		{
			name:            "a script of nothing but blanks",
			breakIt:         func(writeDto *StrategyScriptWriteDto) { writeDto.Script = "   \n\t " },
			expectedMessage: "策略腳本必須帶一段指標算式",
		},
		{
			name:            "a result type nobody offers",
			breakIt:         func(writeDto *StrategyScriptWriteDto) { writeDto.ResultType = "string" },
			expectedMessage: "指標值種類只能是 float、floatList、bool、boolList、signal 其中之一",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := aStrategyScriptWriteDto()
			testCase.breakIt(&writeDto)

			_, err := NewStrategyScriptDomain(writeDto)

			require.ErrorIs(t, err, ErrStrategyScriptValidation)
			assert.Contains(t, err.Error(), testCase.expectedMessage)
		})
	}
}

func TestStrategyScriptDomain_SavesAScriptItCannotVouchFor(t *testing.T) {
	// Unfinished scripts must be savable; saving is not running.
	writeDto := aStrategyScriptWriteDto()
	writeDto.Script = "這根本不是一段程式碼 ¯\\_(ツ)_/¯"

	strategyScriptDomain, err := NewStrategyScriptDomain(writeDto)

	require.NoError(t, err)
	assert.Equal(t, writeDto.Script, strategyScriptDomain.ToEntity().Script)
}

func TestStrategyScriptDomain_SavesAScriptThatContradictsItsDeclaredKind(t *testing.T) {
	// Whether a script's shape matches its kind is only decided when it runs.
	writeDto := aStrategyScriptWriteDto()
	writeDto.ResultType = "bool"
	writeDto.Script = "func Calculate(candles []vo.KCandleVo) map[string]float64 { return nil }"

	strategyScriptDomain, err := NewStrategyScriptDomain(writeDto)

	require.NoError(t, err)
	assert.Equal(t, "bool", strategyScriptDomain.ToEntity().ResultType)
	assert.Equal(t, writeDto.Script, strategyScriptDomain.ToEntity().Script)
}

func TestStrategyScriptDomain_CarriesTheIdentifierItWasNamedBy(t *testing.T) {
	testCases := []struct {
		name       string
		id         uint
		expectedID uint
	}{
		{name: "no identifier means a strategy script that does not exist yet", id: 0, expectedID: 0},
		{name: "an identifier names the strategy script being rewritten", id: 7, expectedID: 7},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := aStrategyScriptWriteDto()
			writeDto.ID = testCase.id

			strategyScriptDomain, err := NewStrategyScriptDomain(writeDto)

			require.NoError(t, err)
			assert.Equal(t, testCase.expectedID, strategyScriptDomain.ToEntity().ID)
		})
	}
}

func TestStrategyScriptDomain_AcceptsTheSignalKind(t *testing.T) {
	t.Run("creating a strategy script that emits signals", func(t *testing.T) {
		writeDto := aStrategyScriptWriteDto()
		writeDto.ResultType = "signal"

		strategyScriptDomain, err := NewStrategyScriptDomain(writeDto)

		require.NoError(t, err)
		assert.Equal(t, "signal", strategyScriptDomain.ToEntity().ResultType)
		assert.True(t, strategyScriptDomain.ResultType().IsSignal())
	})

	t.Run("rewriting an existing strategy script to emit signals", func(t *testing.T) {
		writeDto := aStrategyScriptWriteDto()
		writeDto.ID = 7
		writeDto.ResultType = "signal"

		strategyScriptDomain, err := NewStrategyScriptDomain(writeDto)

		require.NoError(t, err)
		assert.Equal(t, uint(7), strategyScriptDomain.ToEntity().ID)
		assert.True(t, strategyScriptDomain.ResultType().IsSignal())
	})
}

func TestStrategyScriptDomain_HandsOutTheKindAlreadyRead(t *testing.T) {
	writeDto := aStrategyScriptWriteDto()
	writeDto.ResultType = "boolList"

	strategyScriptDomain, err := NewStrategyScriptDomain(writeDto)

	require.NoError(t, err)
	assert.Equal(t, IndicatorResultTypeBoolList, strategyScriptDomain.ResultType().Value())
	assert.True(t, strategyScriptDomain.ResultType().IsList())
}

func TestStrategyScriptDomain_ToEntityLeavesTheTimesToWhoeverSavesIt(t *testing.T) {
	strategyScriptDomain, err := NewStrategyScriptDomain(aStrategyScriptWriteDto())

	require.NoError(t, err)
	assert.True(t, strategyScriptDomain.ToEntity().CreatedAt.IsZero())
	assert.True(t, strategyScriptDomain.ToEntity().UpdatedAt.IsZero())
}

// aStrategyScriptWriteDtoUsedAs passes every rule, so each test changes only the usage.
func aStrategyScriptWriteDtoUsedAs(usage string) StrategyScriptWriteDto {
	return StrategyScriptWriteDto{
		OwnerID:    7,
		Name:       "均線",
		Script:     "package main",
		ResultType: string(IndicatorResultTypeFloatList),
		Usage:      usage,
	}
}

func TestStrategyScriptDomain_SettlesTheUsageOnCreation(t *testing.T) {
	testCases := []struct {
		name          string
		declared      string
		expectedUsage StrategyScriptUsageVo
	}{
		{name: "a chart script", declared: "chart", expectedUsage: StrategyScriptUsageChart},
		{name: "a calculation script", declared: "calculation", expectedUsage: StrategyScriptUsageCalculation},
		{name: "nothing said is a calculation script", declared: "", expectedUsage: StrategyScriptUsageCalculation},
		{name: "blanks and letter case are forgiven", declared: "  Chart ", expectedUsage: StrategyScriptUsageChart},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			strategyScript, err := NewStrategyScriptDomain(aStrategyScriptWriteDtoUsedAs(testCase.declared))

			require.NoError(t, err)
			assert.Equal(t, string(testCase.expectedUsage), strategyScript.ToEntity().Usage)
		})
	}
}

func TestStrategyScriptDomain_RefusesAUsageOutsideTheTwo(t *testing.T) {
	_, err := NewStrategyScriptDomain(aStrategyScriptWriteDtoUsedAs("backtest"))

	require.ErrorIs(t, err, ErrStrategyScriptValidation)
	assert.Contains(t, err.Error(), "策略腳本的用途只能是 chart、calculation 其中之一")
}

func TestStrategyScriptUsageDomain_LetsOnlyCalculationScriptsCompute(t *testing.T) {
	testCases := []struct {
		name         string
		declared     string
		expectRefuse bool
	}{
		{name: "a calculation script computes", declared: "calculation", expectRefuse: false},
		{name: "a chart script is refused", declared: "chart", expectRefuse: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			usage, err := NewStrategyScriptUsageDomain(testCase.declared)
			require.NoError(t, err)

			err = usage.CheckCalculation("當信號來源")

			if !testCase.expectRefuse {
				assert.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, ErrStrategyScriptUsageNotCalculation)
			assert.Contains(t, err.Error(), "這支策略腳本是圖表用，不能當信號來源")
		})
	}
}

func TestStrategyScriptMarketplaceCopyDomain_TakesTheUsageItHasWhenAdopted(t *testing.T) {
	testCases := []struct {
		name  string
		usage string
	}{
		{name: "a chart script stays a chart script", usage: "chart"},
		{name: "a calculation script stays a calculation script", usage: "calculation"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			copied := NewStrategyScriptMarketplaceCopyDomain(
				StrategyScript{Name: "動能", Usage: testCase.usage}, 2, time.Now()).
				NamedAvoiding(map[string]bool{}).ToEntity()

			assert.Equal(t, testCase.usage, copied.Usage)
		})
	}
}

func TestPublishedStrategyScript_ShowsTheScriptsCurrentUsage(t *testing.T) {
	published := PublishedStrategyScript{
		StrategyScript: StrategyScript{ID: 3, Usage: "chart"},
	}

	assert.Equal(t, "chart", published.ToDto().Usage)
}

func TestStrategyScriptMarketDataKindDomain_RefusesToRunWhereTheOtherKindOfMarketIsHandedOver(t *testing.T) {
	testCases := []struct {
		name          string
		declared      string
		expected      market.MarketDataKindVo
		expectedWords string
	}{
		{name: "a spot script named for a contract calculation", declared: "kCandle",
			expected: market.MarketDataKindContractKCandle, expectedWords: "這支策略腳本吃的是 K 線"},
		{name: "a contract script named for a spot calculation", declared: "contractKCandle",
			expected: market.MarketDataKindKCandle, expectedWords: "這支策略腳本吃的是合約行情"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			marketDataKind, err := market.NewMarketDataKindDomain(testCase.declared)
			require.NoError(t, err)

			err = NewStrategyScriptMarketDataKindDomain(marketDataKind).CheckRunnableAs(testCase.expected)

			require.ErrorIs(t, err, ErrStrategyScriptMarketDataKindMismatch)
			assert.Contains(t, err.Error(), testCase.expectedWords)
		})
	}
}

func TestStrategyScriptMarketDataKindDomain_RunsWhereItsOwnKindOfMarketIsHandedOver(t *testing.T) {
	marketDataKind, err := market.NewMarketDataKindDomain("")
	require.NoError(t, err)

	assert.NoError(t, NewStrategyScriptMarketDataKindDomain(marketDataKind).CheckRunnableAs(market.MarketDataKindKCandle))
}

func TestIndicatorResultTypeDomain_ReadsWhatWasDeclared(t *testing.T) {
	testCases := []struct {
		name                 string
		declared             string
		expectedValue        IndicatorResultTypeVo
		expectedIsList       bool
		expectedHoldsNumbers bool
		expectedIsSignal     bool
	}{
		{
			name: "one number", declared: "float", expectedValue: IndicatorResultTypeFloat,
			expectedIsList: false, expectedHoldsNumbers: true,
		},
		{
			name: "a series of numbers", declared: "floatList", expectedValue: IndicatorResultTypeFloatList,
			expectedIsList: true, expectedHoldsNumbers: true,
		},
		{
			name: "one answer", declared: "bool", expectedValue: IndicatorResultTypeBool,
			expectedIsList: false, expectedHoldsNumbers: false,
		},
		{
			name: "a series of answers", declared: "boolList", expectedValue: IndicatorResultTypeBoolList,
			expectedIsList: true, expectedHoldsNumbers: false,
		},
		{
			name: "one signal", declared: "signal", expectedValue: IndicatorResultTypeSignal,
			expectedIsList: false, expectedHoldsNumbers: false, expectedIsSignal: true,
		},
		{
			name: "nothing declared falls back to one number", declared: "",
			expectedValue: IndicatorResultTypeFloat, expectedIsList: false, expectedHoldsNumbers: true,
		},
		{
			name: "surrounding blanks and letter case are forgiven", declared: "  FloatList ",
			expectedValue: IndicatorResultTypeFloatList, expectedIsList: true, expectedHoldsNumbers: true,
		},
		{
			name:          "surrounding blanks and letter case are forgiven for the signal kind too",
			declared:      "  SIGNAL ",
			expectedValue: IndicatorResultTypeSignal, expectedIsSignal: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			resultType, err := NewIndicatorResultTypeDomain(testCase.declared)

			require.NoError(t, err)
			assert.Equal(t, testCase.expectedValue, resultType.Value())
			assert.Equal(t, testCase.expectedIsList, resultType.IsList())
			assert.Equal(t, testCase.expectedHoldsNumbers, resultType.HoldsNumbers())
			assert.Equal(t, testCase.expectedIsSignal, resultType.IsSignal())
		})
	}
}

func TestIndicatorResultTypeDomain_RefusesAnythingElse(t *testing.T) {
	for _, declared := range []string{"string", "int", "float64", "[]float64", "list"} {
		t.Run(declared, func(t *testing.T) {
			_, err := NewIndicatorResultTypeDomain(declared)

			// The wrapping sentinel is asserted by the callers that wrap this error.
			require.Error(t, err)
			assert.Contains(t, err.Error(), "指標值種類只能是")
			assert.Contains(t, err.Error(), "float、floatList、bool、boolList、signal")
		})
	}
}

func TestIndicatorResultTypeDomain_ScriptResultShapeSpellsOutWhatAScriptMustHandBack(t *testing.T) {
	testCases := []struct {
		declared      string
		expectedShape string
	}{
		{declared: "float", expectedShape: "map[string]float64"},
		{declared: "floatList", expectedShape: "map[string][]float64"},
		{declared: "bool", expectedShape: "map[string]bool"},
		{declared: "boolList", expectedShape: "map[string][]bool"},
		{declared: "signal", expectedShape: "indicator.Signal"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.declared, func(t *testing.T) {
			resultType, err := NewIndicatorResultTypeDomain(testCase.declared)

			require.NoError(t, err)
			assert.Equal(t, testCase.expectedShape, resultType.ScriptResultShape())
		})
	}
}

func TestStrategyScriptMarketDataKindDomain_AScriptIsReplayableOnlyOverTheKindItEats(t *testing.T) {
	contractKind, err := market.NewMarketDataKindDomain("contractKCandle")
	require.NoError(t, err)

	assert.NoError(t, NewStrategyScriptMarketDataKindDomain(contractKind).CheckReplayableAs(market.MarketDataKindContractKCandle))

	mismatch := NewStrategyScriptMarketDataKindDomain(contractKind).CheckReplayableAs(market.MarketDataKindKCandle)
	require.ErrorIs(t, mismatch, ErrStrategyScriptMarketDataKindMismatch)
	assert.Contains(t, mismatch.Error(), "吃的是合約行情")
}
