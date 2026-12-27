package backtest

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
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
func (sweepDomain ParameterSweepDomain) CellRequest(values []decimal.Decimal) BacktestRunRequestDto {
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

// ParameterSweepTrialDomain is one cell that will run, judged before the sweep is accepted.
type ParameterSweepTrialDomain struct {
	request BacktestRunRequestDto
	// description says which value or combination is refused when the cell is.
	description string
}

func NewParameterSweepTrialDomain(request BacktestRunRequestDto, description string) ParameterSweepTrialDomain {
	return ParameterSweepTrialDomain{request: request, description: description}
}

func (trialDomain ParameterSweepTrialDomain) Request() BacktestRunRequestDto {
	return trialDomain.request
}

func (trialDomain ParameterSweepTrialDomain) RefusedFor(refusal error) error {
	return fmt.Errorf("%w: %s——%w", ErrParameterSweepInvalid, trialDomain.description, refusal)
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

// ParameterSweepAxisDomain is one validated axis: which number varies and the values it takes. Its field table is the only place that knows how a field lands on each kind of request.
type ParameterSweepAxisDomain struct {
	field                       ParameterSweepFieldVo
	strategyScriptParameterName string
	signalSourceLabel           string
	from                        decimal.Decimal
	step                        decimal.Decimal
	// valueCount is counted rather than listed, so a refused oversized axis is never expanded.
	valueCount decimal.Decimal
	listed     []decimal.Decimal
}

func NewParameterSweepAxisDomain(
	kind BacktestRunKindVo, request BacktestRunRequestDto, axisDto ParameterSweepAxisDto,
) (ParameterSweepAxisDomain, error) {
	field := ParameterSweepFieldVo(strings.TrimSpace(axisDto.Field))
	if !slices.Contains(parameterSweepFields, field) {
		sweepable := make([]string, 0, len(parameterSweepFields))
		for _, sweepableField := range parameterSweepFields {
			sweepable = append(sweepable, fmt.Sprintf("%s（%s）", sweepableField, parameterSweepFieldLabels[sweepableField]))
		}

		return ParameterSweepAxisDomain{}, fmt.Errorf("%w: %q 不能掃，可掃的參數有 %s",
			ErrParameterSweepInvalid, axisDto.Field, strings.Join(sweepable, "、"))
	}

	isContract := kind == BacktestRunContractScript || kind == BacktestRunContractTradingStrategy
	isTradingStrategy := kind == BacktestRunSpotTradingStrategy || kind == BacktestRunContractTradingStrategy
	if kind != BacktestRunSpotScript && !isContract && !isTradingStrategy {
		return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 認不得的回測種類 %q", ErrParameterSweepInvalid, kind)
	}
	if (kind == BacktestRunSpotScript && request.SpotScript == nil) ||
		(kind == BacktestRunContractScript && request.ContractScript == nil) ||
		(kind == BacktestRunSpotTradingStrategy && request.SpotTradingStrategy == nil) ||
		(kind == BacktestRunContractTradingStrategy && request.ContractTradingStrategy == nil) {
		return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 參數掃描沒有帶要掃的回測要求", ErrParameterSweepInvalid)
	}
	if !isContract && (field == ParameterSweepLeverage || field == ParameterSweepSlippagePercentage) {
		return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 現貨回測不能掃%s",
			ErrParameterSweepInvalid, parameterSweepFieldLabels[field])
	}

	axisDomain := ParameterSweepAxisDomain{field: field}
	if field == ParameterSweepStrategyScriptParameter {
		axisDomain.strategyScriptParameterName = strings.TrimSpace(axisDto.StrategyScriptParameterName)
		if axisDomain.strategyScriptParameterName == "" {
			return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 掃策略腳本參數要寫出參數的名字", ErrParameterSweepInvalid)
		}

		var declaredParameters []strategyscript.StrategyScriptParameterWriteDto
		switch kind {
		case BacktestRunSpotScript:
			declaredParameters = request.SpotScript.Parameters
		case BacktestRunContractScript:
			declaredParameters = request.ContractScript.Parameters
		default:
			axisDomain.signalSourceLabel = strings.TrimSpace(axisDto.SignalSourceLabel)
			if axisDomain.signalSourceLabel == "" {
				return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 交易策略掃 %q 要指明是哪一個信號來源",
					ErrParameterSweepInvalid, axisDomain.strategyScriptParameterName)
			}

			var signalSources []ResolvedSignalSourceDto
			if kind == BacktestRunSpotTradingStrategy {
				signalSources = request.SpotTradingStrategy.SignalSources
			} else {
				signalSources = request.ContractTradingStrategy.SignalSources
			}
			sourceIndex := slices.IndexFunc(signalSources, func(source ResolvedSignalSourceDto) bool {
				return strings.TrimSpace(source.Label) == axisDomain.signalSourceLabel
			})
			if sourceIndex < 0 {
				return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 這個交易策略沒有叫 %q 的信號來源",
					ErrParameterSweepInvalid, axisDomain.signalSourceLabel)
			}
			declaredParameters = signalSources[sourceIndex].Parameters
		}

		if !slices.ContainsFunc(declaredParameters, func(parameter strategyscript.StrategyScriptParameterWriteDto) bool {
			return strings.TrimSpace(parameter.Name) == axisDomain.strategyScriptParameterName
		}) {
			return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 策略腳本沒有宣告 %q 這個參數",
				ErrParameterSweepInvalid, axisDomain.strategyScriptParameterName)
		}
	}

	isRange := axisDto.From != nil || axisDto.To != nil || axisDto.Step != nil
	isListed := len(axisDto.Values) > 0
	switch {
	case isRange && isListed:
		return ParameterSweepAxisDomain{}, fmt.Errorf("%w: %s 的取值只能擇一寫法：起點終點間距，或直接列出",
			ErrParameterSweepInvalid, axisDomain.Label())
	case isListed:
		seen := make(map[string]struct{}, len(axisDto.Values))
		for _, value := range axisDto.Values {
			if _, isSeen := seen[value.String()]; isSeen {
				return ParameterSweepAxisDomain{}, fmt.Errorf("%w: %s 的取值重複了：%s",
					ErrParameterSweepInvalid, axisDomain.Label(), value.String())
			}
			seen[value.String()] = struct{}{}
		}
		axisDomain.listed = slices.Clone(axisDto.Values)
		axisDomain.valueCount = decimal.NewFromInt(int64(len(axisDto.Values)))
	case axisDto.From == nil || axisDto.To == nil || axisDto.Step == nil:
		return ParameterSweepAxisDomain{}, fmt.Errorf("%w: %s 要給起點、終點與間距，或直接列出取值",
			ErrParameterSweepInvalid, axisDomain.Label())
	case axisDto.From.GreaterThan(*axisDto.To):
		return ParameterSweepAxisDomain{}, fmt.Errorf("%w: %s 的起點不能大於終點",
			ErrParameterSweepInvalid, axisDomain.Label())
	case !axisDto.Step.IsPositive():
		return ParameterSweepAxisDomain{}, fmt.Errorf("%w: %s 的間距要大於零",
			ErrParameterSweepInvalid, axisDomain.Label())
	default:
		axisDomain.from, axisDomain.step = *axisDto.From, *axisDto.Step
		// The whole quotient is exact, so an end that sits on a step is taken and one between steps is not.
		stepsToEnd, _ := axisDto.To.Sub(*axisDto.From).QuoRem(*axisDto.Step, 0)
		axisDomain.valueCount = stepsToEnd.Add(decimal.NewFromInt(1))
	}

	return axisDomain, nil
}

