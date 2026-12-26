package domains_test

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

func sweepDecimals(values ...string) []decimal.Decimal {
	decimals := make([]decimal.Decimal, 0, len(values))
	for _, value := range values {
		decimals = append(decimals, decimal.RequireFromString(value))
	}

	return decimals
}

func sweepDecimal(value string) *decimal.Decimal {
	parsed := decimal.RequireFromString(value)

	return &parsed
}

func sweepRange(field string, from string, to string, step string) backtest.ParameterSweepAxisDto {
	return backtest.ParameterSweepAxisDto{Field: field, From: sweepDecimal(from), To: sweepDecimal(to), Step: sweepDecimal(step)}
}

func sweepList(field string, values ...string) backtest.ParameterSweepAxisDto {
	return backtest.ParameterSweepAxisDto{Field: field, Values: sweepDecimals(values...)}
}

func sweepScriptParameter(name string, from string, to string, step string) backtest.ParameterSweepAxisDto {
	axis := sweepRange("strategyScriptParameter", from, to, step)
	axis.StrategyScriptParameterName = name

	return axis
}

func sweptSpotScriptRequest() backtest.BacktestRunRequestDto {
	return backtest.BacktestRunRequestDto{SpotScript: &backtest.BacktestRequestDto{
		Symbol: "BTCUSDT", Script: "the script",
		Parameters: []strategyscript.StrategyScriptParameterWriteDto{
			{Name: "均線週期", Kind: "lookbackCount", DefaultValue: 20},
		},
		ParameterValues:    []strategyscript.StrategyScriptParameterValueDto{{Name: "均線週期", Value: 15}},
		StopLossPercentage: decimal.NewFromInt(3),
	}}
}

func sweptContractScriptRequest() backtest.BacktestRunRequestDto {
	return backtest.BacktestRunRequestDto{ContractScript: &backtest.ContractBacktestRequestDto{
		Symbol: "BTCUSDT", Script: "the script", Leverage: decimal.NewFromInt(1),
	}}
}

func sweptTradingStrategyRequest(kind backtest.BacktestRunKindVo) backtest.BacktestRunRequestDto {
	sources := []backtest.ResolvedSignalSourceDto{
		{Label: "趨勢", Parameters: []strategyscript.StrategyScriptParameterWriteDto{{Name: "均線週期", Kind: "lookbackCount", DefaultValue: 20}},
			ParameterValues: []strategyscript.StrategyScriptParameterValueDto{{Name: "均線週期", Value: 30}}},
		{Label: "量能", Parameters: []strategyscript.StrategyScriptParameterWriteDto{{Name: "均線週期", Kind: "lookbackCount", DefaultValue: 20}},
			ParameterValues: []strategyscript.StrategyScriptParameterValueDto{{Name: "均線週期", Value: 30}}},
	}
	if kind == backtest.BacktestRunContractTradingStrategy {
		return backtest.BacktestRunRequestDto{ContractTradingStrategy: &backtest.ContractTradingStrategyBacktestRequestDto{
			Symbol: "BTCUSDT", SignalSources: sources,
		}}
	}

	return backtest.BacktestRunRequestDto{SpotTradingStrategy: &backtest.TradingStrategyBacktestRequestDto{
		Symbol: "BTCUSDT", SignalSources: sources,
	}}
}

func TestParameterSweepAxisExpandsItsValues(t *testing.T) {
	testCases := []struct {
		name     string
		axis     backtest.ParameterSweepAxisDto
		expected []decimal.Decimal
	}{
		{name: "from, to and step", axis: sweepScriptParameter("均線週期", "10", "30", "10"),
			expected: sweepDecimals("10", "20", "30")},
		{name: "an end between steps is not taken", axis: sweepRange("stopLossPercentage", "1", "2", "0.4"),
			expected: sweepDecimals("1", "1.4", "1.8")},
		{name: "listed values keep their order", axis: sweepList("takeProfitPercentage", "3", "5", "8"),
			expected: sweepDecimals("3", "5", "8")},
		{name: "start equal to end is one value", axis: sweepRange("stopLossPercentage", "5", "5", "1"),
			expected: sweepDecimals("5")},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			axis, err := domains.NewParameterSweepAxisDomain(backtest.BacktestRunSpotScript, sweptSpotScriptRequest(), testCase.axis)

			require.NoError(t, err)
			require.Len(t, axis.Values(), len(testCase.expected))
			for valueIndex, value := range axis.Values() {
				assert.True(t, testCase.expected[valueIndex].Equal(value), "value %d: %s", valueIndex, value)
			}
		})
	}
}

