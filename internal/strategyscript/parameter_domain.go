package strategyscript

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// declarableStrategyScriptParameterKinds is every declarable kind, in the order offered back on an unrecognised declaration.
var declarableStrategyScriptParameterKinds = []StrategyScriptParameterKindVo{
	StrategyScriptParameterKindLookbackCount,
	StrategyScriptParameterKindNumber,
	StrategyScriptParameterKindBoolean,
	StrategyScriptParameterKindOrderFlowPriceStep,
}

// StrategyScriptParameterKindDomain is a declared parameter kind; its zero value is only returned alongside an error.
type StrategyScriptParameterKindDomain struct {
	value StrategyScriptParameterKindVo
}

// NewStrategyScriptParameterKindDomain matches case- and blank-insensitively and refuses an empty declaration rather than defaulting, since a wrong kind reads the wrong number of candles.
func NewStrategyScriptParameterKindDomain(declared string) (StrategyScriptParameterKindDomain, error) {
	normalizedDeclaration := strings.TrimSpace(declared)

	for _, declarableKind := range declarableStrategyScriptParameterKinds {
		if strings.EqualFold(string(declarableKind), normalizedDeclaration) {
			return StrategyScriptParameterKindDomain{value: declarableKind}, nil
		}
	}

	declarableSpellings := make([]string, 0, len(declarableStrategyScriptParameterKinds))
	for _, declarableKind := range declarableStrategyScriptParameterKinds {
		declarableSpellings = append(declarableSpellings, string(declarableKind))
	}

	return StrategyScriptParameterKindDomain{}, fmt.Errorf(
		"參數種類 %q 不在可宣告的種類之內：%s",
		declared, strings.Join(declarableSpellings, "、"))
}

func (strategyScriptParameterKindDomain StrategyScriptParameterKindDomain) Value() StrategyScriptParameterKindVo {
	return strategyScriptParameterKindDomain.value
}

var ErrStrategyScriptParameterValidation = errors.New("strategy script parameter validation failed")

// maximumStrategyScriptParameterNameLength keeps names screen-readable; the number of parameters is deliberately unbounded.
const maximumStrategyScriptParameterNameLength = 64

// StrategyScriptParameterDomain is one knob of a strategy script; its value always fits its kind.
type StrategyScriptParameterDomain struct {
	name  string
	kind  StrategyScriptParameterKindDomain
	value float64
}

func NewStrategyScriptParameterDomain(
	declaredParameter StrategyScriptParameterWriteDto,
) (StrategyScriptParameterDomain, error) {
	name := strings.TrimSpace(declaredParameter.Name)
	if name == "" {
		return StrategyScriptParameterDomain{}, fmt.Errorf(
			"%w: 參數名稱不得為空白", ErrStrategyScriptParameterValidation)
	}
	if len([]rune(name)) > maximumStrategyScriptParameterNameLength {
		return StrategyScriptParameterDomain{}, fmt.Errorf(
			"%w: 參數名稱 %q 超過 %d 個字",
			ErrStrategyScriptParameterValidation, name, maximumStrategyScriptParameterNameLength)
	}

	kind, kindError := NewStrategyScriptParameterKindDomain(declaredParameter.Kind)
	if kindError != nil {
		return StrategyScriptParameterDomain{}, fmt.Errorf(
			"%w: %w", ErrStrategyScriptParameterValidation, kindError)
	}

	return StrategyScriptParameterDomain{name: name, kind: kind}.Taking(declaredParameter.DefaultValue)
}

// Taking gives the knob another value: look-back counts must be positive integers and order flow price steps positive, booleans become exactly zero or one instead of being refused, and plain numbers are never judged.
func (parameterDomain StrategyScriptParameterDomain) Taking(value float64) (StrategyScriptParameterDomain, error) {
	switch parameterDomain.kind.Value() {
	case StrategyScriptParameterKindOrderFlowPriceStep:
		if _, priceStepError := contractorderflow.NewOrderFlowPriceStepDomain(value); priceStepError != nil {
			return StrategyScriptParameterDomain{}, fmt.Errorf(
				"%w: 參數 %q %w", ErrStrategyScriptParameterValidation, parameterDomain.name, priceStepError)
		}
	case StrategyScriptParameterKindLookbackCount:
		if value < 1 || value != math.Trunc(value) {
			return StrategyScriptParameterDomain{}, fmt.Errorf(
				"%w: 參數 %q 是回看根數，必須是大於零的整數，收到 %v",
				ErrStrategyScriptParameterValidation, parameterDomain.name, value)
		}
	case StrategyScriptParameterKindBoolean:
		// Written out rather than left as it is, because the value may be a negative zero.
		isTrue := value != 0
		value = 0
		if isTrue {
			value = 1
		}
	case StrategyScriptParameterKindNumber:
	}
	parameterDomain.value = value

	return parameterDomain, nil
}

