package strategyscript

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func lookbackCountParameter(name string, defaultValue float64) StrategyScriptParameterWriteDto {
	return StrategyScriptParameterWriteDto{Name: name, Kind: "lookbackCount", DefaultValue: defaultValue}
}

func numberParameter(name string, defaultValue float64) StrategyScriptParameterWriteDto {
	return StrategyScriptParameterWriteDto{Name: name, Kind: "number", DefaultValue: defaultValue}
}

func booleanParameter(name string, defaultValue float64) StrategyScriptParameterWriteDto {
	return StrategyScriptParameterWriteDto{Name: name, Kind: "boolean", DefaultValue: defaultValue}
}

func parametersOf(t *testing.T, declared ...StrategyScriptParameterWriteDto) StrategyScriptParametersDomain {
	t.Helper()

	parameters, err := NewStrategyScriptParametersDomain(declared)
	require.NoError(t, err)

	return parameters
}

func TestStrategyScriptParametersDomain_DeclaringParametersRefusesWhatCannotBeOne(t *testing.T) {
	testCases := []struct {
		name             string
		declared         []StrategyScriptParameterWriteDto
		expectedFragment string
	}{
		{
			name:             "同一支策略腳本內名稱不得重複",
			declared:         []StrategyScriptParameterWriteDto{lookbackCountParameter("期數", 20), numberParameter("期數", 2)},
			expectedFragment: "重複",
		},
		{
			name:             "名稱不得為空白",
			declared:         []StrategyScriptParameterWriteDto{lookbackCountParameter("   ", 20)},
			expectedFragment: "不得為空白",
		},
		{
			name:             "回看根數必須大於零",
			declared:         []StrategyScriptParameterWriteDto{lookbackCountParameter("期數", 0)},
			expectedFragment: "大於零的整數",
		},
		{
			name:             "回看根數必須是整數",
			declared:         []StrategyScriptParameterWriteDto{lookbackCountParameter("期數", 20.5)},
			expectedFragment: "大於零的整數",
		},
		{
			name:             "名稱太長",
			declared:         []StrategyScriptParameterWriteDto{lookbackCountParameter(strings.Repeat("長", 65), 20)},
			expectedFragment: "超過 64 個字",
		},
		{
			name: "種類只有那兩種",
			declared: []StrategyScriptParameterWriteDto{
				{Name: "期數", Kind: "somethingElse", DefaultValue: 20}},
			expectedFragment: "不在可宣告的種類之內",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewStrategyScriptParametersDomain(testCase.declared)

			require.ErrorIs(t, err, ErrStrategyScriptParameterValidation)
			assert.Contains(t, err.Error(), testCase.expectedFragment)
		})
	}
}

func TestStrategyScriptParametersDomain_DeclaringParametersAcceptsWhatItShould(t *testing.T) {
	t.Run("名稱前後的空白不予保留", func(t *testing.T) {
		parameters := parametersOf(t, lookbackCountParameter("  期數  ", 20))

		lookbackCount, isDeclared := parameters.LookbackCountOf("期數")
		assert.True(t, isDeclared)
		assert.Equal(t, 20, lookbackCount)
	})

	t.Run("數值不限正負與小數——系統本來就不解讀它", func(t *testing.T) {
		parameters := parametersOf(t, numberParameter("偏移", -1.5))

		number, isDeclared := parameters.NumberOf("偏移")
		assert.True(t, isDeclared)
		assert.InDelta(t, -1.5, number, 0)
	})

	t.Run("一個參數都不宣告是合法的一份", func(t *testing.T) {
		parameters := parametersOf(t)

		assert.Equal(t, 0, parameters.MaximumLookbackCount())
		assert.Empty(t, parameters.ToDtos())
	})
}

