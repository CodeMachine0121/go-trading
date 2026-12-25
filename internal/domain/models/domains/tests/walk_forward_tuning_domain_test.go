package domains_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

// tunedCell is one tuning cell for the fast line value given, with these figures on a spot summary.
func tunedCell(fastLine string, returnRate float64, drawdown float64, winRate *float64, openCount int) dto.ParameterSweepCellDto {
	return dto.ParameterSweepCellDto{
		Values: sweepDecimals(fastLine),
		Summary: &dto.ParameterSweepSummaryDto{Spot: &dto.BacktestSummaryDto{
			TotalReturnRate: returnRate, MaximumDrawdown: drawdown, WinRate: winRate, PositionOpenCount: openCount,
		}},
	}
}

func failedTunedCell(fastLine string) dto.ParameterSweepCellDto {
	return dto.ParameterSweepCellDto{Values: sweepDecimals(fastLine), FailureReason: "腳本在第 2 根 K 線出錯"}
}

func TestWalkForwardTuningChoosesTheBestCell(t *testing.T) {
	testCases := []struct {
		name           string
		metric         vo.WalkForwardSelectionMetricVo
		cells          []dto.ParameterSweepCellDto
		expectedChoice string
		expectedFigure float64
	}{
		{name: "the highest total return", metric: vo.WalkForwardSelectionTotalReturnRate,
			cells:          []dto.ParameterSweepCellDto{tunedCell("10", 0.12, 0.3, nil, 2), tunedCell("20", 0.18, 0.4, nil, 2)},
			expectedChoice: "20", expectedFigure: 0.18},
		{name: "the lowest maximum drawdown", metric: vo.WalkForwardSelectionMaximumDrawdown,
			cells:          []dto.ParameterSweepCellDto{tunedCell("10", 0.1, 0.08, nil, 2), tunedCell("20", 0.3, 0.15, nil, 2)},
			expectedChoice: "10", expectedFigure: 0.08},
		{name: "the highest win rate", metric: vo.WalkForwardSelectionWinRate,
			cells:          []dto.ParameterSweepCellDto{tunedCell("10", 0.3, 0.1, new(0.40), 2), tunedCell("20", 0.1, 0.1, new(0.55), 2)},
			expectedChoice: "20", expectedFigure: 0.55},
		{name: "a tie keeps the earlier cell", metric: vo.WalkForwardSelectionTotalReturnRate,
			cells:          []dto.ParameterSweepCellDto{tunedCell("10", 0.18, 0.1, nil, 2), tunedCell("20", 0.18, 0.05, nil, 2)},
			expectedChoice: "10", expectedFigure: 0.18},
		{name: "a failed cell takes no part", metric: vo.WalkForwardSelectionTotalReturnRate,
			cells:          []dto.ParameterSweepCellDto{tunedCell("10", 0.05, 0.1, nil, 1), failedTunedCell("20")},
			expectedChoice: "10", expectedFigure: 0.05},
		{name: "a cell that opened nothing takes no part", metric: vo.WalkForwardSelectionMaximumDrawdown,
			cells:          []dto.ParameterSweepCellDto{tunedCell("30", 0, 0, nil, 0), tunedCell("10", 0.02, 0.08, nil, 1)},
			expectedChoice: "10", expectedFigure: 0.08},
		{name: "by win rate a cell that closed nothing takes no part", metric: vo.WalkForwardSelectionWinRate,
			cells:          []dto.ParameterSweepCellDto{tunedCell("10", 0.5, 0.1, nil, 1), tunedCell("20", 0.1, 0.1, new(0.3), 2)},
			expectedChoice: "20", expectedFigure: 0.3},
		{name: "a losing cell is still chosen when it is the best", metric: vo.WalkForwardSelectionTotalReturnRate,
			cells:          []dto.ParameterSweepCellDto{tunedCell("10", -0.2, 0.3, nil, 2), tunedCell("20", -0.05, 0.1, nil, 2)},
			expectedChoice: "20", expectedFigure: -0.05},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			tuningDomain := domains.NewWalkForwardTuningDomain(
				dto.ParameterSweepResultDto{Cells: testCase.cells}, testCase.metric)

			chosenCell, isChosen := tuningDomain.ChosenCell()
			windowDto := tuningDomain.ToWindowDto(vo.WalkForwardWindowVo{}, dto.ParameterSweepCellDto{})

			require.True(t, isChosen)
			assert.Equal(t, sweepDecimals(testCase.expectedChoice), chosenCell.Values)
			require.NotNil(t, windowDto.TuningSelectionFigure)
			assert.InDelta(t, testCase.expectedFigure, *windowDto.TuningSelectionFigure, 1e-12)
		})
	}
}

