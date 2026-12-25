package domains

import (
	"fmt"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

const maximumParameterSweepAxisCount = 2

// ParameterSweepDomain is a validated sweep over one request: its one or two axes and the cells they make.
type ParameterSweepDomain struct {
	kind    vo.BacktestRunKindVo
	request dto.BacktestRunRequestDto
	axes    []ParameterSweepAxisDomain
}

// NewParameterSweepDomain judges the axes; with a maximumCellCount above zero it also refuses an axis that alone holds more values than that, since such a sweep can never fit and listing its values would be wasted. Zero checks no count, for a sweep already accepted.
func NewParameterSweepDomain(
	kind vo.BacktestRunKindVo, request dto.BacktestRunRequestDto, sweepDto dto.ParameterSweepDto, maximumCellCount int,
) (ParameterSweepDomain, error) {
	if len(sweepDto.Axes) == 0 {
		return ParameterSweepDomain{}, fmt.Errorf("%w: 參數掃描至少要一個掃描軸", ErrParameterSweepInvalid)
	}
	if len(sweepDto.Axes) > maximumParameterSweepAxisCount {
		return ParameterSweepDomain{}, fmt.Errorf("%w: 最多兩個掃描軸，這次有 %d 個",
			ErrParameterSweepInvalid, len(sweepDto.Axes))
	}

	axes := make([]ParameterSweepAxisDomain, 0, len(sweepDto.Axes))
	for _, axisDto := range sweepDto.Axes {
		axis, axisError := NewParameterSweepAxisDomain(kind, request, axisDto)
		if axisError != nil {
			return ParameterSweepDomain{}, axisError
		}
		for _, earlierAxis := range axes {
			if earlierAxis.IsSameParameterAs(axis) {
				return ParameterSweepDomain{}, fmt.Errorf("%w: 兩軸不能是同一個參數（%s）",
					ErrParameterSweepInvalid, axis.Label())
			}
		}
		axes = append(axes, axis)
	}

	sweepDomain := ParameterSweepDomain{kind: kind, request: request, axes: axes}
	for _, axis := range axes {
		if maximumCellCount > 0 && axis.ValueCount().GreaterThan(decimal.NewFromInt(int64(maximumCellCount))) {
			return ParameterSweepDomain{}, sweepDomain.RequireWithin(maximumCellCount)
		}
	}

	return sweepDomain, nil
}

// RequireWithin refuses more cells than maximumCellCount, naming both; it is judged after every value, so a sweep with a bad value hears about the value first.
func (sweepDomain ParameterSweepDomain) RequireWithin(maximumCellCount int) error {
	cellCount := decimal.NewFromInt(1)
	for _, axis := range sweepDomain.axes {
		cellCount = cellCount.Mul(axis.ValueCount())
	}
	if cellCount.GreaterThan(decimal.NewFromInt(int64(maximumCellCount))) {
		return fmt.Errorf("%w: 一次參數掃描最多 %d 格，這次是 %s 格",
			ErrParameterSweepInvalid, maximumCellCount, cellCount.String())
	}

	return nil
}

func (sweepDomain ParameterSweepDomain) CellCount() int {
	cellCount := 1
	for _, axis := range sweepDomain.axes {
		cellCount *= int(axis.ValueCount().IntPart())
	}

	return cellCount
}

// Cells are every combination row by row: the first axis' values down, the second's across.
func (sweepDomain ParameterSweepDomain) Cells() [][]decimal.Decimal {
	cells := [][]decimal.Decimal{{}}
	for _, axis := range sweepDomain.axes {
		values := axis.Values()
		expanded := make([][]decimal.Decimal, 0, len(cells)*len(values))
		for _, cell := range cells {
			for _, value := range values {
				expanded = append(expanded, append(append(make([]decimal.Decimal, 0, len(cell)+1), cell...), value))
			}
		}
		cells = expanded
	}

	return cells
}

// CellRequest is the request with each axis' number set to the cell's value and everything else as submitted.
func (sweepDomain ParameterSweepDomain) CellRequest(values []decimal.Decimal) dto.BacktestRunRequestDto {
	cellRequest := sweepDomain.request
	for axisIndex, axis := range sweepDomain.axes {
		cellRequest = axis.AppliedTo(sweepDomain.kind, cellRequest, values[axisIndex])
	}

	return cellRequest
}

// AxisValueCells are, axis by axis and value by value, the cell holding that value beside every other axis' first value. Each is a real cell, never the submitted number of a swept field, so a value refused in one is refused in a combination that will run.
func (sweepDomain ParameterSweepDomain) AxisValueCells() [][]decimal.Decimal {
	firstValues := make([]decimal.Decimal, 0, len(sweepDomain.axes))
	for _, axis := range sweepDomain.axes {
		firstValues = append(firstValues, axis.Values()[0])
	}
	cells := [][]decimal.Decimal{}
	for axisIndex, axis := range sweepDomain.axes {
		for _, value := range axis.Values() {
			cell := append(make([]decimal.Decimal, 0, len(firstValues)), firstValues...)
			cell[axisIndex] = value
			cells = append(cells, cell)
		}
	}

	return cells
}

func (sweepDomain ParameterSweepDomain) ToDescriptionDto() dto.ParameterSweepDescriptionDto {
	axes := make([]dto.ParameterSweepAxisResultDto, 0, len(sweepDomain.axes))
	for _, axis := range sweepDomain.axes {
		axes = append(axes, axis.ToAxisResultDto())
	}

	return dto.ParameterSweepDescriptionDto{Axes: axes, CellCount: sweepDomain.CellCount()}
}

func (sweepDomain ParameterSweepDomain) ToResultDto(cells []dto.ParameterSweepCellDto) dto.ParameterSweepResultDto {
	return dto.ParameterSweepResultDto{Axes: sweepDomain.ToDescriptionDto().Axes, Cells: cells}
}