// This number decides how many K candles are read.
func TestStrategyScriptParametersDomain_MaximumLookbackCountLooksOnlyAtLookbackCounts(t *testing.T) {
	testCases := []struct {
		name     string
		declared []StrategyScriptParameterWriteDto
		expected int
	}{
		{name: "一個都沒有就是零", declared: nil, expected: 0},
		{
			name:     "只有數值也是零——數值跟拿幾根無關",
			declared: []StrategyScriptParameterWriteDto{numberParameter("倍數", 999)},
			expected: 0,
		},
		{
			name:     "只看最大的那一個",
			declared: []StrategyScriptParameterWriteDto{lookbackCountParameter("快線", 20), lookbackCountParameter("慢線", 100), lookbackCountParameter("中線", 50)},
			expected: 100,
		},
		{
			name:     "數值再大也不算進來",
			declared: []StrategyScriptParameterWriteDto{lookbackCountParameter("期數", 20), numberParameter("倍數", 5000)},
			expected: 20,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.expected, parametersOf(t, testCase.declared...).MaximumLookbackCount())
		})
	}
}

func TestStrategyScriptParametersDomain_ReplayWindowStartReadsNoMoreThanTheDeclaredLookback(t *testing.T) {
	testCases := []struct {
		name     string
		declared []StrategyScriptParameterWriteDto
		barCount int
		expected int
	}{
		{name: "沒宣告回看根數就從頭看起", declared: nil, barCount: 500, expected: 0},
		{
			name:     "累積的根數還不到回看根數時從頭看起",
			declared: []StrategyScriptParameterWriteDto{lookbackCountParameter("期數", 100)},
			barCount: 60,
			expected: 0,
		},
		{
			name:     "正好等於回看根數時從頭看起",
			declared: []StrategyScriptParameterWriteDto{lookbackCountParameter("期數", 100)},
			barCount: 100,
			expected: 0,
		},
		{
			name:     "超過回看根數時只看最後那幾根",
			declared: []StrategyScriptParameterWriteDto{lookbackCountParameter("期數", 100)},
			barCount: 101,
			expected: 1,
		},
		{
			name:     "以最大的回看根數為準",
			declared: []StrategyScriptParameterWriteDto{lookbackCountParameter("快線", 20), lookbackCountParameter("慢線", 100)},
			barCount: 500,
			expected: 400,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.expected,
				parametersOf(t, testCase.declared...).ReplayWindowStart(testCase.barCount))
		})
	}
}

// Applying values does four things at once, so a caller neither has to order them nor can miss one.
func TestStrategyScriptParametersDomain_ApplyingThisRunsValues(t *testing.T) {
	t.Run("給了值就用給的", func(t *testing.T) {
		applied, err := parametersOf(t, lookbackCountParameter("期數", 20)).
			Applying([]StrategyScriptParameterValueDto{{Name: "期數", Value: 50}})

		require.NoError(t, err)
		lookbackCount, _ := applied.LookbackCountOf("期數")
		assert.Equal(t, 50, lookbackCount)
	})

	t.Run("沒給值就用宣告的預設值", func(t *testing.T) {
		applied, err := parametersOf(t, lookbackCountParameter("期數", 20)).
			Applying(nil)

		require.NoError(t, err)
		lookbackCount, _ := applied.LookbackCountOf("期數")
		assert.Equal(t, 20, lookbackCount)
	})

	t.Run("給了沒有宣告的名稱就整次拒絕", func(t *testing.T) {
		// Ignoring it in silence would let people believe the change had an effect.
		_, err := parametersOf(t, lookbackCountParameter("期數", 20)).
			Applying([]StrategyScriptParameterValueDto{{Name: "週期", Value: 50}})

		require.ErrorIs(t, err, ErrStrategyScriptParameterValidation)
		assert.Contains(t, err.Error(), "週期")
	})

	t.Run("給的回看根數不合法就整次拒絕", func(t *testing.T) {
		_, err := parametersOf(t, lookbackCountParameter("期數", 20)).
			Applying([]StrategyScriptParameterValueDto{{Name: "期數", Value: 0}})

		require.ErrorIs(t, err, ErrStrategyScriptParameterValidation)
		assert.Contains(t, err.Error(), "大於零的整數")
	})

	t.Run("套值之後最大回看根數跟著變——要拿幾根就是照這個算的", func(t *testing.T) {
		applied, err := parametersOf(t, lookbackCountParameter("期數", 20)).
			Applying([]StrategyScriptParameterValueDto{{Name: "期數", Value: 100}})

		require.NoError(t, err)
		assert.Equal(t, 100, applied.MaximumLookbackCount())
	})

	t.Run("沒有人取用的參數值不是錯誤", func(t *testing.T) {
		// The system cannot know which names the script uses.
		applied, err := parametersOf(t, lookbackCountParameter("期數", 20)).
			Applying([]StrategyScriptParameterValueDto{{Name: "期數", Value: 50}})

		require.NoError(t, err)
		assert.Len(t, applied.ToDtos(), 1)
	})
}