func (parameterDomain StrategyScriptParameterDomain) Name() string {
	return parameterDomain.name
}

func (parameterDomain StrategyScriptParameterDomain) Value() float64 {
	return parameterDomain.value
}

// IsLookbackCount reports whether this parameter determines how many candles to read.
func (parameterDomain StrategyScriptParameterDomain) IsLookbackCount() bool {
	return parameterDomain.kind.Value() == StrategyScriptParameterKindLookbackCount
}

// IsOrderFlowPriceStep reports whether this parameter asks for order flow footprints at its width.
func (parameterDomain StrategyScriptParameterDomain) IsOrderFlowPriceStep() bool {
	return parameterDomain.kind.Value() == StrategyScriptParameterKindOrderFlowPriceStep
}

// IsTrue reads the parameter as a boolean: zero is false, anything else is true.
func (parameterDomain StrategyScriptParameterDomain) IsTrue() bool {
	return parameterDomain.value != 0
}

func (parameterDomain StrategyScriptParameterDomain) ToEntity() StrategyScriptParameter {
	return StrategyScriptParameter{
		Name:         parameterDomain.name,
		Kind:         string(parameterDomain.kind.Value()),
		DefaultValue: parameterDomain.value,
	}
}

func (parameterDomain StrategyScriptParameterDomain) ToDto() StrategyScriptParameterDto {
	return StrategyScriptParameterDto{
		Name:         parameterDomain.name,
		Kind:         string(parameterDomain.kind.Value()),
		DefaultValue: parameterDomain.value,
	}
}

// StrategyScriptParametersDomain is a validated whole set of parameters, since uniqueness and the maximum look-back are set-level rules.
type StrategyScriptParametersDomain struct {
	parameters []StrategyScriptParameterDomain
}

// NewStrategyScriptParametersDomain validates the set; an empty set is valid.
func NewStrategyScriptParametersDomain(
	declaredParameters []StrategyScriptParameterWriteDto,
) (StrategyScriptParametersDomain, error) {
	parameters := make([]StrategyScriptParameterDomain, 0, len(declaredParameters))
	takenNames := make(map[string]struct{}, len(declaredParameters))
	declaresOrderFlowPriceStep := false

	for _, declaredParameter := range declaredParameters {
		parameter, parameterError := NewStrategyScriptParameterDomain(declaredParameter)
		if parameterError != nil {
			return StrategyScriptParametersDomain{}, parameterError
		}

		if _, isTaken := takenNames[parameter.Name()]; isTaken {
			return StrategyScriptParametersDomain{}, fmt.Errorf(
				"%w: 參數名稱 %q 重複了，同一支策略腳本內不得重複",
				ErrStrategyScriptParameterValidation, parameter.Name())
		}
		takenNames[parameter.Name()] = struct{}{}

		// One width per script: two would ask for two different footprints on the same bar, and the bar has room for one.
		if parameter.IsOrderFlowPriceStep() && declaresOrderFlowPriceStep {
			return StrategyScriptParametersDomain{}, fmt.Errorf(
				"%w: 訂單流價位寬度至多宣告一個", ErrStrategyScriptParameterValidation)
		}
		declaresOrderFlowPriceStep = declaresOrderFlowPriceStep || parameter.IsOrderFlowPriceStep()

		parameters = append(parameters, parameter)
	}

	return StrategyScriptParametersDomain{parameters: parameters}, nil
}

// Applying rejects undeclared names and values their kind does not take, and keeps the default of every knob not supplied.
func (strategyScriptParametersDomain StrategyScriptParametersDomain) Applying(
	suppliedValues []StrategyScriptParameterValueDto,
) (StrategyScriptParametersDomain, error) {
	suppliedByName := make(map[string]float64, len(suppliedValues))
	for _, suppliedValue := range suppliedValues {
		suppliedName := strings.TrimSpace(suppliedValue.Name)
		if _, isDeclared := strategyScriptParametersDomain.find(suppliedName); !isDeclared {
			return StrategyScriptParametersDomain{}, fmt.Errorf(
				"%w: %q 不是這支策略腳本的參數",
				ErrStrategyScriptParameterValidation, suppliedValue.Name)
		}
		suppliedByName[suppliedName] = suppliedValue.Value
	}

	appliedParameters := slices.Clone(strategyScriptParametersDomain.parameters)
	for index, declaredParameter := range appliedParameters {
		suppliedValue, isSupplied := suppliedByName[declaredParameter.Name()]
		if !isSupplied {
			continue
		}

		appliedParameter, valueError := declaredParameter.Taking(suppliedValue)
		if valueError != nil {
			return StrategyScriptParametersDomain{}, valueError
		}
		appliedParameters[index] = appliedParameter
	}

	return StrategyScriptParametersDomain{parameters: appliedParameters}, nil
}

