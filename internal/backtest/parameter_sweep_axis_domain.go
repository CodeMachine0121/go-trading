package backtest

import (
	"fmt"
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// ParameterSweepAxisDomain is one validated axis: which number varies and the values it takes. Its field table is the only place that knows how a field lands on each kind of request.
type ParameterSweepAxisDomain struct {
	field                       ParameterSweepFieldVo
	strategyScriptParameterName string
	signalSourceLabel           string
	values                      ParameterSweepValuesDomain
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

	if NewBacktestRunKindVo(string(kind)) == "" {
		return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 認不得的回測種類 %q", ErrParameterSweepInvalid, kind)
	}
	requestParts, isOfKind := NewBacktestRequestPartsDomain(kind, request)
	if !isOfKind {
		return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 參數掃描沒有帶要掃的回測要求", ErrParameterSweepInvalid)
	}
	if !requestParts.IsSweepable(field) {
		return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 現貨回測不能掃%s",
			ErrParameterSweepInvalid, parameterSweepFieldLabels[field])
	}

	axisDomain := ParameterSweepAxisDomain{field: field}
	if field == ParameterSweepStrategyScriptParameter {
		axisDomain.strategyScriptParameterName = strings.TrimSpace(axisDto.StrategyScriptParameterName)
		if axisDomain.strategyScriptParameterName == "" {
			return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 掃策略腳本參數要寫出參數的名字", ErrParameterSweepInvalid)
		}

		declaredParameters := requestParts.DeclaredParameters()
		if requestParts.ReplaysTradingStrategy() {
			axisDomain.signalSourceLabel = strings.TrimSpace(axisDto.SignalSourceLabel)
			if axisDomain.signalSourceLabel == "" {
				return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 交易策略掃 %q 要指明是哪一個信號來源",
					ErrParameterSweepInvalid, axisDomain.strategyScriptParameterName)
			}

			sourceParameters, isKnownSource := requestParts.DeclaredParametersOf(axisDomain.signalSourceLabel)
			if !isKnownSource {
				return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 這個交易策略沒有叫 %q 的信號來源",
					ErrParameterSweepInvalid, axisDomain.signalSourceLabel)
			}
			declaredParameters = sourceParameters
		}

		if !slices.ContainsFunc(declaredParameters, func(parameter strategyscript.StrategyScriptParameterWriteDto) bool {
			return strings.TrimSpace(parameter.Name) == axisDomain.strategyScriptParameterName
		}) {
			return ParameterSweepAxisDomain{}, fmt.Errorf("%w: 策略腳本沒有宣告 %q 這個參數",
				ErrParameterSweepInvalid, axisDomain.strategyScriptParameterName)
		}
	}

	values, valuesError := NewParameterSweepValuesDomain(axisDto, axisDomain.Label())
	if valuesError != nil {
		return ParameterSweepAxisDomain{}, valuesError
	}
	axisDomain.values = values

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
	return axisDomain.values.Count()
}

func (axisDomain ParameterSweepAxisDomain) Values() []decimal.Decimal {
	return axisDomain.values.List()
}

// IsSameParameterAs is true when two axes would vary the same number.
func (axisDomain ParameterSweepAxisDomain) IsSameParameterAs(other ParameterSweepAxisDomain) bool {
	return axisDomain.field == other.field &&
		axisDomain.strategyScriptParameterName == other.strategyScriptParameterName &&
		axisDomain.signalSourceLabel == other.signalSourceLabel
}

// AppliedTo is a copy of the request with this axis' number set to the value, sharing nothing the caller could see change.
func (axisDomain ParameterSweepAxisDomain) AppliedTo(
	kind BacktestRunKindVo, request BacktestRunRequestDto, value decimal.Decimal,
) BacktestRunRequestDto {
	// The axis was judged against this kind of request, so its parts can always be opened.
	requestParts, _ := NewBacktestRequestPartsDomain(kind, request)
	if axisDomain.field == ParameterSweepStrategyScriptParameter {
		return requestParts.WithParameterValue(
			axisDomain.signalSourceLabel, axisDomain.strategyScriptParameterName, value)
	}

	return requestParts.WithNumber(axisDomain.field, value)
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

// ParameterSweepValuesDomain is the values one axis tries, listed one by one or as a range.
type ParameterSweepValuesDomain struct {
	from decimal.Decimal
	step decimal.Decimal
	// valueCount is counted rather than listed, so a refused oversized axis is never expanded.
	valueCount decimal.Decimal
	listed     []decimal.Decimal
}

// NewParameterSweepValuesDomain names axisLabel in every refusal.
func NewParameterSweepValuesDomain(
	axisDto ParameterSweepAxisDto, axisLabel string,
) (ParameterSweepValuesDomain, error) {
	isRange := axisDto.From != nil || axisDto.To != nil || axisDto.Step != nil
	isListed := len(axisDto.Values) > 0
	valuesDomain := ParameterSweepValuesDomain{}
	switch {
	case isRange && isListed:
		return ParameterSweepValuesDomain{}, fmt.Errorf("%w: %s 的取值只能擇一寫法：起點終點間距，或直接列出",
			ErrParameterSweepInvalid, axisLabel)
	case isListed:
		seen := make(map[string]struct{}, len(axisDto.Values))
		for _, value := range axisDto.Values {
			if _, isSeen := seen[value.String()]; isSeen {
				return ParameterSweepValuesDomain{}, fmt.Errorf("%w: %s 的取值重複了：%s",
					ErrParameterSweepInvalid, axisLabel, value.String())
			}
			seen[value.String()] = struct{}{}
		}
		valuesDomain.listed = slices.Clone(axisDto.Values)
		valuesDomain.valueCount = decimal.NewFromInt(int64(len(axisDto.Values)))
	case axisDto.From == nil || axisDto.To == nil || axisDto.Step == nil:
		return ParameterSweepValuesDomain{}, fmt.Errorf("%w: %s 要給起點、終點與間距，或直接列出取值",
			ErrParameterSweepInvalid, axisLabel)
	case axisDto.From.GreaterThan(*axisDto.To):
		return ParameterSweepValuesDomain{}, fmt.Errorf("%w: %s 的起點不能大於終點",
			ErrParameterSweepInvalid, axisLabel)
	case !axisDto.Step.IsPositive():
		return ParameterSweepValuesDomain{}, fmt.Errorf("%w: %s 的間距要大於零",
			ErrParameterSweepInvalid, axisLabel)
	default:
		valuesDomain.from, valuesDomain.step = *axisDto.From, *axisDto.Step
		// The whole quotient is exact, so an end that sits on a step is taken and one between steps is not.
		stepsToEnd, _ := axisDto.To.Sub(*axisDto.From).QuoRem(*axisDto.Step, 0)
		valuesDomain.valueCount = stepsToEnd.Add(decimal.NewFromInt(1))
	}

	return valuesDomain, nil
}

// Count is the number of values without listing them.
func (valuesDomain ParameterSweepValuesDomain) Count() decimal.Decimal {
	return valuesDomain.valueCount
}

// List is the listed values in their order, or From, From+Step, … up to To, in exact decimals.
func (valuesDomain ParameterSweepValuesDomain) List() []decimal.Decimal {
	if valuesDomain.listed != nil {
		return slices.Clone(valuesDomain.listed)
	}

	valueCount := valuesDomain.valueCount.IntPart()
	values := make([]decimal.Decimal, 0, valueCount)
	for valueIndex := range valueCount {
		values = append(values, valuesDomain.from.Add(valuesDomain.step.Mul(decimal.NewFromInt(valueIndex))))
	}

	return values
}
