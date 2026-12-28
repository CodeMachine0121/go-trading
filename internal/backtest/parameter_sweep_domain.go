package backtest

import (
	"errors"
	"fmt"
	"strings"

	"github.com/shopspring/decimal"
)

const maximumParameterSweepAxisCount = 2

// ParameterSweepDomain is a validated sweep over one request: its one or two axes and the cells they make.
type ParameterSweepDomain struct {
	kind    BacktestRunKindVo
	request BacktestRunRequestDto
	axes    []ParameterSweepAxisDomain
}

// NewParameterSweepDomain judges the axes; with a maximumCellCount above zero it also refuses an axis that alone holds more values than that, since such a sweep can never fit and listing its values would be wasted. Zero checks no count, for a sweep already accepted.
func NewParameterSweepDomain(
	kind BacktestRunKindVo, request BacktestRunRequestDto, sweepDto ParameterSweepDto, maximumCellCount int,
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
			return ParameterSweepDomain{}, sweepDomain.CheckCellCount(maximumCellCount)
		}
	}

	return sweepDomain, nil
}

// CheckCellCount refuses more cells than maximumCellCount, naming both; it is judged after every value, so a sweep with a bad value hears about the value first.
func (sweepDomain ParameterSweepDomain) CheckCellCount(maximumCellCount int) error {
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
func (sweepDomain ParameterSweepDomain) CellRequest(values []decimal.Decimal) BacktestRunRequestDto {
	cellRequest := sweepDomain.request
	// A cell is one replay of its own, not another sweep.
	cellRequest.ParameterSweep, cellRequest.WalkForwardValidation, cellRequest.Portfolio = nil, nil, nil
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

// AxisValueTrials are the AxisValueCells as requests to judge, each named after the value it tries.
func (sweepDomain ParameterSweepDomain) AxisValueTrials() []ParameterSweepTrialDomain {
	// The cells come axis by axis and value by value, which is how a trial finds its axis and value.
	axisValueCells := sweepDomain.AxisValueCells()
	trials := make([]ParameterSweepTrialDomain, 0, len(axisValueCells))
	for axisIndex, axis := range sweepDomain.axes {
		for _, value := range axis.Values() {
			values := axisValueCells[len(trials)]
			description := fmt.Sprintf("%s 的 %s 不合法", axis.Label(), value.String())
			// With two axes a value is judged in a real cell, and the refusal names the value it sat beside.
			for partnerIndex, partner := range sweepDomain.axes {
				if partnerIndex != axisIndex {
					description += fmt.Sprintf("（搭配 %s %s）", partner.Label(), values[partnerIndex].String())
				}
			}
			trials = append(trials, NewParameterSweepTrialDomain(sweepDomain.CellRequest(values), description))
		}
	}

	return trials
}

// CombinationTrials is every whole cell of two axes; a single axis' cells are exactly its values, so it has none left to judge.
func (sweepDomain ParameterSweepDomain) CombinationTrials() []ParameterSweepTrialDomain {
	if len(sweepDomain.axes) < maximumParameterSweepAxisCount {
		return nil
	}

	cells := sweepDomain.Cells()
	trials := make([]ParameterSweepTrialDomain, 0, len(cells))
	for _, values := range cells {
		combination := make([]string, 0, len(values))
		for axisIndex, value := range values {
			combination = append(combination, fmt.Sprintf("%s %s", sweepDomain.axes[axisIndex].Label(), value.String()))
		}
		trials = append(trials, NewParameterSweepTrialDomain(
			sweepDomain.CellRequest(values), strings.Join(combination, " × ")+" 這一格 不合法"))
	}

	return trials
}

func (sweepDomain ParameterSweepDomain) ToDescriptionDto() ParameterSweepDescriptionDto {
	axes := make([]ParameterSweepAxisResultDto, 0, len(sweepDomain.axes))
	for _, axis := range sweepDomain.axes {
		axes = append(axes, axis.ToAxisResultDto())
	}

	return ParameterSweepDescriptionDto{Axes: axes, CellCount: sweepDomain.CellCount()}
}

func (sweepDomain ParameterSweepDomain) ToResultDto(cells []ParameterSweepCellDto) ParameterSweepResultDto {
	return ParameterSweepResultDto{Axes: sweepDomain.ToDescriptionDto().Axes, Cells: cells}
}

// parameterSweepFields lists the sweepable fields in the order a refusal names them.
var parameterSweepFields = []ParameterSweepFieldVo{
	ParameterSweepStrategyScriptParameter,
	ParameterSweepStopLossPercentage,
	ParameterSweepTakeProfitPercentage,
	ParameterSweepEntryCostPercentage,
	ParameterSweepExitCostPercentage,
	ParameterSweepLeverage,
	ParameterSweepSlippagePercentage,
}

// parameterSweepFieldLabels are the names a person reads the fixed fields by.
var parameterSweepFieldLabels = map[ParameterSweepFieldVo]string{
	ParameterSweepStrategyScriptParameter: "策略腳本參數",
	ParameterSweepStopLossPercentage:      "回測止損距離",
	ParameterSweepTakeProfitPercentage:    "回測止盈距離",
	ParameterSweepEntryCostPercentage:     "進場成本率",
	ParameterSweepExitCostPercentage:      "出場成本率",
	ParameterSweepLeverage:                "槓桿",
	ParameterSweepSlippagePercentage:      "滑價",
}

// ErrParameterSweepInvalid marks a sweep refused at submit, before any run is recorded; the message says which axis and why.
var ErrParameterSweepInvalid = errors.New("parameter sweep invalid")
