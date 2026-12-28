package backtest

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var walkForwardCutAt = time.Date(2026, 12, 18, 9, 30, 0, 0, time.UTC)

func walkForwardDate(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// walkForwardDayEnd is the last instant of a UTC day.
func walkForwardDayEnd(year int, month time.Month, day int) time.Time {
	return walkForwardDate(year, month, day+1).Add(-time.Nanosecond)
}

// walkForwardSpotRequest sweeps the stop loss of a spot script over start to end.
func walkForwardSpotRequest(
	startTime time.Time, endTime time.Time, validation WalkForwardValidationDto,
) BacktestRunRequestDto {
	request := sweptSpotScriptRequest()
	request.SpotScript.StartTime, request.SpotScript.EndTime = startTime, endTime
	request.ParameterSweep = &ParameterSweepDto{Axes: []ParameterSweepAxisDto{sweepList("stopLossPercentage", "1", "2")}}
	request.WalkForwardValidation = &validation

	return request
}

// walkForwardDays is a stretch of so many whole UTC days starting 2020-01-01, long past the cut time.
func walkForwardDays(dayCount int, validation WalkForwardValidationDto) BacktestRunRequestDto {
	firstDay := walkForwardDate(2020, 1, 1)

	return walkForwardSpotRequest(firstDay, firstDay.AddDate(0, 0, dayCount).Add(-time.Nanosecond), validation)
}

func TestWalkForwardValidationDomain_CutsRollingWindowsByUtcDay(t *testing.T) {
	yearRequest := walkForwardSpotRequest(walkForwardDate(2025, 1, 1), walkForwardDayEnd(2025, 12, 31),
		WalkForwardValidationDto{TuningStretchDays: 180, ValidationStretchDays: 30})

	walkForwardDomain, err := NewWalkForwardValidationDomain(BacktestRunSpotScript, yearRequest, 2, 100, walkForwardCutAt)

	require.NoError(t, err)
	windows := walkForwardDomain.Windows()
	require.Len(t, windows, 6)
	assert.Equal(t, 6, walkForwardDomain.WindowCount())
	assert.Equal(t, WalkForwardWindowVo{
		TuningStartTime: walkForwardDate(2025, 1, 1), TuningEndTime: walkForwardDayEnd(2025, 6, 29),
		ValidationStartTime: walkForwardDate(2025, 6, 30), ValidationEndTime: walkForwardDayEnd(2025, 7, 29),
	}, windows[0])
	assert.Equal(t, WalkForwardWindowVo{
		TuningStartTime: walkForwardDate(2025, 1, 31), TuningEndTime: walkForwardDayEnd(2025, 7, 29),
		ValidationStartTime: walkForwardDate(2025, 7, 30), ValidationEndTime: walkForwardDayEnd(2025, 8, 28),
	}, windows[1])
	assert.Equal(t, walkForwardDate(2025, 11, 27), windows[5].ValidationStartTime)
	// The tail 2025-12-27 to 2025-12-31 is shorter than a validation stretch, so no window holds it.
	assert.Equal(t, walkForwardDayEnd(2025, 12, 26), windows[5].ValidationEndTime)
}

func TestWalkForwardValidationDomain_CountsTheWindowsAStretchHolds(t *testing.T) {
	stretchOf := func(tuningDays int, validationDays int) WalkForwardValidationDto {
		return WalkForwardValidationDto{TuningStretchDays: tuningDays, ValidationStretchDays: validationDays}
	}
	testCases := []struct {
		name                string
		request             BacktestRunRequestDto
		expectedWindowCount int
	}{
		{name: "exactly one window", request: walkForwardDays(210, stretchOf(180, 30)), expectedWindowCount: 1},
		{name: "a start inside a day counts that whole day", request: walkForwardSpotRequest(
			walkForwardDate(2025, 1, 1).Add(15*time.Hour), walkForwardDate(2025, 1, 1).AddDate(0, 0, 210).Add(-time.Hour),
			stretchOf(180, 30)), expectedWindowCount: 1},
		{name: "an end in the future is cut at the cut time", request: walkForwardSpotRequest(
			walkForwardCutAt.AddDate(0, 0, -209), walkForwardCutAt.AddDate(1, 0, 0), stretchOf(180, 30)),
			expectedWindowCount: 1},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			walkForwardDomain, err := NewWalkForwardValidationDomain(
				BacktestRunSpotScript, testCase.request, 2, 100, walkForwardCutAt)

			require.NoError(t, err)
			assert.Equal(t, testCase.expectedWindowCount, walkForwardDomain.WindowCount())
		})
	}
}