// Label is the name a person reads the axis by: the parameter's own name, with its signal source when there is one.
func (axisDomain ParameterSweepAxisDomain) Label() string {
	switch {
	case axisDomain.signalSourceLabel != "":
		return axisDomain.signalSourceLabel + "／" + axisDomain.strategyScriptParameterName
	case axisDomain.strategyScriptParameterName != "":
		return axisDomain.strategyScriptParameterName
	default:
		return parameterSweepFieldLabels[axisDomain.field]
	}
}

// ValueCount is the number of values without listing them.
func (axisDomain ParameterSweepAxisDomain) ValueCount() decimal.Decimal {
	return axisDomain.valueCount
}

// Values are the listed values in their order, or From, From+Step, … up to To, in exact decimals.
func (axisDomain ParameterSweepAxisDomain) Values() []decimal.Decimal {
	if axisDomain.listed != nil {
		return slices.Clone(axisDomain.listed)
	}

	valueCount := axisDomain.valueCount.IntPart()
	values := make([]decimal.Decimal, 0, valueCount)
	for valueIndex := range valueCount {
		values = append(values, axisDomain.from.Add(axisDomain.step.Mul(decimal.NewFromInt(valueIndex))))
	}

	return values
}

// IsSameParameterAs is true when two axes would vary the same number.
func (axisDomain ParameterSweepAxisDomain) IsSameParameterAs(other ParameterSweepAxisDomain) bool {
	return axisDomain.field == other.field &&
		axisDomain.strategyScriptParameterName == other.strategyScriptParameterName &&
		axisDomain.signalSourceLabel == other.signalSourceLabel
}