// MaximumLookbackCount is zero when no parameter is a look-back count.
func (strategyScriptParametersDomain StrategyScriptParametersDomain) MaximumLookbackCount() int {
	maximumLookbackCount := 0
	for _, parameter := range strategyScriptParametersDomain.parameters {
		if !parameter.IsLookbackCount() {
			continue
		}
		maximumLookbackCount = max(maximumLookbackCount, int(parameter.Value()))
	}

	return maximumLookbackCount
}

// ReplayWindowStart bounds a replayed run to the declared look-back, as a live round reads; without one it sees all history.
func (strategyScriptParametersDomain StrategyScriptParametersDomain) ReplayWindowStart(barCount int) int {
	lookbackCount := strategyScriptParametersDomain.MaximumLookbackCount()
	if lookbackCount == 0 {
		return 0
	}

	return max(0, barCount-lookbackCount)
}

// OrderFlowPriceStep is the width footprints are tallied at; false means the script asked for no order flow.
func (strategyScriptParametersDomain StrategyScriptParametersDomain) OrderFlowPriceStep() (contractorderflow.OrderFlowPriceStepDomain, bool) {
	for _, parameter := range strategyScriptParametersDomain.parameters {
		if parameter.IsOrderFlowPriceStep() {
			// Values are validated positive on settling and on applying, so this cannot fail.
			priceStep, _ := contractorderflow.NewOrderFlowPriceStepDomain(parameter.Value())

			return priceStep, true
		}
	}

	return contractorderflow.OrderFlowPriceStepDomain{}, false
}

// RequireMarketDataKind refuses order flow on K candle scripts: spot bars have no footprint to give, and ignoring the declaration would let the author believe it did something.
func (strategyScriptParametersDomain StrategyScriptParametersDomain) RequireMarketDataKind(
	marketDataKind market.MarketDataKindDomain,
) error {
	if _, declaresOrderFlow := strategyScriptParametersDomain.OrderFlowPriceStep(); declaresOrderFlow &&
		!marketDataKind.IsContract() {
		return fmt.Errorf("%w: 訂單流價位寬度只提供給合約行情種類的策略腳本", ErrStrategyScriptParameterValidation)
	}

	return nil
}

// LookbackCountOf's second result distinguishes an undeclared name from a broken algorithm.
func (strategyScriptParametersDomain StrategyScriptParametersDomain) LookbackCountOf(name string) (int, bool) {
	parameter, isDeclared := strategyScriptParametersDomain.find(name)
	if !isDeclared {
		return 0, false
	}

	return int(parameter.Value()), true
}

// BooleanOf reads the value already settled to exactly zero or one.
func (strategyScriptParametersDomain StrategyScriptParametersDomain) BooleanOf(name string) (bool, bool) {
	parameter, isDeclared := strategyScriptParametersDomain.find(name)
	if !isDeclared {
		return false, false
	}

	return parameter.IsTrue(), true
}

func (strategyScriptParametersDomain StrategyScriptParametersDomain) NumberOf(name string) (float64, bool) {
	parameter, isDeclared := strategyScriptParametersDomain.find(name)
	if !isDeclared {
		return 0, false
	}

	return parameter.Value(), true
}

func (strategyScriptParametersDomain StrategyScriptParametersDomain) ToEntities() []StrategyScriptParameter {
	storedParameters := make([]StrategyScriptParameter, 0, len(strategyScriptParametersDomain.parameters))
	for _, parameter := range strategyScriptParametersDomain.parameters {
		storedParameters = append(storedParameters, parameter.ToEntity())
	}

	return storedParameters
}

func (strategyScriptParametersDomain StrategyScriptParametersDomain) ToDtos() []StrategyScriptParameterDto {
	parameterDtos := make([]StrategyScriptParameterDto, 0, len(strategyScriptParametersDomain.parameters))
	for _, parameter := range strategyScriptParametersDomain.parameters {
		parameterDtos = append(parameterDtos, parameter.ToDto())
	}

	return parameterDtos
}

func (strategyScriptParametersDomain StrategyScriptParametersDomain) find(
	name string,
) (StrategyScriptParameterDomain, bool) {
	for _, parameter := range strategyScriptParametersDomain.parameters {
		if parameter.Name() == name {
			return parameter, true
		}
	}

	return StrategyScriptParameterDomain{}, false
}