func TestParameterSweepIsRefusedWithItsReason(t *testing.T) {
	bothWritings := sweepRange("stopLossPercentage", "1", "3", "1")
	bothWritings.Values = sweepDecimals("1", "2")
	sourceless := sweepScriptParameter("均線週期", "10", "20", "10")
	unknownSource := sweepScriptParameter("均線週期", "10", "20", "10")
	unknownSource.SignalSourceLabel = "籌碼"
	nameless := sweepRange("strategyScriptParameter", "10", "20", "10")
	testCases := []struct {
		name            string
		kind            backtest.BacktestRunKindVo
		request         backtest.BacktestRunRequestDto
		axes            []backtest.ParameterSweepAxisDto
		expectedReasons []string
	}{
		{name: "start after end", kind: backtest.BacktestRunSpotScript, request: sweptSpotScriptRequest(),
			axes: []backtest.ParameterSweepAxisDto{sweepRange("stopLossPercentage", "30", "10", "1")}, expectedReasons: []string{"起點不能大於終點"}},
		{name: "a step of zero", kind: backtest.BacktestRunSpotScript, request: sweptSpotScriptRequest(),
			axes: []backtest.ParameterSweepAxisDto{sweepRange("stopLossPercentage", "1", "3", "0")}, expectedReasons: []string{"間距要大於零"}},
		{name: "a negative step", kind: backtest.BacktestRunSpotScript, request: sweptSpotScriptRequest(),
			axes: []backtest.ParameterSweepAxisDto{sweepRange("stopLossPercentage", "1", "3", "-1")}, expectedReasons: []string{"間距要大於零"}},
		{name: "both writings", kind: backtest.BacktestRunSpotScript, request: sweptSpotScriptRequest(),
			axes: []backtest.ParameterSweepAxisDto{bothWritings}, expectedReasons: []string{"只能擇一"}},
		{name: "a range missing its step", kind: backtest.BacktestRunSpotScript, request: sweptSpotScriptRequest(),
			axes:            []backtest.ParameterSweepAxisDto{{Field: "stopLossPercentage", From: sweepDecimal("1"), To: sweepDecimal("2")}},
			expectedReasons: []string{"要給起點、終點與間距"}},
		{name: "no values at all", kind: backtest.BacktestRunSpotScript, request: sweptSpotScriptRequest(),
			axes: []backtest.ParameterSweepAxisDto{{Field: "stopLossPercentage"}}, expectedReasons: []string{"要給起點、終點與間距"}},
		{name: "a repeated listed value", kind: backtest.BacktestRunSpotScript, request: sweptSpotScriptRequest(),
			axes: []backtest.ParameterSweepAxisDto{sweepList("takeProfitPercentage", "3", "5", "3")}, expectedReasons: []string{"重複"}},
		{name: "a repeated value written differently", kind: backtest.BacktestRunSpotScript, request: sweptSpotScriptRequest(),
			axes: []backtest.ParameterSweepAxisDto{sweepList("takeProfitPercentage", "3", "3.0")}, expectedReasons: []string{"重複"}},
		{name: "three axes", kind: backtest.BacktestRunSpotScript, request: sweptSpotScriptRequest(),
			axes: []backtest.ParameterSweepAxisDto{
				sweepList("stopLossPercentage", "1"), sweepList("takeProfitPercentage", "1"), sweepList("entryCostPercentage", "1"),
			}, expectedReasons: []string{"最多兩個掃描軸"}},
		{name: "no axis", kind: backtest.BacktestRunSpotScript, request: sweptSpotScriptRequest(),
			axes: nil, expectedReasons: []string{"至少要一個掃描軸"}},
		{name: "both axes the same parameter", kind: backtest.BacktestRunSpotScript, request: sweptSpotScriptRequest(),
			axes:            []backtest.ParameterSweepAxisDto{sweepList("stopLossPercentage", "1", "2"), sweepList("stopLossPercentage", "3")},
			expectedReasons: []string{"兩軸不能是同一個參數"}},
		{name: "an undeclared script parameter", kind: backtest.BacktestRunSpotScript, request: sweptSpotScriptRequest(),
			axes: []backtest.ParameterSweepAxisDto{sweepScriptParameter("布林寬度", "1", "2", "1")}, expectedReasons: []string{"布林寬度"}},
		{name: "an undeclared contract script parameter", kind: backtest.BacktestRunContractScript, request: sweptContractScriptRequest(),
			axes: []backtest.ParameterSweepAxisDto{sweepScriptParameter("布林寬度", "1", "2", "1")}, expectedReasons: []string{"布林寬度"}},
		{name: "a script parameter without its name", kind: backtest.BacktestRunSpotScript, request: sweptSpotScriptRequest(),
			axes: []backtest.ParameterSweepAxisDto{nameless}, expectedReasons: []string{"要寫出參數的名字"}},
		{name: "leverage on spot", kind: backtest.BacktestRunSpotScript, request: sweptSpotScriptRequest(),
			axes: []backtest.ParameterSweepAxisDto{sweepList("leverage", "2", "3")}, expectedReasons: []string{"現貨回測不能掃槓桿"}},
		{name: "slippage on a spot trading strategy", kind: backtest.BacktestRunSpotTradingStrategy,
			request: sweptTradingStrategyRequest(backtest.BacktestRunSpotTradingStrategy),
			axes:    []backtest.ParameterSweepAxisDto{sweepList("slippagePercentage", "1")}, expectedReasons: []string{"現貨回測不能掃滑價"}},
		{name: "a field not on the list", kind: backtest.BacktestRunSpotScript, request: sweptSpotScriptRequest(),
			axes: []backtest.ParameterSweepAxisDto{sweepList("initialCapital", "1000", "2000")},
			expectedReasons: []string{"initialCapital", "不能掃", "stopLossPercentage", "takeProfitPercentage",
				"entryCostPercentage", "exitCostPercentage", "leverage", "slippagePercentage", "strategyScriptParameter"}},
		{name: "a trading strategy parameter with no signal source", kind: backtest.BacktestRunSpotTradingStrategy,
			request: sweptTradingStrategyRequest(backtest.BacktestRunSpotTradingStrategy),
			axes:    []backtest.ParameterSweepAxisDto{sourceless}, expectedReasons: []string{"要指明是哪一個信號來源"}},
		{name: "a signal source the strategy lacks", kind: backtest.BacktestRunContractTradingStrategy,
			request: sweptTradingStrategyRequest(backtest.BacktestRunContractTradingStrategy),
			axes:    []backtest.ParameterSweepAxisDto{unknownSource}, expectedReasons: []string{"籌碼"}},
		{name: "an unknown kind", kind: backtest.BacktestRunKindVo("portfolio"), request: sweptSpotScriptRequest(),
			axes: []backtest.ParameterSweepAxisDto{sweepList("stopLossPercentage", "1")}, expectedReasons: []string{"認不得的回測種類"}},
		{name: "a kind whose request is missing", kind: backtest.BacktestRunContractScript, request: sweptSpotScriptRequest(),
			axes: []backtest.ParameterSweepAxisDto{sweepList("stopLossPercentage", "1")}, expectedReasons: []string{"沒有帶要掃的回測要求"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := domains.NewParameterSweepDomain(
				testCase.kind, testCase.request, backtest.ParameterSweepDto{Axes: testCase.axes}, 100)

			require.ErrorIs(t, err, domains.ErrParameterSweepInvalid)
			for _, expectedReason := range testCase.expectedReasons {
				assert.Contains(t, err.Error(), expectedReason)
			}
		})
	}
}