func TestWalkForwardValidationDomain_AcceptsWithinItsCaps(t *testing.T) {
	testCases := []struct {
		name      string
		dayCount  int
		cellCount int
	}{
		// 24 windows of 1-day validation after a 1-day tuning stretch need 25 days.
		{name: "24 windows of 4 cells", dayCount: 25, cellCount: 4},
		{name: "4 windows of 25 cells reach the trial cap exactly", dayCount: 5, cellCount: 25},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := walkForwardDays(testCase.dayCount,
				WalkForwardValidationDto{TuningStretchDays: 1, ValidationStretchDays: 1})

			walkForwardDomain, err := NewWalkForwardValidationDomain(
				BacktestRunSpotScript, request, testCase.cellCount, 100, walkForwardCutAt)

			require.NoError(t, err)
			assert.Equal(t, testCase.dayCount-1, walkForwardDomain.WindowCount())
		})
	}
}

func TestWalkForwardValidationDomain_RefusesWhatCannotRun(t *testing.T) {
	stretchOf := func(tuningDays int, validationDays int, metric string) WalkForwardValidationDto {
		return WalkForwardValidationDto{TuningStretchDays: tuningDays, ValidationStretchDays: validationDays, SelectionMetric: metric}
	}
	withValidationStart := walkForwardDays(365, stretchOf(180, 30, ""))
	withValidationStart.SpotScript.ValidationStartTime = walkForwardDate(2025, 6, 1)
	withoutAxes := walkForwardDays(365, stretchOf(180, 30, ""))
	withoutAxes.ParameterSweep = nil
	withoutWalkForward := walkForwardDays(365, stretchOf(180, 30, ""))
	withoutWalkForward.WalkForwardValidation = nil

	testCases := []struct {
		name            string
		kind            BacktestRunKindVo
		request         BacktestRunRequestDto
		cellCount       int
		expectedMessage []string
	}{
		{name: "no window fits", kind: BacktestRunSpotScript, request: walkForwardDays(200, stretchOf(180, 30, "")),
			cellCount: 2, expectedMessage: []string{"放不下任何一個窗格", "200 天"}},
		{name: "a tuning stretch longer than the stretch", kind: BacktestRunSpotScript,
			request: walkForwardDays(200, stretchOf(400, 30, "")), cellCount: 2, expectedMessage: []string{"放不下任何一個窗格"}},
		{name: "a validation stretch of zero days", kind: BacktestRunSpotScript,
			request: walkForwardDays(365, stretchOf(180, 0, "")), cellCount: 2, expectedMessage: []string{"驗證段長度要是正整數天"}},
		{name: "a tuning stretch of zero days", kind: BacktestRunSpotScript,
			request: walkForwardDays(365, stretchOf(0, 30, "")), cellCount: 2, expectedMessage: []string{"調參段長度要是正整數天"}},
		{name: "a validation start as well", kind: BacktestRunSpotScript, request: withValidationStart,
			cellCount: 2, expectedMessage: []string{"不能再指定驗證起點"}},
		{name: "a selection metric not on the list", kind: BacktestRunSpotScript,
			request: walkForwardDays(365, stretchOf(180, 30, "sharpeRatio")), cellCount: 2,
			expectedMessage: []string{"sharpeRatio", "totalReturnRate", "maximumDrawdown", "winRate"}},
		{name: "no sweep axes", kind: BacktestRunSpotScript, request: withoutAxes,
			cellCount: 0, expectedMessage: []string{"掃描軸"}},
		{name: "no walk-forward validation", kind: BacktestRunSpotScript, request: withoutWalkForward,
			cellCount: 2, expectedMessage: []string{"沒有帶滾動驗證"}},
		{name: "a kind whose request is missing", kind: BacktestRunContractScript,
			request: walkForwardDays(365, stretchOf(180, 30, "")), cellCount: 2, expectedMessage: []string{"沒有帶要驗證的回測要求"}},
		{name: "25 windows", kind: BacktestRunSpotScript, request: walkForwardDays(26, stretchOf(1, 1, "")),
			cellCount: 4, expectedMessage: []string{"最多 24 個窗格", "這次是 25 個"}},
		{name: "more trials than one full sweep", kind: BacktestRunSpotScript,
			request: walkForwardDays(6, stretchOf(1, 1, "")), cellCount: 25,
			expectedMessage: []string{"試算最多 100 次", "這次是 125 次"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewWalkForwardValidationDomain(
				testCase.kind, testCase.request, testCase.cellCount, 100, walkForwardCutAt)

			require.ErrorIs(t, err, ErrWalkForwardValidationInvalid)
			for _, expectedPart := range testCase.expectedMessage {
				assert.Contains(t, err.Error(), expectedPart)
			}
		})
	}
}