// The second return value keeps a name that does not match apart from a broken script.
func TestStrategyScriptParametersDomain_ReadingAParameterSaysWhetherItWasDeclared(t *testing.T) {
	parameters := parametersOf(t, lookbackCountParameter("期數", 20), numberParameter("倍數", 2))

	t.Run("宣告過的回得出值", func(t *testing.T) {
		lookbackCount, isDeclared := parameters.LookbackCountOf("期數")
		assert.True(t, isDeclared)
		assert.Equal(t, 20, lookbackCount)

		number, isNumberDeclared := parameters.NumberOf("倍數")
		assert.True(t, isNumberDeclared)
		assert.InDelta(t, 2.0, number, 0)
	})

	t.Run("沒宣告過的說得出它沒宣告", func(t *testing.T) {
		_, isDeclared := parameters.LookbackCountOf("週期")
		assert.False(t, isDeclared)

		_, isNumberDeclared := parameters.NumberOf("週期")
		assert.False(t, isNumberDeclared)
	})
}

// A yes-or-no is still stored as a number; the kind only decides how it is read.
func TestStrategyScriptParametersDomain_ABooleanIsOneNumberReadAsYesOrNo(t *testing.T) {
	t.Run("零是否，非零是是", func(t *testing.T) {
		parameters := parametersOf(t,
			booleanParameter("要濾掉假突破", 1), booleanParameter("只看多方", 0))

		isTrue, isDeclared := parameters.BooleanOf("要濾掉假突破")
		assert.True(t, isDeclared)
		assert.True(t, isTrue)

		isFalse, isFalseDeclared := parameters.BooleanOf("只看多方")
		assert.True(t, isFalseDeclared)
		assert.False(t, isFalse)
	})

	t.Run("沒宣告過的說得出它沒宣告", func(t *testing.T) {
		parameters := parametersOf(t, booleanParameter("要濾掉假突破", 1))

		_, isDeclared := parameters.BooleanOf("只看多方")
		assert.False(t, isDeclared)
	})

	t.Run("宣告時就把值收成剛好零或一", func(t *testing.T) {
		// What is stored must be plainly one or the other, rather than a 0.7 for somebody to interpret.
		parameters := parametersOf(t, booleanParameter("要濾掉假突破", 0.7))

		assert.InDelta(t, 1.0, parameters.ToDtos()[0].DefaultValue, 0)
	})

	t.Run("這一次改成別的數字，收回來的仍然是零或一", func(t *testing.T) {
		parameters := parametersOf(t, booleanParameter("要濾掉假突破", 1))

		applied, err := parameters.Applying(
			[]StrategyScriptParameterValueDto{{Name: "要濾掉假突破", Value: 2}})

		require.NoError(t, err)
		assert.InDelta(t, 1.0, applied.ToDtos()[0].DefaultValue, 0)
	})

	t.Run("它不是回看根數，所以不影響要拿幾根", func(t *testing.T) {
		// The system interprets only look-back counts, so another way to read a value must not read more K candles.
		parameters := parametersOf(t, booleanParameter("要濾掉假突破", 1))

		assert.Equal(t, 0, parameters.MaximumLookbackCount())
	})

	t.Run("零不會被當成不合法——是非沒有大於零這回事", func(t *testing.T) {
		_, err := NewStrategyScriptParametersDomain(
			[]StrategyScriptParameterWriteDto{booleanParameter("只看多方", 0)})

		assert.NoError(t, err)
	})
}

func orderFlowPriceStepParameter(name string, defaultValue float64) StrategyScriptParameterWriteDto {
	return StrategyScriptParameterWriteDto{Name: name, Kind: "orderFlowPriceStep", DefaultValue: defaultValue}
}

func contractStrategyScriptWriteDto(parameters ...StrategyScriptParameterWriteDto) StrategyScriptWriteDto {
	writeDto := aStrategyScriptWriteDto()
	writeDto.MarketDataKind = "contractKCandle"
	writeDto.Parameters = parameters

	return writeDto
}