func TestParameterSweepCountsItsCellsAgainstTheMaximum(t *testing.T) {
	testCases := []struct {
		name              string
		firstAxisTo       string
		expectedCellCount int
		expectedReasons   []string
	}{
		{name: "exactly at the maximum", firstAxisTo: "10", expectedCellCount: 100},
		{name: "over the maximum", firstAxisTo: "11", expectedReasons: []string{"100", "110"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			sweepDomain, err := domains.NewParameterSweepDomain(backtest.BacktestRunSpotScript, sweptSpotScriptRequest(),
				backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{
					sweepScriptParameter("均線週期", "1", testCase.firstAxisTo, "1"),
					sweepRange("stopLossPercentage", "1", "10", "1"),
				}}, 100)
			require.NoError(t, err)

			withinError := sweepDomain.RequireWithin(100)

			if testCase.expectedReasons != nil {
				require.ErrorIs(t, withinError, domains.ErrParameterSweepInvalid)
				for _, expectedReason := range testCase.expectedReasons {
					assert.Contains(t, withinError.Error(), expectedReason)
				}
				return
			}
			require.NoError(t, withinError)
			assert.Equal(t, testCase.expectedCellCount, sweepDomain.CellCount())
			assert.Equal(t, testCase.expectedCellCount, sweepDomain.ToDescriptionDto().CellCount)
		})
	}

	t.Run("an axis alone over the maximum is refused before its values are listed", func(t *testing.T) {
		_, err := domains.NewParameterSweepDomain(backtest.BacktestRunSpotScript, sweptSpotScriptRequest(),
			backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{
				sweepRange("stopLossPercentage", "0", "1000000000", "0.0001"),
			}}, 100)

		require.ErrorIs(t, err, domains.ErrParameterSweepInvalid)
		assert.Contains(t, err.Error(), "10000000000001")
	})

	t.Run("no maximum for a sweep already accepted", func(t *testing.T) {
		sweepDomain, err := domains.NewParameterSweepDomain(backtest.BacktestRunSpotScript, sweptSpotScriptRequest(),
			backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{sweepRange("stopLossPercentage", "1", "110", "1")}}, 0)

		require.NoError(t, err)
		assert.Equal(t, 110, sweepDomain.CellCount())
	})
}

