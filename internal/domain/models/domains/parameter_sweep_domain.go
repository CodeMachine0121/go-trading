package domains

import (
	"fmt"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/shopspring/decimal"
)

const maximumParameterSweepAxisCount = 2

// ParameterSweepDomain is a validated sweep over one request: its one or two axes and the cells they make.
type ParameterSweepDomain struct {
	kind    vo.BacktestRunKindVo
	request dto.BacktestRunRequestDto
	axes    []ParameterSweepAxisDomain
}

// NewParameterSweepDomain refuses a sweep of more cells than maximumCellCount; zero checks no count, for a sweep already accepted.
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
	cellCount := decimal.NewFromInt(1)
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
		cellCount = cellCount.Mul(axis.ValueCount())
	}

	if maximumCellCount > 0 && cellCount.GreaterThan(decimal.NewFromInt(int64(maximumCellCount))) {
		return ParameterSweepDomain{}, fmt.Errorf("%w: 一次參數掃描最多 %d 格，這次是 %s 格",
			ErrParameterSweepInvalid, maximumCellCount, cellCount.String())
	}

	return ParameterSweepDomain{kind: kind, request: request, axes: axes}, nil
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

// AxisValueRequests vary one axis at a time, axis by axis and value by value, the others left as submitted; while every field rule stands alone, judging these judges every cell.
func (sweepDomain ParameterSweepDomain) AxisValueRequests() []dto.BacktestRunRequestDto {
	requests := []dto.BacktestRunRequestDto{}
	for _, axis := range sweepDomain.axes {
		for _, value := range axis.Values() {
			requests = append(requests, axis.AppliedTo(sweepDomain.kind, sweepDomain.request, value))
		}
	}

	return requests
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
