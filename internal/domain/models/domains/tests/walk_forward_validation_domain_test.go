package domains_test

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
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
	startTime time.Time, endTime time.Time, validation backtest.WalkForwardValidationDto,
) backtest.BacktestRunRequestDto {
	request := sweptSpotScriptRequest()
	request.SpotScript.StartTime, request.SpotScript.EndTime = startTime, endTime
	request.ParameterSweep = &backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{sweepList("stopLossPercentage", "1", "2")}}
	request.WalkForwardValidation = &validation

	return request
}

// walkForwardDays is a stretch of so many whole UTC days starting 2020-01-01, long past the cut time.
func walkForwardDays(dayCount int, validation backtest.WalkForwardValidationDto) backtest.BacktestRunRequestDto {
	firstDay := walkForwardDate(2020, 1, 1)

	return walkForwardSpotRequest(firstDay, firstDay.AddDate(0, 0, dayCount).Add(-time.Nanosecond), validation)
}

func TestWalkForwardValidationCutsRollingWindowsByUtcDay(t *testing.T) {
	yearRequest := walkForwardSpotRequest(walkForwardDate(2025, 1, 1), walkForwardDayEnd(2025, 12, 31),
		backtest.WalkForwardValidationDto{TuningStretchDays: 180, ValidationStretchDays: 30})

	walkForwardDomain, err := domains.NewWalkForwardValidationDomain(backtest.BacktestRunSpotScript, yearRequest, 2, 100, walkForwardCutAt)

	require.NoError(t, err)
	windows := walkForwardDomain.Windows()
	require.Len(t, windows, 6)
	assert.Equal(t, 6, walkForwardDomain.WindowCount())
	assert.Equal(t, backtest.WalkForwardWindowVo{
		TuningStartTime: walkForwardDate(2025, 1, 1), TuningEndTime: walkForwardDayEnd(2025, 6, 29),
		ValidationStartTime: walkForwardDate(2025, 6, 30), ValidationEndTime: walkForwardDayEnd(2025, 7, 29),
	}, windows[0])
	assert.Equal(t, backtest.WalkForwardWindowVo{
		TuningStartTime: walkForwardDate(2025, 1, 31), TuningEndTime: walkForwardDayEnd(2025, 7, 29),
		ValidationStartTime: walkForwardDate(2025, 7, 30), ValidationEndTime: walkForwardDayEnd(2025, 8, 28),
	}, windows[1])
	assert.Equal(t, walkForwardDate(2025, 11, 27), windows[5].ValidationStartTime)
	// The tail 2025-12-27 to 2025-12-31 is shorter than a validation stretch, so no window holds it.
	assert.Equal(t, walkForwardDayEnd(2025, 12, 26), windows[5].ValidationEndTime)
}

func TestWalkForwardValidationCountsTheWindowsAStretchHolds(t *testing.T) {
	stretchOf := func(tuningDays int, validationDays int) backtest.WalkForwardValidationDto {
		return backtest.WalkForwardValidationDto{TuningStretchDays: tuningDays, ValidationStretchDays: validationDays}
	}
	testCases := []struct {
		name                string
		request             backtest.BacktestRunRequestDto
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
			walkForwardDomain, err := domains.NewWalkForwardValidationDomain(
				backtest.BacktestRunSpotScript, testCase.request, 2, 100, walkForwardCutAt)

			require.NoError(t, err)
			assert.Equal(t, testCase.expectedWindowCount, walkForwardDomain.WindowCount())
		})
	}
}

func TestWalkForwardValidationAcceptsWithinItsCaps(t *testing.T) {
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
				backtest.WalkForwardValidationDto{TuningStretchDays: 1, ValidationStretchDays: 1})

			walkForwardDomain, err := domains.NewWalkForwardValidationDomain(
				backtest.BacktestRunSpotScript, request, testCase.cellCount, 100, walkForwardCutAt)

			require.NoError(t, err)
			assert.Equal(t, testCase.dayCount-1, walkForwardDomain.WindowCount())
		})
	}
}