func TestParameterSweepCellsRunTheFirstAxisDownAndTheSecondAcross(t *testing.T) {
	sweepDomain, err := domains.NewParameterSweepDomain(backtest.BacktestRunSpotScript, sweptSpotScriptRequest(),
		backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{
			sweepScriptParameter("均線週期", "10", "30", "10"),
			sweepList("stopLossPercentage", "1", "2"),
		}}, 100)
	require.NoError(t, err)

	cells := sweepDomain.Cells()

	expected := [][]string{{"10", "1"}, {"10", "2"}, {"20", "1"}, {"20", "2"}, {"30", "1"}, {"30", "2"}}
	require.Len(t, cells, len(expected))
	for cellIndex, cell := range cells {
		require.Len(t, cell, 2)
		assert.True(t, decimal.RequireFromString(expected[cellIndex][0]).Equal(cell[0]), "cell %d", cellIndex)
		assert.True(t, decimal.RequireFromString(expected[cellIndex][1]).Equal(cell[1]), "cell %d", cellIndex)
	}
	assert.Equal(t, 6, sweepDomain.CellCount())
}

func TestParameterSweepCellRequestChangesOnlyTheSweptNumbers(t *testing.T) {
	t.Run("a spot script's parameter and stop loss, leaving the submitted request untouched", func(t *testing.T) {
		submitted := sweptSpotScriptRequest()
		sweepDomain, err := domains.NewParameterSweepDomain(backtest.BacktestRunSpotScript, submitted,
			backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{
				sweepScriptParameter("均線週期", "10", "20", "10"),
				sweepList("stopLossPercentage", "1", "2"),
			}}, 100)
		require.NoError(t, err)

		cellRequest := sweepDomain.CellRequest(sweepDecimals("20", "2"))

		require.NotNil(t, cellRequest.SpotScript)
		assert.Equal(t, []strategyscript.StrategyScriptParameterValueDto{{Name: "均線週期", Value: 20}}, cellRequest.SpotScript.ParameterValues)
		assert.True(t, decimal.NewFromInt(2).Equal(cellRequest.SpotScript.StopLossPercentage))
		assert.Equal(t, "the script", cellRequest.SpotScript.Script)
		assert.Equal(t, float64(15), submitted.SpotScript.ParameterValues[0].Value)
		assert.True(t, decimal.NewFromInt(3).Equal(submitted.SpotScript.StopLossPercentage))
	})

	t.Run("a parameter the request left at its default is added", func(t *testing.T) {
		submitted := sweptSpotScriptRequest()
		submitted.SpotScript.ParameterValues = nil
		sweepDomain, err := domains.NewParameterSweepDomain(backtest.BacktestRunSpotScript, submitted,
			backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{sweepScriptParameter("均線週期", "10", "10", "1")}}, 100)
		require.NoError(t, err)

		cellRequest := sweepDomain.CellRequest(sweepDecimals("10"))

		assert.Equal(t, []strategyscript.StrategyScriptParameterValueDto{{Name: "均線週期", Value: 10}}, cellRequest.SpotScript.ParameterValues)
	})

	t.Run("every fixed field lands on its own number", func(t *testing.T) {
		testCases := []struct {
			field string
			read  func(backtest.BacktestRunRequestDto) []decimal.Decimal
		}{
			{field: "stopLossPercentage", read: func(request backtest.BacktestRunRequestDto) []decimal.Decimal {
				return []decimal.Decimal{request.SpotScript.StopLossPercentage, request.ContractScript.StopLossPercentage,
					request.SpotTradingStrategy.StopLossPercentage, request.ContractTradingStrategy.StopLossPercentage}
			}},
			{field: "takeProfitPercentage", read: func(request backtest.BacktestRunRequestDto) []decimal.Decimal {
				return []decimal.Decimal{request.SpotScript.TakeProfitPercentage, request.ContractScript.TakeProfitPercentage,
					request.SpotTradingStrategy.TakeProfitPercentage, request.ContractTradingStrategy.TakeProfitPercentage}
			}},
			{field: "entryCostPercentage", read: func(request backtest.BacktestRunRequestDto) []decimal.Decimal {
				return []decimal.Decimal{request.SpotScript.EntryCostPercentage, request.ContractScript.EntryCostPercentage,
					request.SpotTradingStrategy.EntryCostPercentage, request.ContractTradingStrategy.EntryCostPercentage}
			}},
			{field: "exitCostPercentage", read: func(request backtest.BacktestRunRequestDto) []decimal.Decimal {
				return []decimal.Decimal{request.SpotScript.ExitCostPercentage, request.ContractScript.ExitCostPercentage,
					request.SpotTradingStrategy.ExitCostPercentage, request.ContractTradingStrategy.ExitCostPercentage}
			}},
		}
		for _, testCase := range testCases {
			t.Run(testCase.field, func(t *testing.T) {
				combined := backtest.BacktestRunRequestDto{}
				for _, kind := range []backtest.BacktestRunKindVo{backtest.BacktestRunSpotScript, backtest.BacktestRunContractScript,
					backtest.BacktestRunSpotTradingStrategy, backtest.BacktestRunContractTradingStrategy} {
					request := backtest.BacktestRunRequestDto{
						SpotScript: sweptSpotScriptRequest().SpotScript, ContractScript: sweptContractScriptRequest().ContractScript,
						SpotTradingStrategy:     sweptTradingStrategyRequest(backtest.BacktestRunSpotTradingStrategy).SpotTradingStrategy,
						ContractTradingStrategy: sweptTradingStrategyRequest(backtest.BacktestRunContractTradingStrategy).ContractTradingStrategy,
					}
					sweepDomain, err := domains.NewParameterSweepDomain(kind, request,
						backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{sweepList(testCase.field, "7")}}, 100)
					require.NoError(t, err)
					cellRequest := sweepDomain.CellRequest(sweepDecimals("7"))
					assert.Nil(t, cellRequest.ParameterSweep)
					combined.SpotScript = firstSet(combined.SpotScript, cellRequest.SpotScript)
					combined.ContractScript = firstSet(combined.ContractScript, cellRequest.ContractScript)
					combined.SpotTradingStrategy = firstSet(combined.SpotTradingStrategy, cellRequest.SpotTradingStrategy)
					combined.ContractTradingStrategy = firstSet(combined.ContractTradingStrategy, cellRequest.ContractTradingStrategy)
				}

				for kindIndex, value := range testCase.read(combined) {
					assert.True(t, decimal.NewFromInt(7).Equal(value), "kind %d read %s", kindIndex, value)
				}
			})
		}
	})

	t.Run("leverage and slippage on both contract kinds", func(t *testing.T) {
		axes := backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{
			sweepList("leverage", "5"), sweepList("slippagePercentage", "0.2"),
		}}
		scriptSweep, scriptError := domains.NewParameterSweepDomain(backtest.BacktestRunContractScript, sweptContractScriptRequest(), axes, 100)
		require.NoError(t, scriptError)
		strategySweep, strategyError := domains.NewParameterSweepDomain(backtest.BacktestRunContractTradingStrategy,
			sweptTradingStrategyRequest(backtest.BacktestRunContractTradingStrategy), axes, 100)
		require.NoError(t, strategyError)

		scriptCell := scriptSweep.CellRequest(sweepDecimals("5", "0.2")).ContractScript
		strategyCell := strategySweep.CellRequest(sweepDecimals("5", "0.2")).ContractTradingStrategy

		assert.True(t, decimal.NewFromInt(5).Equal(scriptCell.Leverage))
		assert.True(t, decimal.RequireFromString("0.2").Equal(scriptCell.SlippagePercentage))
		assert.True(t, decimal.NewFromInt(5).Equal(strategyCell.Leverage))
		assert.True(t, decimal.RequireFromString("0.2").Equal(strategyCell.SlippagePercentage))
	})

	t.Run("a contract script's parameter", func(t *testing.T) {
		request := sweptContractScriptRequest()
		request.ContractScript.Parameters = []strategyscript.StrategyScriptParameterWriteDto{{Name: "均線週期", Kind: "lookbackCount", DefaultValue: 20}}
		sweepDomain, err := domains.NewParameterSweepDomain(backtest.BacktestRunContractScript, request,
			backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{sweepScriptParameter("均線週期", "40", "40", "1")}}, 100)
		require.NoError(t, err)

		cellRequest := sweepDomain.CellRequest(sweepDecimals("40"))

		assert.Equal(t, []strategyscript.StrategyScriptParameterValueDto{{Name: "均線週期", Value: 40}}, cellRequest.ContractScript.ParameterValues)
	})
}