func TestWalkForwardValidationDomain_ChecksNoTrialCountForARunAlreadyAccepted(t *testing.T) {
	request := walkForwardDays(6, WalkForwardValidationDto{TuningStretchDays: 1, ValidationStretchDays: 1})

	walkForwardDomain, err := NewWalkForwardValidationDomain(BacktestRunSpotScript, request, 25, 0, walkForwardCutAt)

	require.NoError(t, err)
	assert.Equal(t, 5, walkForwardDomain.WindowCount())
}

func TestWalkForwardValidationDomain_ReadsItsSelectionMetric(t *testing.T) {
	testCases := []struct {
		submitted string
		expected  WalkForwardSelectionMetricVo
	}{
		{submitted: "", expected: WalkForwardSelectionTotalReturnRate},
		{submitted: " maximumDrawdown ", expected: WalkForwardSelectionMaximumDrawdown},
		{submitted: "winRate", expected: WalkForwardSelectionWinRate},
	}

	for _, testCase := range testCases {
		t.Run(testCase.submitted, func(t *testing.T) {
			request := walkForwardDays(365, WalkForwardValidationDto{
				TuningStretchDays: 180, ValidationStretchDays: 30, SelectionMetric: testCase.submitted})

			walkForwardDomain, err := NewWalkForwardValidationDomain(BacktestRunSpotScript, request, 2, 100, walkForwardCutAt)

			require.NoError(t, err)
			assert.Equal(t, testCase.expected, walkForwardDomain.SelectionMetric())
		})
	}
}

func TestWalkForwardValidationDomain_CutsEveryKindOfRequest(t *testing.T) {
	stretch := func(request BacktestRunRequestDto) BacktestRunRequestDto {
		startTime, endTime := walkForwardDate(2025, 1, 1), walkForwardDayEnd(2025, 7, 29)
		switch {
		case request.ContractScript != nil:
			request.ContractScript.StartTime, request.ContractScript.EndTime = startTime, endTime
		case request.SpotTradingStrategy != nil:
			request.SpotTradingStrategy.StartTime, request.SpotTradingStrategy.EndTime = startTime, endTime
		case request.ContractTradingStrategy != nil:
			request.ContractTradingStrategy.StartTime, request.ContractTradingStrategy.EndTime = startTime, endTime
		}
		request.ParameterSweep = &ParameterSweepDto{Axes: []ParameterSweepAxisDto{sweepList("stopLossPercentage", "1", "2")}}
		request.WalkForwardValidation = &WalkForwardValidationDto{TuningStretchDays: 180, ValidationStretchDays: 30}

		return request
	}
	testCases := []struct {
		kind    BacktestRunKindVo
		request BacktestRunRequestDto
	}{
		{kind: BacktestRunContractScript, request: stretch(sweptContractScriptRequest())},
		{kind: BacktestRunSpotTradingStrategy, request: stretch(sweptTradingStrategyRequest(BacktestRunSpotTradingStrategy))},
		{kind: BacktestRunContractTradingStrategy, request: stretch(sweptTradingStrategyRequest(BacktestRunContractTradingStrategy))},
	}

	for _, testCase := range testCases {
		t.Run(string(testCase.kind), func(t *testing.T) {
			walkForwardDomain, err := NewWalkForwardValidationDomain(testCase.kind, testCase.request, 2, 100, walkForwardCutAt)

			require.NoError(t, err)
			assert.Equal(t, 1, walkForwardDomain.WindowCount())
		})
	}
}