func TestWalkForwardValidationRefusesWhatCannotRun(t *testing.T) {
	stretchOf := func(tuningDays int, validationDays int, metric string) backtest.WalkForwardValidationDto {
		return backtest.WalkForwardValidationDto{TuningStretchDays: tuningDays, ValidationStretchDays: validationDays, SelectionMetric: metric}
	}
	withValidationStart := walkForwardDays(365, stretchOf(180, 30, ""))
	withValidationStart.SpotScript.ValidationStartTime = walkForwardDate(2025, 6, 1)
	withoutAxes := walkForwardDays(365, stretchOf(180, 30, ""))
	withoutAxes.ParameterSweep = nil
	withoutWalkForward := walkForwardDays(365, stretchOf(180, 30, ""))
	withoutWalkForward.WalkForwardValidation = nil

	testCases := []struct {
		name            string
		kind            backtest.BacktestRunKindVo
		request         backtest.BacktestRunRequestDto
		cellCount       int
		expectedMessage []string
	}{
		{name: "no window fits", kind: backtest.BacktestRunSpotScript, request: walkForwardDays(200, stretchOf(180, 30, "")),
			cellCount: 2, expectedMessage: []string{"放不下任何一個窗格", "200 天"}},
		{name: "a tuning stretch longer than the stretch", kind: backtest.BacktestRunSpotScript,
			request: walkForwardDays(200, stretchOf(400, 30, "")), cellCount: 2, expectedMessage: []string{"放不下任何一個窗格"}},
		{name: "a validation stretch of zero days", kind: backtest.BacktestRunSpotScript,
			request: walkForwardDays(365, stretchOf(180, 0, "")), cellCount: 2, expectedMessage: []string{"驗證段長度要是正整數天"}},
		{name: "a tuning stretch of zero days", kind: backtest.BacktestRunSpotScript,
			request: walkForwardDays(365, stretchOf(0, 30, "")), cellCount: 2, expectedMessage: []string{"調參段長度要是正整數天"}},
		{name: "a validation start as well", kind: backtest.BacktestRunSpotScript, request: withValidationStart,
			cellCount: 2, expectedMessage: []string{"不能再指定驗證起點"}},
		{name: "a selection metric not on the list", kind: backtest.BacktestRunSpotScript,
			request: walkForwardDays(365, stretchOf(180, 30, "sharpeRatio")), cellCount: 2,
			expectedMessage: []string{"sharpeRatio", "totalReturnRate", "maximumDrawdown", "winRate"}},
		{name: "no sweep axes", kind: backtest.BacktestRunSpotScript, request: withoutAxes,
			cellCount: 0, expectedMessage: []string{"掃描軸"}},
		{name: "no walk-forward validation", kind: backtest.BacktestRunSpotScript, request: withoutWalkForward,
			cellCount: 2, expectedMessage: []string{"沒有帶滾動驗證"}},
		{name: "a kind whose request is missing", kind: backtest.BacktestRunContractScript,
			request: walkForwardDays(365, stretchOf(180, 30, "")), cellCount: 2, expectedMessage: []string{"沒有帶要驗證的回測要求"}},
		{name: "25 windows", kind: backtest.BacktestRunSpotScript, request: walkForwardDays(26, stretchOf(1, 1, "")),
			cellCount: 4, expectedMessage: []string{"最多 24 個窗格", "這次是 25 個"}},
		{name: "more trials than one full sweep", kind: backtest.BacktestRunSpotScript,
			request: walkForwardDays(6, stretchOf(1, 1, "")), cellCount: 25,
			expectedMessage: []string{"試算最多 100 次", "這次是 125 次"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := domains.NewWalkForwardValidationDomain(
				testCase.kind, testCase.request, testCase.cellCount, 100, walkForwardCutAt)

			require.ErrorIs(t, err, domains.ErrWalkForwardValidationInvalid)
			for _, expectedPart := range testCase.expectedMessage {
				assert.Contains(t, err.Error(), expectedPart)
			}
		})
	}
}