func firstSet[Request any](current *Request, candidate *Request) *Request {
	if current != nil {
		return current
	}

	return candidate
}

func TestParameterSweepOfATradingStrategyVariesOnlyTheNamedSignalSource(t *testing.T) {
	for _, kind := range []backtest.BacktestRunKindVo{backtest.BacktestRunSpotTradingStrategy, backtest.BacktestRunContractTradingStrategy} {
		t.Run(string(kind), func(t *testing.T) {
			axis := sweepScriptParameter("均線週期", "10", "20", "10")
			axis.SignalSourceLabel = "趨勢"
			submitted := sweptTradingStrategyRequest(kind)
			sweepDomain, err := domains.NewParameterSweepDomain(kind, submitted,
				backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{axis}}, 100)
			require.NoError(t, err)

			for _, value := range []float64{10, 20} {
				cellRequest := sweepDomain.CellRequest([]decimal.Decimal{decimal.NewFromFloat(value)})
				var sources []backtest.ResolvedSignalSourceDto
				if kind == backtest.BacktestRunSpotTradingStrategy {
					sources = cellRequest.SpotTradingStrategy.SignalSources
				} else {
					sources = cellRequest.ContractTradingStrategy.SignalSources
				}

				assert.Equal(t, value, sources[0].ParameterValues[0].Value)
				assert.Equal(t, float64(30), sources[1].ParameterValues[0].Value)
			}
			assert.Equal(t, "趨勢／均線週期", sweepDomain.ToDescriptionDto().Axes[0].Label)
		})
	}
	submitted := sweptTradingStrategyRequest(backtest.BacktestRunSpotTradingStrategy)
	assert.Equal(t, float64(30), submitted.SpotTradingStrategy.SignalSources[0].ParameterValues[0].Value)
}