func TestWalkForwardValidationDomain_BuildsEachStretchSweep(t *testing.T) {
	request := walkForwardSpotRequest(walkForwardDate(2025, 1, 1), walkForwardDayEnd(2025, 12, 31),
		WalkForwardValidationDto{TuningStretchDays: 180, ValidationStretchDays: 30})
	from, to, step := decimal.NewFromInt(10), decimal.NewFromInt(30), decimal.NewFromInt(10)
	request.ParameterSweep.Axes = append(request.ParameterSweep.Axes, ParameterSweepAxisDto{
		Field: "strategyScriptParameter", StrategyScriptParameterName: "均線週期", From: &from, To: &to, Step: &step})
	walkForwardDomain, err := NewWalkForwardValidationDomain(BacktestRunSpotScript, request, 6, 100, walkForwardCutAt)
	require.NoError(t, err)
	window := walkForwardDomain.Windows()[1]

	tuningSweep := walkForwardDomain.TuningSweepRequest(window)
	validationSweep := walkForwardDomain.ValidationSweepRequest(window, sweepDecimals("2", "20"))

	assert.Equal(t, "spotScript", tuningSweep.Kind)
	assert.Equal(t, walkForwardDate(2025, 1, 31), tuningSweep.Request.SpotScript.StartTime)
	// A replay leaves out the bar its end falls in, so each stretch ends at the midnight after its last day.
	assert.Equal(t, walkForwardDate(2025, 7, 30), tuningSweep.Request.SpotScript.EndTime)
	assert.Equal(t, *request.ParameterSweep, tuningSweep.Sweep)
	assert.Zero(t, tuningSweep.TimeAllowance)

	assert.Equal(t, walkForwardDate(2025, 7, 30), validationSweep.Request.SpotScript.StartTime)
	assert.Equal(t, walkForwardDate(2025, 8, 29), validationSweep.Request.SpotScript.EndTime)
	assert.True(t, validationSweep.Request.SpotScript.ValidationStartTime.IsZero())
	require.Len(t, validationSweep.Sweep.Axes, 2)
	assert.Equal(t, "stopLossPercentage", validationSweep.Sweep.Axes[0].Field)
	assert.Equal(t, sweepDecimals("2"), validationSweep.Sweep.Axes[0].Values)
	assert.Equal(t, "均線週期", validationSweep.Sweep.Axes[1].StrategyScriptParameterName)
	assert.Equal(t, sweepDecimals("20"), validationSweep.Sweep.Axes[1].Values)
	assert.Nil(t, validationSweep.Sweep.Axes[1].From)
	assert.Nil(t, validationSweep.Sweep.Axes[1].To)
	assert.Nil(t, validationSweep.Sweep.Axes[1].Step)
	// The submitted request is left as it was.
	assert.Equal(t, walkForwardDate(2025, 1, 1), request.SpotScript.StartTime)
	assert.Equal(t, &step, request.ParameterSweep.Axes[1].Step)
}

