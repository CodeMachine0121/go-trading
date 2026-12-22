package domains

import (
	"slices"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

// WalkForwardTuningDomain is one window's tuning sweep and the cell it chooses: the best by the selection metric among cells that replayed and opened at least once.
type WalkForwardTuningDomain struct {
	metric       vo.WalkForwardSelectionMetricVo
	chosen       dto.ParameterSweepCellDto
	isChosen     bool
	chosenFigure float64
}

// NewWalkForwardTuningDomain walks the cells in matrix order and changes its choice only for a strictly better figure, so a tie keeps the earlier cell. A failed cell, one that opened nothing, and, when choosing by win rate, one that closed nothing take no part.
func NewWalkForwardTuningDomain(
	sweepResult dto.ParameterSweepResultDto, metric vo.WalkForwardSelectionMetricVo,
) WalkForwardTuningDomain {
	tuningDomain := WalkForwardTuningDomain{metric: metric}
	for _, cell := range sweepResult.Cells {
		// A failed cell carries a reason and no summary.
		if cell.Summary == nil {
			continue
		}
		figures := vo.NewBacktestSummaryFiguresVo(*cell.Summary)
		if figures.PositionOpenCount == 0 {
			continue
		}

		figure, isBetter := figures.TotalReturnRate, figures.TotalReturnRate > tuningDomain.chosenFigure
		switch metric {
		case vo.WalkForwardSelectionMaximumDrawdown:
			figure, isBetter = figures.MaximumDrawdown, figures.MaximumDrawdown < tuningDomain.chosenFigure
		case vo.WalkForwardSelectionWinRate:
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
func (tuningDomain WalkForwardTuningDomain) ChosenCell() (dto.ParameterSweepCellDto, bool) {
	return tuningDomain.chosen, tuningDomain.isChosen
}

// ToWindowDto is the window's row; validationCell is the one cell of the validation sweep, and is not read when nothing was chosen.
func (tuningDomain WalkForwardTuningDomain) ToWindowDto(
	window vo.WalkForwardWindowVo, validationCell dto.ParameterSweepCellDto,
) dto.WalkForwardWindowDto {
	windowDto := dto.WalkForwardWindowDto{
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