func TestStrategyScriptDomain_AContractStrategyScriptDeclaresAnOrderFlowPriceStep(t *testing.T) {
	strategyScriptDomain, err := NewStrategyScriptDomain(
		contractStrategyScriptWriteDto(orderFlowPriceStepParameter("價位寬度", 10)))

	require.NoError(t, err)
	storedParameters := strategyScriptDomain.ToEntity().Parameters
	require.Len(t, storedParameters, 1)
	assert.Equal(t, "orderFlowPriceStep", storedParameters[0].Kind)
	assert.Equal(t, 10.0, storedParameters[0].DefaultValue)
}

func TestStrategyScriptDomain_AKCandleStrategyScriptCannotDeclareAnOrderFlowPriceStep(t *testing.T) {
	writeDto := aStrategyScriptWriteDto()
	writeDto.Parameters = []StrategyScriptParameterWriteDto{orderFlowPriceStepParameter("價位寬度", 10)}

	_, err := NewStrategyScriptDomain(writeDto)

	require.ErrorIs(t, err, ErrStrategyScriptValidation)
	assert.Contains(t, err.Error(), orderFlowOnlyForContracts)
}

func TestStrategyScriptParametersDomain_OrderFlowPriceStepDeclarationRules(t *testing.T) {
	testCases := []struct {
		name             string
		declared         []StrategyScriptParameterWriteDto
		expectedFragment string
	}{
		{
			name: "至多一個",
			declared: []StrategyScriptParameterWriteDto{
				orderFlowPriceStepParameter("寬", 10), orderFlowPriceStepParameter("窄", 1)},
			expectedFragment: "訂單流價位寬度至多宣告一個",
		},
		{
			name:             "預設值為零",
			declared:         []StrategyScriptParameterWriteDto{orderFlowPriceStepParameter("寬", 0)},
			expectedFragment: `參數 "寬" 是訂單流價位寬度，必須大於零`,
		},
		{
			name:             "預設值為負",
			declared:         []StrategyScriptParameterWriteDto{orderFlowPriceStepParameter("寬", -1)},
			expectedFragment: `參數 "寬" 是訂單流價位寬度，必須大於零`,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewStrategyScriptParametersDomain(testCase.declared)

			require.ErrorIs(t, err, ErrStrategyScriptParameterValidation)
			assert.Contains(t, err.Error(), testCase.expectedFragment)
		})
	}
}

func TestStrategyScriptParametersDomain_OrderFlowPriceStepMayBeAFraction(t *testing.T) {
	parameters := parametersOf(t, orderFlowPriceStepParameter("寬", 0.5))

	priceStep, declaresOrderFlow := parameters.OrderFlowPriceStep()

	require.True(t, declaresOrderFlow)
	assert.Equal(t, 0.5, priceStep.Value())
}

func TestStrategyScriptParametersDomain_ThisRunsOrderFlowPriceStepMustBePositive(t *testing.T) {
	parameters := parametersOf(t, orderFlowPriceStepParameter("寬", 10))

	_, err := parameters.Applying([]StrategyScriptParameterValueDto{{Name: "寬", Value: -5}})

	require.ErrorIs(t, err, ErrStrategyScriptParameterValidation)
	assert.Contains(t, err.Error(), `參數 "寬" 是訂單流價位寬度，必須大於零`)
}

func TestStrategyScriptParametersDomain_ThisRunsOrderFlowPriceStepReplacesTheDefault(t *testing.T) {
	parameters := parametersOf(t, orderFlowPriceStepParameter("寬", 10))

	applied, err := parameters.Applying([]StrategyScriptParameterValueDto{{Name: "寬", Value: 25}})
	require.NoError(t, err)

	priceStep, declaresOrderFlow := applied.OrderFlowPriceStep()
	require.True(t, declaresOrderFlow)
	assert.Equal(t, 25.0, priceStep.Value())
}

func TestStrategyScriptParametersDomain_ParametersWithoutAnOrderFlowPriceStepAskForNoOrderFlow(t *testing.T) {
	parameters := parametersOf(t, numberParameter("倍數", 3), lookbackCountParameter("期數", 20))

	_, declaresOrderFlow := parameters.OrderFlowPriceStep()

	assert.False(t, declaresOrderFlow)
}