// walkForwardWindowRow is a window that chose a cell whose tuning and validation stretches returned these.
func walkForwardWindowRow(tuningReturnRate float64, validationReturnRate float64) WalkForwardWindowDto {
	return WalkForwardWindowDto{
		ChosenValues:      sweepDecimals("1"),
		TuningSummary:     &ParameterSweepSummaryDto{Spot: &BacktestSummaryDto{TotalReturnRate: tuningReturnRate}},
		ValidationSummary: &ParameterSweepSummaryDto{Contract: &ContractBacktestSummaryDto{TotalReturnRate: validationReturnRate}},
	}
}

func TestWalkForwardValidationDomain_AddsUpTheWindows(t *testing.T) {
	noSelectable := WalkForwardWindowDto{NoSelectableValues: true}
	failedValidation := walkForwardWindowRow(0.9, 0)
	failedValidation.ValidationSummary, failedValidation.FailureReason = nil, "腳本出錯"
	testCases := []struct {
		name               string
		tuningDays         int
		validationDays     int
		windows            []WalkForwardWindowDto
		expectedCombined   *float64
		expectedEfficiency *float64
	}{
		{name: "validation returns compound in order", tuningDays: 365, validationDays: 365,
			windows:          []WalkForwardWindowDto{walkForwardWindowRow(0.2, 0.10), walkForwardWindowRow(0.2, -0.05)},
			expectedCombined: new(0.045), expectedEfficiency: new(0.125)},
		{name: "mean annualised validation over mean annualised tuning", tuningDays: 365, validationDays: 365,
			windows:          []WalkForwardWindowDto{walkForwardWindowRow(0.3, 0.1), walkForwardWindowRow(0.5, 0.3)},
			expectedCombined: new(0.43), expectedEfficiency: new(0.5)},
		{name: "each stretch is annualised by its own days", tuningDays: 730, validationDays: 365,
			windows:          []WalkForwardWindowDto{walkForwardWindowRow(0.21, 0.05)},
			expectedCombined: new(0.05), expectedEfficiency: new(0.5)},
		{name: "a tuning mean of zero cannot be worked out", tuningDays: 365, validationDays: 365,
			windows:          []WalkForwardWindowDto{walkForwardWindowRow(0.1, 0.1), walkForwardWindowRow(-0.1, 0.1)},
			expectedCombined: new(0.21), expectedEfficiency: nil},
		{name: "a losing tuning mean cannot be worked out", tuningDays: 365, validationDays: 365,
			windows:          []WalkForwardWindowDto{walkForwardWindowRow(-0.1, 0.1)},
			expectedCombined: new(0.1), expectedEfficiency: nil},
		{name: "windows with nothing chosen or a failed validation are left out", tuningDays: 365, validationDays: 365,
			windows: []WalkForwardWindowDto{
				walkForwardWindowRow(0.3, 0.1), noSelectable, failedValidation, walkForwardWindowRow(0.5, 0.3)},
			expectedCombined: new(0.43), expectedEfficiency: new(0.5)},
		{name: "no window counts", tuningDays: 365, validationDays: 365,
			windows:          []WalkForwardWindowDto{noSelectable, noSelectable},
			expectedCombined: nil, expectedEfficiency: nil},
		// Eightfold in one day, compounded 365 times, is past what a float64 holds.
		{name: "a validation return too large to annualise has no efficiency", tuningDays: 1, validationDays: 1,
			windows:          []WalkForwardWindowDto{walkForwardWindowRow(0.01, 7)},
			expectedCombined: new(7.0), expectedEfficiency: nil},
		{name: "a tuning return too large to annualise has no efficiency rather than zero", tuningDays: 1, validationDays: 1,
			windows:          []WalkForwardWindowDto{walkForwardWindowRow(7, 0.01)},
			expectedCombined: new(0.01), expectedEfficiency: nil},
		{name: "both returns too large to annualise have no efficiency", tuningDays: 1, validationDays: 1,
			windows:          []WalkForwardWindowDto{walkForwardWindowRow(7, 7)},
			expectedCombined: new(7.0), expectedEfficiency: nil},
		{name: "one window too large to annualise leaves the others without an efficiency", tuningDays: 1, validationDays: 1,
			windows:          []WalkForwardWindowDto{walkForwardWindowRow(0.01, 0.01), walkForwardWindowRow(0.01, 7)},
			expectedCombined: new(7.08), expectedEfficiency: nil},
		{name: "finite annualised returns whose ratio is too large have no efficiency", tuningDays: 365, validationDays: 365,
			windows:          []WalkForwardWindowDto{walkForwardWindowRow(1e-10, 1e300)},
			expectedCombined: new(1e300), expectedEfficiency: nil},
		{name: "validation returns too large to compound have no combined return", tuningDays: 365, validationDays: 365,
			windows:          []WalkForwardWindowDto{walkForwardWindowRow(1, 1e200), walkForwardWindowRow(1, 1e200)},
			expectedCombined: nil, expectedEfficiency: new(1e200)},
		{name: "a total loss after returns too large to compound has no combined return", tuningDays: 365, validationDays: 365,
			windows: []WalkForwardWindowDto{
				walkForwardWindowRow(1, 1e200), walkForwardWindowRow(1, 1e200), walkForwardWindowRow(1, -1)},
			expectedCombined: nil, expectedEfficiency: new(2e200 / 3)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := walkForwardDays(testCase.tuningDays+testCase.validationDays, WalkForwardValidationDto{
				TuningStretchDays: testCase.tuningDays, ValidationStretchDays: testCase.validationDays})
			walkForwardDomain, err := NewWalkForwardValidationDomain(BacktestRunSpotScript, request, 2, 100, walkForwardCutAt)
			require.NoError(t, err)
			axes := []ParameterSweepAxisResultDto{{Label: "回測止損距離", Field: "stopLossPercentage"}}

			resultDto := walkForwardDomain.ToResultDto(axes, testCase.windows)

			assert.Equal(t, "totalReturnRate", resultDto.SelectionMetric)
			assert.Equal(t, axes, resultDto.Axes)
			assert.Equal(t, testCase.windows, resultDto.Windows)
			assertWalkForwardFigure(t, testCase.expectedCombined, resultDto.CombinedValidationReturnRate)
			assertWalkForwardFigure(t, testCase.expectedEfficiency, resultDto.WalkForwardEfficiency)
			// The result is stored as JSON, which holds no infinity and no NaN.
			_, err = json.Marshal(resultDto)
			assert.NoError(t, err)
		})
	}
}