func TestWalkForwardTuningChoosesTheSameCellEveryTime(t *testing.T) {
	cells := []dto.ParameterSweepCellDto{tunedCell("10", 0.18, 0.1, nil, 2), tunedCell("20", 0.18, 0.1, nil, 2)}

	first, _ := domains.NewWalkForwardTuningDomain(dto.ParameterSweepResultDto{Cells: cells}, vo.WalkForwardSelectionTotalReturnRate).ChosenCell()
	again, _ := domains.NewWalkForwardTuningDomain(dto.ParameterSweepResultDto{Cells: cells}, vo.WalkForwardSelectionTotalReturnRate).ChosenCell()

	assert.Equal(t, sweepDecimals("10"), first.Values)
	assert.Equal(t, sweepDecimals("10"), again.Values)
}

func TestWalkForwardTuningWithNothingToChoose(t *testing.T) {
	window := vo.WalkForwardWindowVo{
		TuningStartTime: walkForwardDate(2025, 1, 1), TuningEndTime: walkForwardDayEnd(2025, 6, 29),
		ValidationStartTime: walkForwardDate(2025, 6, 30), ValidationEndTime: walkForwardDayEnd(2025, 7, 29),
	}
	tuningDomain := domains.NewWalkForwardTuningDomain(dto.ParameterSweepResultDto{Cells: []dto.ParameterSweepCellDto{
		tunedCell("10", 0, 0, nil, 0), failedTunedCell("20"), {Values: sweepDecimals("30")},
	}}, vo.WalkForwardSelectionTotalReturnRate)

	_, isChosen := tuningDomain.ChosenCell()
	windowDto := tuningDomain.ToWindowDto(window, dto.ParameterSweepCellDto{})

	assert.False(t, isChosen)
	assert.Equal(t, dto.WalkForwardWindowDto{
		TuningStartTime: window.TuningStartTime, TuningEndTime: window.TuningEndTime,
		ValidationStartTime: window.ValidationStartTime, ValidationEndTime: window.ValidationEndTime,
		NoSelectableValues: true,
	}, windowDto)
}

func TestWalkForwardTuningLaysOutTheWindowRow(t *testing.T) {
	window := vo.WalkForwardWindowVo{
		TuningStartTime: walkForwardDate(2025, 1, 1), TuningEndTime: walkForwardDayEnd(2025, 6, 29),
		ValidationStartTime: walkForwardDate(2025, 6, 30), ValidationEndTime: walkForwardDayEnd(2025, 7, 29),
	}
	chosen := tunedCell("20", 0.18, 0.1, new(0.6), 5)
	validationSummary := &dto.ParameterSweepSummaryDto{Spot: &dto.BacktestSummaryDto{
		TotalReturnRate: 0.04, MaximumDrawdown: 0.02, WinRate: new(0.5), PositionOpenCount: 2}}
	tuningDomain := domains.NewWalkForwardTuningDomain(dto.ParameterSweepResultDto{Cells: []dto.ParameterSweepCellDto{
		tunedCell("10", 0.12, 0.1, nil, 2), chosen,
	}}, vo.WalkForwardSelectionTotalReturnRate)
	testCases := []struct {
		name                      string
		validationCell            dto.ParameterSweepCellDto
		expectedValidationSummary *dto.ParameterSweepSummaryDto
		expectedFailureReason     string
	}{
		{name: "a validation summary", validationCell: dto.ParameterSweepCellDto{
			Values: sweepDecimals("20"), Summary: validationSummary}, expectedValidationSummary: validationSummary},
		{name: "a failed validation replay", validationCell: dto.ParameterSweepCellDto{
			Values: sweepDecimals("20"), FailureReason: "腳本在第 7 根 K 線出錯"},
			expectedFailureReason: "腳本在第 7 根 K 線出錯"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			windowDto := tuningDomain.ToWindowDto(window, testCase.validationCell)

			assert.Equal(t, dto.WalkForwardWindowDto{
				TuningStartTime: window.TuningStartTime, TuningEndTime: window.TuningEndTime,
				ValidationStartTime: window.ValidationStartTime, ValidationEndTime: window.ValidationEndTime,
				ChosenValues: sweepDecimals("20"), TuningSelectionFigure: new(0.18), TuningSummary: chosen.Summary,
				ValidationSummary: testCase.expectedValidationSummary, FailureReason: testCase.expectedFailureReason,
			}, windowDto)
		})
	}
}
