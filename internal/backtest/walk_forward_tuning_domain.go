package backtest

import (
	"slices"
)

// WalkForwardTuningDomain is one window's tuning sweep and the cell it chooses: the best by the selection metric among cells that replayed and opened at least once.
type WalkForwardTuningDomain struct {
	metric       WalkForwardSelectionMetricVo
	chosen       ParameterSweepCellDto
	isChosen     bool
	chosenFigure float64
}

// NewWalkForwardTuningDomain walks the cells in matrix order and changes its choice only for a strictly better figure, so a tie keeps the earlier cell. A failed cell, one that opened nothing, and, when choosing by win rate, one that closed nothing take no part.
func NewWalkForwardTuningDomain(
	sweepResult ParameterSweepResultDto, metric WalkForwardSelectionMetricVo,
) WalkForwardTuningDomain {
	tuningDomain := WalkForwardTuningDomain{metric: metric}
	for _, cell := range sweepResult.Cells {
		// A failed cell carries a reason and no summary.
		if cell.Summary == nil {
			continue
		}
		figures := NewBacktestSummaryFiguresVo(*cell.Summary)
		if figures.PositionOpenCount == 0 {
			continue
		}

		figure, isBetter := figures.TotalReturnRate, figures.TotalReturnRate > tuningDomain.chosenFigure
		switch metric {
		case WalkForwardSelectionMaximumDrawdown:
			figure, isBetter = figures.MaximumDrawdown, figures.MaximumDrawdown < tuningDomain.chosenFigure
		case WalkForwardSelectionWinRate:
			if figures.WinRate == nil {
				continue
			}
			figure, isBetter = *figures.WinRate, *figures.WinRate > tuningDomain.chosenFigure
		}
		if !tuningDomain.isChosen || isBetter {
			tuningDomain.chosen, tuningDomain.isChosen, tuningDomain.chosenFigure = cell, true, figure
		}
	}

	return tuningDomain
}

// ChosenCell is false when no cell could be chosen.
func (tuningDomain WalkForwardTuningDomain) ChosenCell() (ParameterSweepCellDto, bool) {
	return tuningDomain.chosen, tuningDomain.isChosen
}

// ToWindowDto is the window's row; validationCell is the one cell of the validation sweep, and is not read when nothing was chosen.
func (tuningDomain WalkForwardTuningDomain) ToWindowDto(
	window WalkForwardWindowVo, validationCell ParameterSweepCellDto,
) WalkForwardWindowDto {
	windowDto := WalkForwardWindowDto{
		TuningStartTime:     window.TuningStartTime,
		TuningEndTime:       window.TuningEndTime,
		ValidationStartTime: window.ValidationStartTime,
		ValidationEndTime:   window.ValidationEndTime,
		NoSelectableValues:  !tuningDomain.isChosen,
	}
	if !tuningDomain.isChosen {
		return windowDto
	}

	chosenFigure := tuningDomain.chosenFigure
	windowDto.ChosenValues = slices.Clone(tuningDomain.chosen.Values)
	windowDto.TuningSelectionFigure = &chosenFigure
	windowDto.TuningSummary = tuningDomain.chosen.Summary
	windowDto.ValidationSummary = validationCell.Summary
	windowDto.FailureReason = validationCell.FailureReason

	return windowDto
}