func assertWalkForwardFigure(t *testing.T, expected *float64, actual *float64) {
	t.Helper()
	if expected == nil {
		assert.Nil(t, actual)
		return
	}
	require.NotNil(t, actual)
	assert.InDelta(t, *expected, *actual, 1e-9*max(1, math.Abs(*expected)))
}

func TestWalkForwardValidationDomain_DescribesItselfForAList(t *testing.T) {
	request := walkForwardDays(365, WalkForwardValidationDto{
		TuningStretchDays: 180, ValidationStretchDays: 30, SelectionMetric: "winRate"})
	walkForwardDomain, err := NewWalkForwardValidationDomain(BacktestRunSpotScript, request, 2, 100, walkForwardCutAt)
	require.NoError(t, err)
	efficiency, combined := 0.5, 0.045

	description := walkForwardDomain.ToDescriptionDto(&efficiency, &combined)

	assert.Equal(t, WalkForwardValidationDescriptionDto{
		TuningStretchDays: 180, ValidationStretchDays: 30, SelectionMetric: "winRate", WindowCount: 6,
		WalkForwardEfficiency: &efficiency, CombinedValidationReturnRate: &combined,
	}, description)
}

// tunedCell is one tuning cell for the fast line value given, with these figures on a spot summary.
func tunedCell(fastLine string, returnRate float64, drawdown float64, winRate *float64, openCount int) ParameterSweepCellDto {
	return ParameterSweepCellDto{
		Values: sweepDecimals(fastLine),
		Summary: &ParameterSweepSummaryDto{Spot: &BacktestSummaryDto{
			TotalReturnRate: returnRate, MaximumDrawdown: drawdown, WinRate: winRate, PositionOpenCount: openCount,
		}},
	}
}

