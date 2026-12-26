package dto_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

func TestReplayResultsBecomeACellOfSummariesOnly(t *testing.T) {
	values := []decimal.Decimal{decimal.NewFromInt(20), decimal.NewFromInt(2)}
	winRate := 0.5
	spotSummary := dto.BacktestSummaryDto{TotalReturnRate: 0.12, WinRate: &winRate, PositionOpenCount: 3}
	contractSummary := dto.ContractBacktestSummaryDto{TotalReturnRate: -0.04, LiquidationExitCount: 1}
	validationStart := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

	t.Run("a spot report, split for validation", func(t *testing.T) {
		resultDto := dto.BacktestResultDto{
			Summary:             spotSummary,
			ClosedTrades:        []position.ClosedTradeDto{{}},
			EquityCurve:         []dto.EquityPointDto{{}},
			ValidationStartTime: &validationStart,
			InSample:            &dto.BacktestResultDto{Summary: dto.BacktestSummaryDto{TotalReturnRate: 0.2}},
			Validation:          &dto.BacktestResultDto{Summary: dto.BacktestSummaryDto{TotalReturnRate: -0.1}},
		}

		cellDto := resultDto.ToParameterSweepCellDto(values)

		assert.Equal(t, values, cellDto.Values)
		require.NotNil(t, cellDto.Summary)
		assert.Equal(t, &spotSummary, cellDto.Summary.Spot)
		assert.Nil(t, cellDto.Summary.Contract)
		require.NotNil(t, cellDto.InSampleSummary)
		assert.Equal(t, 0.2, cellDto.InSampleSummary.Spot.TotalReturnRate)
		require.NotNil(t, cellDto.ValidationSummary)
		assert.Equal(t, -0.1, cellDto.ValidationSummary.Spot.TotalReturnRate)
		assert.Empty(t, cellDto.FailureReason)
	})

	t.Run("a contract report, split for validation", func(t *testing.T) {
		resultDto := dto.ContractBacktestResultDto{
			Summary:    contractSummary,
			InSample:   &dto.ContractBacktestResultDto{Summary: dto.ContractBacktestSummaryDto{TotalReturnRate: 0.3}},
			Validation: &dto.ContractBacktestResultDto{Summary: dto.ContractBacktestSummaryDto{TotalReturnRate: 0.01}},
		}

		cellDto := resultDto.ToParameterSweepCellDto(values)

		require.NotNil(t, cellDto.Summary)
		assert.Equal(t, &contractSummary, cellDto.Summary.Contract)
		assert.Nil(t, cellDto.Summary.Spot)
		assert.Equal(t, 0.3, cellDto.InSampleSummary.Contract.TotalReturnRate)
		assert.Equal(t, 0.01, cellDto.ValidationSummary.Contract.TotalReturnRate)
	})

	t.Run("an unsplit report has no in-sample or validation summary", func(t *testing.T) {
		spotCell := dto.BacktestResultDto{Summary: spotSummary}.ToParameterSweepCellDto(values)
		contractCell := dto.ContractBacktestResultDto{Summary: contractSummary}.ToParameterSweepCellDto(values)

		assert.Nil(t, spotCell.InSampleSummary)
		assert.Nil(t, spotCell.ValidationSummary)
		assert.Nil(t, contractCell.InSampleSummary)
		assert.Nil(t, contractCell.ValidationSummary)
	})
}