func TestWalkForwardValidationChecksNoTrialCountForARunAlreadyAccepted(t *testing.T) {
	request := walkForwardDays(6, backtest.WalkForwardValidationDto{TuningStretchDays: 1, ValidationStretchDays: 1})

	walkForwardDomain, err := domains.NewWalkForwardValidationDomain(backtest.BacktestRunSpotScript, request, 25, 0, walkForwardCutAt)

	require.NoError(t, err)
	assert.Equal(t, 5, walkForwardDomain.WindowCount())
}

func TestWalkForwardValidationReadsItsSelectionMetric(t *testing.T) {
	testCases := []struct {
		submitted string
		expected  backtest.WalkForwardSelectionMetricVo
	}{
		{submitted: "", expected: backtest.WalkForwardSelectionTotalReturnRate},
		{submitted: " maximumDrawdown ", expected: backtest.WalkForwardSelectionMaximumDrawdown},
		{submitted: "winRate", expected: backtest.WalkForwardSelectionWinRate},
	}

	for _, testCase := range testCases {
		t.Run(testCase.submitted, func(t *testing.T) {
			request := walkForwardDays(365, backtest.WalkForwardValidationDto{
				TuningStretchDays: 180, ValidationStretchDays: 30, SelectionMetric: testCase.submitted})

			walkForwardDomain, err := domains.NewWalkForwardValidationDomain(backtest.BacktestRunSpotScript, request, 2, 100, walkForwardCutAt)

			require.NoError(t, err)
			assert.Equal(t, testCase.expected, walkForwardDomain.SelectionMetric())
		})
	}
}

func TestWalkForwardValidationCutsEveryKindOfRequest(t *testing.T) {
	stretch := func(request backtest.BacktestRunRequestDto) backtest.BacktestRunRequestDto {
		startTime, endTime := walkForwardDate(2025, 1, 1), walkForwardDayEnd(2025, 7, 29)
		switch {
		case request.ContractScript != nil:
			request.ContractScript.StartTime, request.ContractScript.EndTime = startTime, endTime
		case request.SpotTradingStrategy != nil:
			request.SpotTradingStrategy.StartTime, request.SpotTradingStrategy.EndTime = startTime, endTime
		case request.ContractTradingStrategy != nil:
			request.ContractTradingStrategy.StartTime, request.ContractTradingStrategy.EndTime = startTime, endTime
		}
		request.ParameterSweep = &backtest.ParameterSweepDto{Axes: []backtest.ParameterSweepAxisDto{sweepList("stopLossPercentage", "1", "2")}}
		request.WalkForwardValidation = &backtest.WalkForwardValidationDto{TuningStretchDays: 180, ValidationStretchDays: 30}

		return request
	}
	testCases := []struct {
		kind    backtest.BacktestRunKindVo
		request backtest.BacktestRunRequestDto
	}{
		{kind: backtest.BacktestRunContractScript, request: stretch(sweptContractScriptRequest())},
		{kind: backtest.BacktestRunSpotTradingStrategy, request: stretch(sweptTradingStrategyRequest(backtest.BacktestRunSpotTradingStrategy))},
		{kind: backtest.BacktestRunContractTradingStrategy, request: stretch(sweptTradingStrategyRequest(backtest.BacktestRunContractTradingStrategy))},
	}

	for _, testCase := range testCases {
		t.Run(string(testCase.kind), func(t *testing.T) {
			walkForwardDomain, err := domains.NewWalkForwardValidationDomain(testCase.kind, testCase.request, 2, 100, walkForwardCutAt)

			require.NoError(t, err)
			assert.Equal(t, 1, walkForwardDomain.WindowCount())
		})
	}
}