func failedTunedCell(fastLine string) ParameterSweepCellDto {
	return ParameterSweepCellDto{Values: sweepDecimals(fastLine), FailureReason: "腳本在第 2 根 K 線出錯"}
}

func TestWalkForwardTuningDomain_ChoosesTheBestCell(t *testing.T) {
	testCases := []struct {
		name           string
		metric         WalkForwardSelectionMetricVo
		cells          []ParameterSweepCellDto
		expectedChoice string
		expectedFigure float64
	}{
		{name: "the highest total return", metric: WalkForwardSelectionTotalReturnRate,
			cells:          []ParameterSweepCellDto{tunedCell("10", 0.12, 0.3, nil, 2), tunedCell("20", 0.18, 0.4, nil, 2)},
			expectedChoice: "20", expectedFigure: 0.18},
		{name: "the lowest maximum drawdown", metric: WalkForwardSelectionMaximumDrawdown,
			cells:          []ParameterSweepCellDto{tunedCell("10", 0.1, 0.08, nil, 2), tunedCell("20", 0.3, 0.15, nil, 2)},
			expectedChoice: "10", expectedFigure: 0.08},
		{name: "the highest win rate", metric: WalkForwardSelectionWinRate,
			cells:          []ParameterSweepCellDto{tunedCell("10", 0.3, 0.1, new(0.40), 2), tunedCell("20", 0.1, 0.1, new(0.55), 2)},
			expectedChoice: "20", expectedFigure: 0.55},
		{name: "a tie keeps the earlier cell", metric: WalkForwardSelectionTotalReturnRate,
			cells:          []ParameterSweepCellDto{tunedCell("10", 0.18, 0.1, nil, 2), tunedCell("20", 0.18, 0.05, nil, 2)},
			expectedChoice: "10", expectedFigure: 0.18},
		{name: "a failed cell takes no part", metric: WalkForwardSelectionTotalReturnRate,
			cells:          []ParameterSweepCellDto{tunedCell("10", 0.05, 0.1, nil, 1), failedTunedCell("20")},
			expectedChoice: "10", expectedFigure: 0.05},
		{name: "a cell that opened nothing takes no part", metric: WalkForwardSelectionMaximumDrawdown,
			cells:          []ParameterSweepCellDto{tunedCell("30", 0, 0, nil, 0), tunedCell("10", 0.02, 0.08, nil, 1)},
			expectedChoice: "10", expectedFigure: 0.08},
		{name: "by win rate a cell that closed nothing takes no part", metric: WalkForwardSelectionWinRate,
			cells:          []ParameterSweepCellDto{tunedCell("10", 0.5, 0.1, nil, 1), tunedCell("20", 0.1, 0.1, new(0.3), 2)},
			expectedChoice: "20", expectedFigure: 0.3},
		{name: "a losing cell is still chosen when it is the best", metric: WalkForwardSelectionTotalReturnRate,
			cells:          []ParameterSweepCellDto{tunedCell("10", -0.2, 0.3, nil, 2), tunedCell("20", -0.05, 0.1, nil, 2)},
			expectedChoice: "20", expectedFigure: -0.05},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			tuningDomain := NewWalkForwardTuningDomain(
				ParameterSweepResultDto{Cells: testCase.cells}, testCase.metric)

			chosenCell, isChosen := tuningDomain.ChosenCell()
			windowDto := tuningDomain.ToWindowDto(WalkForwardWindowVo{}, ParameterSweepCellDto{})

			require.True(t, isChosen)
			assert.Equal(t, sweepDecimals(testCase.expectedChoice), chosenCell.Values)
			require.NotNil(t, windowDto.TuningSelectionFigure)
			assert.InDelta(t, testCase.expectedFigure, *windowDto.TuningSelectionFigure, 1e-12)
		})
	}
}