// Where several rules are broken at once, the first in this order is the one the author reads.
func TestStrategyScriptParametersDomain_DeclaringAParameterReportsTheFirstRuleItBreaks(t *testing.T) {
	tooLong := strings.Repeat("長", 65)
	testCases := []struct {
		name            string
		declared        []StrategyScriptParameterWriteDto
		expectedMessage string
	}{
		{name: "a blank name before an unknown kind", declared: []StrategyScriptParameterWriteDto{{Name: " ", Kind: "date"}},
			expectedMessage: "strategy script parameter validation failed: 參數名稱不得為空白"},
		{name: "a name that is too long before an unknown kind", declared: []StrategyScriptParameterWriteDto{{Name: tooLong, Kind: "date"}},
			expectedMessage: `strategy script parameter validation failed: 參數名稱 "` + tooLong + `" 超過 64 個字`},
		{name: "a value its kind does not take before a repeated name",
			declared:        []StrategyScriptParameterWriteDto{numberParameter("期數", 1), lookbackCountParameter("期數", 0.5)},
			expectedMessage: `strategy script parameter validation failed: 參數 "期數" 是回看根數，必須是大於零的整數，收到 0.5`},
		{name: "a repeated name before a second order flow price step",
			declared:        []StrategyScriptParameterWriteDto{orderFlowPriceStepParameter("寬", 1), orderFlowPriceStepParameter(" 寬 ", 2)},
			expectedMessage: `strategy script parameter validation failed: 參數名稱 "寬" 重複了，同一支策略腳本內不得重複`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, refusal := NewStrategyScriptParametersDomain(testCase.declared)

			assert.EqualError(t, refusal, testCase.expectedMessage)
		})
	}
}

func TestStrategyScriptParametersDomain_ApplyingReadsTheSuppliedValuesBeforeItJudgesThem(t *testing.T) {
	parameters := parametersOf(t, lookbackCountParameter("期數", 20), booleanParameter("開", 0))

	_, undeclared := parameters.Applying([]StrategyScriptParameterValueDto{{Name: "期數", Value: 0}, {Name: " 沒有 ", Value: 1}})
	_, unusable := parameters.Applying([]StrategyScriptParameterValueDto{{Name: "期數", Value: 0}})
	applied, err := parameters.Applying([]StrategyScriptParameterValueDto{
		{Name: "期數", Value: 0}, {Name: " 期數 ", Value: 30}, {Name: "開", Value: -3}})

	assert.EqualError(t, undeclared, `strategy script parameter validation failed: " 沒有 " 不是這支策略腳本的參數`)
	assert.EqualError(t, unusable, `strategy script parameter validation failed: 參數 "期數" 是回看根數，必須是大於零的整數，收到 0`)
	require.NoError(t, err)
	assert.Equal(t, []StrategyScriptParameterDto{
		{Name: "期數", Kind: "lookbackCount", DefaultValue: 30}, {Name: "開", Kind: "boolean", DefaultValue: 1},
	}, applied.ToDtos(), "the last value given to a name wins")
	assert.Equal(t, 20, parameters.MaximumLookbackCount(), "the declaration itself is left as it was")
}

// A caller may send -0, which JSON keeps apart from 0; a switched-off knob is stored and answered as plain 0 all the
// same.
func TestStrategyScriptParametersDomain_ABooleanGivenAsNegativeZeroIsSettledAsZero(t *testing.T) {
	negativeZero := math.Copysign(0, -1)

	declared := parametersOf(t, booleanParameter("開關", negativeZero))
	applied, err := parametersOf(t, booleanParameter("開關", 1)).
		Applying([]StrategyScriptParameterValueDto{{Name: "開關", Value: negativeZero}})
	require.NoError(t, err)

	for name, parameters := range map[string]StrategyScriptParametersDomain{"declared": declared, "applied": applied} {
		t.Run(name, func(t *testing.T) {
			answered, encodeError := json.Marshal(parameters.ToDtos())
			require.NoError(t, encodeError)
			assert.JSONEq(t, `[{"name":"開關","kind":"boolean","defaultValue":0}]`, string(answered))
			assert.NotContains(t, string(answered), "-0")
			assert.False(t, math.Signbit(parameters.ToEntities()[0].DefaultValue))
		})
	}
}