func TestParameterSweepMatrixReadsAsAxesAndCellsOfWholeSummaries(t *testing.T) {
	spotSummary := dto.BacktestSummaryDto{TotalReturnRate: 0.12, PositionOpenCount: 3}
	contractSummary := dto.ContractBacktestSummaryDto{TotalReturnRate: -0.04, LiquidationExitCount: 1}
	resultDto := dto.ParameterSweepResultDto{
		Axes: []dto.ParameterSweepAxisResultDto{{Label: "均線週期", Field: "strategyScriptParameter",
			StrategyScriptParameterName: "均線週期", Values: []decimal.Decimal{decimal.NewFromInt(10)}}},
		Cells: []dto.ParameterSweepCellDto{
			dto.BacktestResultDto{Summary: spotSummary, ClosedTrades: []position.ClosedTradeDto{{}},
				EquityCurve: []dto.EquityPointDto{{}}}.ToParameterSweepCellDto([]decimal.Decimal{decimal.NewFromInt(10)}),
			{Values: []decimal.Decimal{decimal.NewFromInt(20)}, FailureReason: "腳本出錯"},
		},
	}

	encoded, err := json.Marshal(dto.BacktestRunResultDto{ParameterSweep: &resultDto})
	require.NoError(t, err)

	matrix := map[string]json.RawMessage{}
	require.NoError(t, json.Unmarshal(encoded, &matrix))
	assert.ElementsMatch(t, []string{"axes", "cells"}, keysOf(matrix))

	cells := []map[string]json.RawMessage{}
	require.NoError(t, json.Unmarshal(matrix["cells"], &cells))
	require.Len(t, cells, 2)
	assert.ElementsMatch(t, []string{"values", "summary", "inSampleSummary", "validationSummary", "failureReason"}, keysOf(cells[0]))

	summary := map[string]json.RawMessage{}
	require.NoError(t, json.Unmarshal(cells[0]["summary"], &summary))
	wholeSummary := map[string]json.RawMessage{}
	encodedSummary, _ := json.Marshal(spotSummary)
	require.NoError(t, json.Unmarshal(encodedSummary, &wholeSummary))
	assert.ElementsMatch(t, keysOf(wholeSummary), keysOf(summary))
	assert.JSONEq(t, "null", string(cells[1]["summary"]))
	assert.JSONEq(t, `"腳本出錯"`, string(cells[1]["failureReason"]))

	t.Run("a stored matrix reads back as the same summaries", func(t *testing.T) {
		stored := dto.ParameterSweepResultDto{Cells: []dto.ParameterSweepCellDto{
			{Summary: &dto.ParameterSweepSummaryDto{Spot: &spotSummary}},
			{Summary: &dto.ParameterSweepSummaryDto{Contract: &contractSummary}},
			{FailureReason: "腳本出錯"},
		}}
		encodedMatrix, encodeError := json.Marshal(stored)
		require.NoError(t, encodeError)

		readBack := dto.ParameterSweepResultDto{}
		require.NoError(t, json.Unmarshal(encodedMatrix, &readBack))

		require.Len(t, readBack.Cells, 3)
		require.NotNil(t, readBack.Cells[0].Summary.Spot)
		assert.Equal(t, 0.12, readBack.Cells[0].Summary.Spot.TotalReturnRate)
		assert.Equal(t, 3, readBack.Cells[0].Summary.Spot.PositionOpenCount)
		assert.Nil(t, readBack.Cells[0].Summary.Contract)
		require.NotNil(t, readBack.Cells[1].Summary.Contract)
		assert.Equal(t, -0.04, readBack.Cells[1].Summary.Contract.TotalReturnRate)
		assert.Equal(t, 1, readBack.Cells[1].Summary.Contract.LiquidationExitCount)
		assert.Nil(t, readBack.Cells[1].Summary.Spot)
		assert.Nil(t, readBack.Cells[2].Summary)
	})

	t.Run("an empty summary writes null and a broken one is refused", func(t *testing.T) {
		encodedEmpty, encodeError := json.Marshal(dto.ParameterSweepSummaryDto{})
		require.NoError(t, encodeError)
		assert.JSONEq(t, "null", string(encodedEmpty))

		broken := dto.ParameterSweepSummaryDto{}
		assert.Error(t, json.Unmarshal([]byte(`[1]`), &broken))
	})

	t.Run("an empty summary written as null reads back as no summary", func(t *testing.T) {
		readBack := dto.ParameterSweepSummaryDto{Spot: &spotSummary, Contract: &contractSummary}

		require.NoError(t, json.Unmarshal([]byte(`null`), &readBack))

		assert.Nil(t, readBack.Spot)
		assert.Nil(t, readBack.Contract)
	})
}

func keysOf(object map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}

	return keys
}