func TestWalkForwardTuningDomain_ChoosesTheSameCellEveryTime(t *testing.T) {
	cells := []ParameterSweepCellDto{tunedCell("10", 0.18, 0.1, nil, 2), tunedCell("20", 0.18, 0.1, nil, 2)}

	first, _ := NewWalkForwardTuningDomain(ParameterSweepResultDto{Cells: cells}, WalkForwardSelectionTotalReturnRate).ChosenCell()
	again, _ := NewWalkForwardTuningDomain(ParameterSweepResultDto{Cells: cells}, WalkForwardSelectionTotalReturnRate).ChosenCell()

	assert.Equal(t, sweepDecimals("10"), first.Values)
	assert.Equal(t, sweepDecimals("10"), again.Values)
}

func TestWalkForwardTuningDomain_WithNothingToChoose(t *testing.T) {
	window := WalkForwardWindowVo{
		TuningStartTime: walkForwardDate(2025, 1, 1), TuningEndTime: walkForwardDayEnd(2025, 6, 29),
		ValidationStartTime: walkForwardDate(2025, 6, 30), ValidationEndTime: walkForwardDayEnd(2025, 7, 29),
	}
	tuningDomain := NewWalkForwardTuningDomain(ParameterSweepResultDto{Cells: []ParameterSweepCellDto{
		tunedCell("10", 0, 0, nil, 0), failedTunedCell("20"), {Values: sweepDecimals("30")},
	}}, WalkForwardSelectionTotalReturnRate)

	_, isChosen := tuningDomain.ChosenCell()
	windowDto := tuningDomain.ToWindowDto(window, ParameterSweepCellDto{})

	assert.False(t, isChosen)
	assert.Equal(t, WalkForwardWindowDto{
		TuningStartTime: window.TuningStartTime, TuningEndTime: window.TuningEndTime,
		ValidationStartTime: window.ValidationStartTime, ValidationEndTime: window.ValidationEndTime,
		NoSelectableValues: true,
	}, windowDto)
}

func TestWalkForwardTuningDomain_LaysOutTheWindowRow(t *testing.T) {
	window := WalkForwardWindowVo{
		TuningStartTime: walkForwardDate(2025, 1, 1), TuningEndTime: walkForwardDayEnd(2025, 6, 29),
		ValidationStartTime: walkForwardDate(2025, 6, 30), ValidationEndTime: walkForwardDayEnd(2025, 7, 29),
	}
	chosen := tunedCell("20", 0.18, 0.1, new(0.6), 5)
	validationSummary := &ParameterSweepSummaryDto{Spot: &BacktestSummaryDto{
		TotalReturnRate: 0.04, MaximumDrawdown: 0.02, WinRate: new(0.5), PositionOpenCount: 2}}
	tuningDomain := NewWalkForwardTuningDomain(ParameterSweepResultDto{Cells: []ParameterSweepCellDto{
		tunedCell("10", 0.12, 0.1, nil, 2), chosen,
	}}, WalkForwardSelectionTotalReturnRate)
	testCases := []struct {
		name                      string
		validationCell            ParameterSweepCellDto
		expectedValidationSummary *ParameterSweepSummaryDto
		expectedFailureReason     string
	}{
		{name: "a validation summary", validationCell: ParameterSweepCellDto{
			Values: sweepDecimals("20"), Summary: validationSummary}, expectedValidationSummary: validationSummary},
		{name: "a failed validation replay", validationCell: ParameterSweepCellDto{
			Values: sweepDecimals("20"), FailureReason: "腳本在第 7 根 K 線出錯"},
			expectedFailureReason: "腳本在第 7 根 K 線出錯"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			windowDto := tuningDomain.ToWindowDto(window, testCase.validationCell)

			assert.Equal(t, WalkForwardWindowDto{
				TuningStartTime: window.TuningStartTime, TuningEndTime: window.TuningEndTime,
				ValidationStartTime: window.ValidationStartTime, ValidationEndTime: window.ValidationEndTime,
				ChosenValues: sweepDecimals("20"), TuningSelectionFigure: new(0.18), TuningSummary: chosen.Summary,
				ValidationSummary: testCase.expectedValidationSummary, FailureReason: testCase.expectedFailureReason,
			}, windowDto)
		})
	}
}
