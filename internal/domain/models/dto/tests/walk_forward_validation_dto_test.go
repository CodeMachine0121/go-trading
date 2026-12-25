package dto_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
)

func TestBacktestRunRequestReplaysOnlyAStretch(t *testing.T) {
	submittedStart, submittedEnd := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	validationStart := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	stretchStart, stretchEnd := time.Date(2025, 6, 30, 0, 0, 0, 0, time.UTC), time.Date(2025, 7, 29, 23, 0, 0, 0, time.UTC)
	sweep := &dto.ParameterSweepDto{Axes: []dto.ParameterSweepAxisDto{{Field: "leverage"}}}
	testCases := []struct {
		name    string
		request dto.BacktestRunRequestDto
		stretch func(dto.BacktestRunRequestDto) (time.Time, time.Time, time.Time)
	}{
		{name: "a spot script", request: dto.BacktestRunRequestDto{SpotScript: &dto.BacktestRequestDto{
			StartTime: submittedStart, EndTime: submittedEnd, ValidationStartTime: validationStart, Symbol: "BTCUSDT"}},
			stretch: func(request dto.BacktestRunRequestDto) (time.Time, time.Time, time.Time) {
				return request.SpotScript.StartTime, request.SpotScript.EndTime, request.SpotScript.ValidationStartTime
			}},
		{name: "a contract script", request: dto.BacktestRunRequestDto{ContractScript: &dto.ContractBacktestRequestDto{
			StartTime: submittedStart, EndTime: submittedEnd, ValidationStartTime: validationStart, Symbol: "BTCUSDT"}},
			stretch: func(request dto.BacktestRunRequestDto) (time.Time, time.Time, time.Time) {
				return request.ContractScript.StartTime, request.ContractScript.EndTime, request.ContractScript.ValidationStartTime
			}},
		{name: "a spot trading strategy", request: dto.BacktestRunRequestDto{SpotTradingStrategy: &dto.TradingStrategyBacktestRequestDto{
			StartTime: submittedStart, EndTime: submittedEnd, ValidationStartTime: validationStart, Symbol: "BTCUSDT"}},
			stretch: func(request dto.BacktestRunRequestDto) (time.Time, time.Time, time.Time) {
				return request.SpotTradingStrategy.StartTime, request.SpotTradingStrategy.EndTime,
					request.SpotTradingStrategy.ValidationStartTime
			}},
		{name: "a contract trading strategy", request: dto.BacktestRunRequestDto{
			ContractTradingStrategy: &dto.ContractTradingStrategyBacktestRequestDto{
				StartTime: submittedStart, EndTime: submittedEnd, ValidationStartTime: validationStart, Symbol: "BTCUSDT"}},
			stretch: func(request dto.BacktestRunRequestDto) (time.Time, time.Time, time.Time) {
				return request.ContractTradingStrategy.StartTime, request.ContractTradingStrategy.EndTime,
					request.ContractTradingStrategy.ValidationStartTime
			}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			testCase.request.ParameterSweep = sweep

			stretched := testCase.request.WithinStretch(stretchStart, stretchEnd)

			startTime, endTime, splitAt := testCase.stretch(stretched)
			assert.Equal(t, stretchStart, startTime)
			assert.Equal(t, stretchEnd, endTime)
			assert.True(t, splitAt.IsZero())
			assert.Same(t, sweep, stretched.ParameterSweep)
			submittedStartTime, submittedEndTime, submittedSplitAt := testCase.stretch(testCase.request)
			assert.Equal(t, submittedStart, submittedStartTime)
			assert.Equal(t, submittedEnd, submittedEndTime)
			assert.Equal(t, validationStart, submittedSplitAt)
		})
	}
}

func TestABacktestRunResultWritesAWalkForwardValidationAsItself(t *testing.T) {
	combined := 0.045
	resultDto := dto.BacktestRunResultDto{
		ParameterSweep: &dto.ParameterSweepResultDto{},
		WalkForwardValidation: &dto.WalkForwardValidationResultDto{
			SelectionMetric: "totalReturnRate",
			Axes:            []dto.ParameterSweepAxisResultDto{{Label: "槓桿", Field: "leverage"}},
			Windows: []dto.WalkForwardWindowDto{{
				ChosenValues: []decimal.Decimal{decimal.NewFromInt(3)}, NoSelectableValues: false,
				ValidationSummary: &dto.ParameterSweepSummaryDto{Spot: &dto.BacktestSummaryDto{TotalReturnRate: 0.1}},
			}},
			CombinedValidationReturnRate: &combined,
		},
	}

	written, err := json.Marshal(resultDto)

	require.NoError(t, err)
	decoded := map[string]any{}
	require.NoError(t, json.Unmarshal(written, &decoded))
	assert.Equal(t, "totalReturnRate", decoded["selectionMetric"])
	assert.Equal(t, 0.045, decoded["combinedValidationReturnRate"])
	assert.Nil(t, decoded["walkForwardEfficiency"])
	assert.Contains(t, decoded, "walkForwardEfficiency")
	assert.NotContains(t, decoded, "cells")
	windows, isList := decoded["windows"].([]any)
	require.True(t, isList)
	require.Len(t, windows, 1)
	window := windows[0].(map[string]any)
	for _, key := range []string{"tuningStartTime", "tuningEndTime", "validationStartTime", "validationEndTime",
		"chosenValues", "tuningSelectionFigure", "tuningSummary", "validationSummary", "noSelectableValues", "failureReason"} {
		assert.Contains(t, window, key)
	}
	assert.Equal(t, 0.1, window["validationSummary"].(map[string]any)["totalReturnRate"])
}

func TestAListedRunLeavesOutAWalkForwardValidationItIsNot(t *testing.T) {
	written, err := json.Marshal(dto.BacktestRunDto{})

	require.NoError(t, err)
	assert.NotContains(t, string(written), "walkForwardValidation")
}