// AppliedTo is the field table: a copy of the request with this axis' number set to the value, sharing nothing the caller could see change.
func (axisDomain ParameterSweepAxisDomain) AppliedTo(
	kind BacktestRunKindVo, request BacktestRunRequestDto, value decimal.Decimal,
) BacktestRunRequestDto {
	// parameterValuesWith overrides the parameter's value in a copy, adding it when the request left it at its default.
	parameterValuesWith := func(parameterValues []strategyscript.StrategyScriptParameterValueDto) []strategyscript.StrategyScriptParameterValueDto {
		varied := slices.Clone(parameterValues)
		for valueIndex, parameterValue := range varied {
			if strings.TrimSpace(parameterValue.Name) == axisDomain.strategyScriptParameterName {
				varied[valueIndex].Value = value.InexactFloat64()

				return varied
			}
		}

		return append(varied, strategyscript.StrategyScriptParameterValueDto{
			Name: axisDomain.strategyScriptParameterName, Value: value.InexactFloat64(),
		})
	}
	// signalSourcesWith copies the sources and varies only the named one's parameter.
	signalSourcesWith := func(signalSources []ResolvedSignalSourceDto) []ResolvedSignalSourceDto {
		varied := slices.Clone(signalSources)
		for sourceIndex, source := range varied {
			if strings.TrimSpace(source.Label) == axisDomain.signalSourceLabel {
				varied[sourceIndex].ParameterValues = parameterValuesWith(source.ParameterValues)
			}
		}

		return varied
	}

	applied := BacktestRunRequestDto{}
	switch kind {
	case BacktestRunSpotScript:
		spotRequest := *request.SpotScript
		switch axisDomain.field {
		case ParameterSweepStopLossPercentage:
			spotRequest.StopLossPercentage = value
		case ParameterSweepTakeProfitPercentage:
			spotRequest.TakeProfitPercentage = value
		case ParameterSweepEntryCostPercentage:
			spotRequest.EntryCostPercentage = value
		case ParameterSweepExitCostPercentage:
			spotRequest.ExitCostPercentage = value
		case ParameterSweepStrategyScriptParameter:
			spotRequest.ParameterValues = parameterValuesWith(spotRequest.ParameterValues)
		}
		applied.SpotScript = &spotRequest
	case BacktestRunContractScript:
		contractRequest := *request.ContractScript
		switch axisDomain.field {
		case ParameterSweepStopLossPercentage:
			contractRequest.StopLossPercentage = value
		case ParameterSweepTakeProfitPercentage:
			contractRequest.TakeProfitPercentage = value
		case ParameterSweepEntryCostPercentage:
			contractRequest.EntryCostPercentage = value
		case ParameterSweepExitCostPercentage:
			contractRequest.ExitCostPercentage = value
		case ParameterSweepLeverage:
			contractRequest.Leverage = value
		case ParameterSweepSlippagePercentage:
			contractRequest.SlippagePercentage = value
		case ParameterSweepStrategyScriptParameter:
			contractRequest.ParameterValues = parameterValuesWith(contractRequest.ParameterValues)
		}
		applied.ContractScript = &contractRequest
	case BacktestRunSpotTradingStrategy:
		strategyRequest := *request.SpotTradingStrategy
		switch axisDomain.field {
		case ParameterSweepStopLossPercentage:
			strategyRequest.StopLossPercentage = value
		case ParameterSweepTakeProfitPercentage:
			strategyRequest.TakeProfitPercentage = value
		case ParameterSweepEntryCostPercentage:
			strategyRequest.EntryCostPercentage = value
		case ParameterSweepExitCostPercentage:
			strategyRequest.ExitCostPercentage = value
		case ParameterSweepStrategyScriptParameter:
			strategyRequest.SignalSources = signalSourcesWith(strategyRequest.SignalSources)
		}
		applied.SpotTradingStrategy = &strategyRequest
	case BacktestRunContractTradingStrategy:
		strategyRequest := *request.ContractTradingStrategy
		switch axisDomain.field {
		case ParameterSweepStopLossPercentage:
			strategyRequest.StopLossPercentage = value
		case ParameterSweepTakeProfitPercentage:
			strategyRequest.TakeProfitPercentage = value
		case ParameterSweepEntryCostPercentage:
			strategyRequest.EntryCostPercentage = value
		case ParameterSweepExitCostPercentage:
			strategyRequest.ExitCostPercentage = value
		case ParameterSweepLeverage:
			strategyRequest.Leverage = value
		case ParameterSweepSlippagePercentage:
			strategyRequest.SlippagePercentage = value
		case ParameterSweepStrategyScriptParameter:
			strategyRequest.SignalSources = signalSourcesWith(strategyRequest.SignalSources)
		}
		applied.ContractTradingStrategy = &strategyRequest
	}

	return applied
}

func (axisDomain ParameterSweepAxisDomain) ToAxisResultDto() ParameterSweepAxisResultDto {
	return ParameterSweepAxisResultDto{
		Label:                       axisDomain.Label(),
		Field:                       string(axisDomain.field),
		StrategyScriptParameterName: axisDomain.strategyScriptParameterName,
		SignalSourceLabel:           axisDomain.signalSourceLabel,
		Values:                      axisDomain.Values(),
	}
}

// ErrParameterSweepInvalid marks a sweep refused at submit, before any run is recorded; the message says which axis and why.
var ErrParameterSweepInvalid = errors.New("parameter sweep invalid")