func TestWalkForwardValidationBuildsEachStretchSweep(t *testing.T) {
	request := walkForwardSpotRequest(walkForwardDate(2025, 1, 1), walkForwardDayEnd(2025, 12, 31),
		backtest.WalkForwardValidationDto{TuningStretchDays: 180, ValidationStretchDays: 30})
	from, to, step := decimal.NewFromInt(10), decimal.NewFromInt(30), decimal.NewFromInt(10)
	request.ParameterSweep.Axes = append(request.ParameterSweep.Axes, backtest.ParameterSweepAxisDto{
		Field: "strategyScriptParameter", StrategyScriptParameterName: "均線週期", From: &from, To: &to, Step: &step})
	walkForwardDomain, err := domains.NewWalkForwardValidationDomain(backtest.BacktestRunSpotScript, request, 6, 100, walkForwardCutAt)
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
func walkForwardWindowRow(tuningReturnRate float64, validationReturnRate float64) backtest.WalkForwardWindowDto {
	return backtest.WalkForwardWindowDto{
		ChosenValues:      sweepDecimals("1"),
		TuningSummary:     &backtest.ParameterSweepSummaryDto{Spot: &backtest.BacktestSummaryDto{TotalReturnRate: tuningReturnRate}},
		ValidationSummary: &backtest.ParameterSweepSummaryDto{Contract: &backtest.ContractBacktestSummaryDto{TotalReturnRate: validationReturnRate}},
	}
}

func TestWalkForwardValidationAddsUpTheWindows(t *testing.T) {
	noSelectable := backtest.WalkForwardWindowDto{NoSelectableValues: true}
	failedValidation := walkForwardWindowRow(0.9, 0)
	failedValidation.ValidationSummary, failedValidation.FailureReason = nil, "腳本出錯"
	testCases := []struct {
		name               string
		tuningDays         int
		validationDays     int
		windows            []backtest.WalkForwardWindowDto
		expectedCombined   *float64
		expectedEfficiency *float64
	}{
		{name: "validation returns compound in order", tuningDays: 365, validationDays: 365,
			windows:          []backtest.WalkForwardWindowDto{walkForwardWindowRow(0.2, 0.10), walkForwardWindowRow(0.2, -0.05)},
			expectedCombined: new(0.045), expectedEfficiency: new(0.125)},
		{name: "mean annualised validation over mean annualised tuning", tuningDays: 365, validationDays: 365,
			windows:          []backtest.WalkForwardWindowDto{walkForwardWindowRow(0.3, 0.1), walkForwardWindowRow(0.5, 0.3)},
			expectedCombined: new(0.43), expectedEfficiency: new(0.5)},
		{name: "each stretch is annualised by its own days", tuningDays: 730, validationDays: 365,
			windows:          []backtest.WalkForwardWindowDto{walkForwardWindowRow(0.21, 0.05)},
			expectedCombined: new(0.05), expectedEfficiency: new(0.5)},
		{name: "a tuning mean of zero cannot be worked out", tuningDays: 365, validationDays: 365,
			windows:          []backtest.WalkForwardWindowDto{walkForwardWindowRow(0.1, 0.1), walkForwardWindowRow(-0.1, 0.1)},
			expectedCombined: new(0.21), expectedEfficiency: nil},
		{name: "a losing tuning mean cannot be worked out", tuningDays: 365, validationDays: 365,
			windows:          []backtest.WalkForwardWindowDto{walkForwardWindowRow(-0.1, 0.1)},
			expectedCombined: new(0.1), expectedEfficiency: nil},
		{name: "windows with nothing chosen or a failed validation are left out", tuningDays: 365, validationDays: 365,
			windows: []backtest.WalkForwardWindowDto{
				walkForwardWindowRow(0.3, 0.1), noSelectable, failedValidation, walkForwardWindowRow(0.5, 0.3)},
			expectedCombined: new(0.43), expectedEfficiency: new(0.5)},
		{name: "no window counts", tuningDays: 365, validationDays: 365,
			windows:          []backtest.WalkForwardWindowDto{noSelectable, noSelectable},
			expectedCombined: nil, expectedEfficiency: nil},
		// Eightfold in one day, compounded 365 times, is past what a float64 holds.
		{name: "a validation return too large to annualise has no efficiency", tuningDays: 1, validationDays: 1,
			windows:          []backtest.WalkForwardWindowDto{walkForwardWindowRow(0.01, 7)},
			expectedCombined: new(7.0), expectedEfficiency: nil},
		{name: "a tuning return too large to annualise has no efficiency rather than zero", tuningDays: 1, validationDays: 1,
			windows:          []backtest.WalkForwardWindowDto{walkForwardWindowRow(7, 0.01)},
			expectedCombined: new(0.01), expectedEfficiency: nil},
		{name: "both returns too large to annualise have no efficiency", tuningDays: 1, validationDays: 1,
			windows:          []backtest.WalkForwardWindowDto{walkForwardWindowRow(7, 7)},
			expectedCombined: new(7.0), expectedEfficiency: nil},
		{name: "one window too large to annualise leaves the others without an efficiency", tuningDays: 1, validationDays: 1,
			windows:          []backtest.WalkForwardWindowDto{walkForwardWindowRow(0.01, 0.01), walkForwardWindowRow(0.01, 7)},
			expectedCombined: new(7.08), expectedEfficiency: nil},
		{name: "finite annualised returns whose ratio is too large have no efficiency", tuningDays: 365, validationDays: 365,
			windows:          []backtest.WalkForwardWindowDto{walkForwardWindowRow(1e-10, 1e300)},
			expectedCombined: new(1e300), expectedEfficiency: nil},
		{name: "validation returns too large to compound have no combined return", tuningDays: 365, validationDays: 365,
			windows:          []backtest.WalkForwardWindowDto{walkForwardWindowRow(1, 1e200), walkForwardWindowRow(1, 1e200)},
			expectedCombined: nil, expectedEfficiency: new(1e200)},
		{name: "a total loss after returns too large to compound has no combined return", tuningDays: 365, validationDays: 365,
			windows: []backtest.WalkForwardWindowDto{
				walkForwardWindowRow(1, 1e200), walkForwardWindowRow(1, 1e200), walkForwardWindowRow(1, -1)},
			expectedCombined: nil, expectedEfficiency: new(2e200 / 3)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := walkForwardDays(testCase.tuningDays+testCase.validationDays, backtest.WalkForwardValidationDto{
				TuningStretchDays: testCase.tuningDays, ValidationStretchDays: testCase.validationDays})
			walkForwardDomain, err := domains.NewWalkForwardValidationDomain(backtest.BacktestRunSpotScript, request, 2, 100, walkForwardCutAt)
			require.NoError(t, err)
			axes := []backtest.ParameterSweepAxisResultDto{{Label: "回測止損距離", Field: "stopLossPercentage"}}

			resultDto := walkForwardDomain.ToResultDto(axes, testCase.windows)

			assert.Equal(t, "totalReturnRate", resultDto.SelectionMetric)
			assert.Equal(t, axes, resultDto.Axes)
			assert.Equal(t, testCase.windows, resultDto.Windows)
			assertWalkForwardFigure(t, testCase.expectedCombined, resultDto.CombinedValidationReturnRate)
			assertWalkForwardFigure(t, testCase.expectedEfficiency, resultDto.WalkForwardEfficiency)
			// The result is stored as JSON, which holds no infinity and no NaN.
			_, marshalError := json.Marshal(resultDto)
			assert.NoError(t, marshalError)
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

func TestWalkForwardValidationDescribesItselfForAList(t *testing.T) {
	request := walkForwardDays(365, backtest.WalkForwardValidationDto{
		TuningStretchDays: 180, ValidationStretchDays: 30, SelectionMetric: "winRate"})
	walkForwardDomain, err := domains.NewWalkForwardValidationDomain(backtest.BacktestRunSpotScript, request, 2, 100, walkForwardCutAt)
	require.NoError(t, err)
	efficiency, combined := 0.5, 0.045

	description := walkForwardDomain.ToDescriptionDto(&efficiency, &combined)

	assert.Equal(t, backtest.WalkForwardValidationDescriptionDto{
		TuningStretchDays: 180, ValidationStretchDays: 30, SelectionMetric: "winRate", WindowCount: 6,
		WalkForwardEfficiency: &efficiency, CombinedValidationReturnRate: &combined,
	}, description)
}