func TestParameterSweepAxisValueCellsHoldEachValueBesideTheOtherAxisFirstValue(t *testing.T) {
	sweepDomain, err := domains.NewParameterSweepDomain(backtest.BacktestRunSpotScript, sweptSpotScriptRequest(),
		backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{
			sweepScriptParameter("均線週期", "10", "20", "10"),
			sweepList("stopLossPercentage", "1", "2", "4"),
		}}, 100)
	require.NoError(t, err)

	cells := sweepDomain.AxisValueCells()

	// The submitted 均線週期 15 and stop-loss 3 sit in no cell, so no judged cell carries them.
	expected := [][]string{{"10", "1"}, {"20", "1"}, {"10", "1"}, {"10", "2"}, {"10", "4"}}
	require.Len(t, cells, len(expected))
	for cellIndex, expectedValues := range expected {
		for axisIndex, expectedValue := range expectedValues {
			assert.Equal(t, expectedValue, cells[cellIndex][axisIndex].String(), "cell %d axis %d", cellIndex, axisIndex)
		}
	}
}

func TestParameterSweepDescribesItsAxes(t *testing.T) {
	sweepDomain, err := domains.NewParameterSweepDomain(backtest.BacktestRunContractScript, sweptContractScriptRequest(),
		backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{sweepList("leverage", "2", "3", "5")}}, 100)
	require.NoError(t, err)

	description := sweepDomain.ToDescriptionDto()
	result := sweepDomain.ToResultDto([]backtest.ParameterSweepCellDto{{FailureReason: "x"}})

	assert.Equal(t, 3, description.CellCount)
	require.Len(t, description.Axes, 1)
	assert.Equal(t, "槓桿", description.Axes[0].Label)
	assert.Equal(t, "leverage", description.Axes[0].Field)
	assert.Equal(t, description.Axes, result.Axes)
	assert.Equal(t, []backtest.ParameterSweepCellDto{{FailureReason: "x"}}, result.Cells)
}
