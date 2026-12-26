package strategyscript

import (
	"errors"
	"fmt"
	"math"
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

// StrategyScriptParametersDomain is a validated whole set of parameters, since uniqueness and the maximum look-back are set-level rules.
type StrategyScriptParametersDomain struct {
	parameters []StrategyScriptParameter
}

// NewStrategyScriptParametersDomain validates the set; an empty set is valid.
func NewStrategyScriptParametersDomain(
	declaredParameters []StrategyScriptParameterWriteDto,
) (StrategyScriptParametersDomain, error) {
	settledParameters := make([]StrategyScriptParameter, 0, len(declaredParameters))
	takenNames := make(map[string]struct{}, len(declaredParameters))
	declaresOrderFlowPriceStep := false

	for _, declaredParameter := range declaredParameters {
		settledParameter, settleError := settleStrategyScriptParameter(declaredParameter)
		if settleError != nil {
			return StrategyScriptParametersDomain{}, settleError
		}

		if _, isTaken := takenNames[settledParameter.Name]; isTaken {
			return StrategyScriptParametersDomain{}, fmt.Errorf(
				"%w: 參數名稱 %q 重複了，同一支策略腳本內不得重複",
				ErrStrategyScriptParameterValidation, settledParameter.Name)
		}
		takenNames[settledParameter.Name] = struct{}{}

		// One width per script: two would ask for two different footprints on the same bar, and the bar has room for one.
		if settledParameter.IsOrderFlowPriceStep() {
			if declaresOrderFlowPriceStep {
				return StrategyScriptParametersDomain{}, fmt.Errorf(
					"%w: 訂單流價位寬度至多宣告一個", ErrStrategyScriptParameterValidation)
			}
			declaresOrderFlowPriceStep = true
		}

		settledParameters = append(settledParameters, settledParameter)
	}

	return StrategyScriptParametersDomain{parameters: settledParameters}, nil
}

// Applying rejects undeclared names, keeps defaults for unsupplied values and re-validates every resulting value.
func (strategyScriptParametersDomain StrategyScriptParametersDomain) Applying(
	suppliedValues []StrategyScriptParameterValueDto,
) (StrategyScriptParametersDomain, error) {
	suppliedByName := make(map[string]float64, len(suppliedValues))
	for _, suppliedValue := range suppliedValues {
		suppliedName := strings.TrimSpace(suppliedValue.Name)
		if !strategyScriptParametersDomain.declares(suppliedName) {
			return StrategyScriptParametersDomain{}, fmt.Errorf(
				"%w: %q 不是這支策略腳本的參數",
				ErrStrategyScriptParameterValidation, suppliedValue.Name)
		}
		suppliedByName[suppliedName] = suppliedValue.Value
	}

	appliedParameters := make([]StrategyScriptParameter, 0, len(strategyScriptParametersDomain.parameters))
	for _, declaredParameter := range strategyScriptParametersDomain.parameters {
		appliedParameter := declaredParameter
		if suppliedValue, isSupplied := suppliedByName[declaredParameter.Name]; isSupplied {
			appliedParameter.DefaultValue = suppliedValue
		}

		if valueError := validateStrategyScriptParameterValue(appliedParameter); valueError != nil {
			return StrategyScriptParametersDomain{}, valueError
		}

		appliedParameters = append(appliedParameters, settleStrategyScriptParameterValue(appliedParameter))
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
		maximumLookbackCount = max(maximumLookbackCount, int(parameter.DefaultValue))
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
			priceStep, _ := contractorderflow.NewOrderFlowPriceStepDomain(parameter.DefaultValue)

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

	return int(parameter.DefaultValue), true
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

	return parameter.DefaultValue, true
}

func (strategyScriptParametersDomain StrategyScriptParametersDomain) ToEntities() []StrategyScriptParameter {
	storedParameters := make([]StrategyScriptParameter, len(strategyScriptParametersDomain.parameters))
	copy(storedParameters, strategyScriptParametersDomain.parameters)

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
) (StrategyScriptParameter, bool) {
	for _, parameter := range strategyScriptParametersDomain.parameters {
		if parameter.Name == name {
			return parameter, true
		}
	}

	return StrategyScriptParameter{}, false
}

func (strategyScriptParametersDomain StrategyScriptParametersDomain) declares(name string) bool {
	_, isDeclared := strategyScriptParametersDomain.find(name)

	return isDeclared
}

func settleStrategyScriptParameter(
	declaredParameter StrategyScriptParameterWriteDto,
) (StrategyScriptParameter, error) {
	settledName := strings.TrimSpace(declaredParameter.Name)
	if settledName == "" {
		return StrategyScriptParameter{}, fmt.Errorf(
			"%w: 參數名稱不得為空白", ErrStrategyScriptParameterValidation)
	}
	if len([]rune(settledName)) > maximumStrategyScriptParameterNameLength {
		return StrategyScriptParameter{}, fmt.Errorf(
			"%w: 參數名稱 %q 超過 %d 個字",
			ErrStrategyScriptParameterValidation, settledName, maximumStrategyScriptParameterNameLength)
	}

	kindDomain, kindError := NewStrategyScriptParameterKindDomain(declaredParameter.Kind)
	if kindError != nil {
		return StrategyScriptParameter{}, fmt.Errorf(
			"%w: %w", ErrStrategyScriptParameterValidation, kindError)
	}

	settledParameter := StrategyScriptParameter{
		Name:         settledName,
		Kind:         string(kindDomain.Value()),
		DefaultValue: declaredParameter.DefaultValue,
	}

	settledParameter = settleStrategyScriptParameterValue(settledParameter)
	if valueError := validateStrategyScriptParameterValue(settledParameter); valueError != nil {
		return StrategyScriptParameter{}, valueError
	}

	return settledParameter, nil
}

// validateStrategyScriptParameterValue requires look-back counts to be positive integers and order flow price steps to be positive; plain numbers are never judged.
func validateStrategyScriptParameterValue(parameter StrategyScriptParameter) error {
	if parameter.IsOrderFlowPriceStep() {
		if _, priceStepError := contractorderflow.NewOrderFlowPriceStepDomain(parameter.DefaultValue); priceStepError != nil {
			return fmt.Errorf("%w: 參數 %q %w", ErrStrategyScriptParameterValidation, parameter.Name, priceStepError)
		}

		return nil
	}

	if !parameter.IsLookbackCount() {
		return nil
	}

	if parameter.DefaultValue < 1 || parameter.DefaultValue != math.Trunc(parameter.DefaultValue) {
		return fmt.Errorf(
			"%w: 參數 %q 是回看根數，必須是大於零的整數，收到 %v",
			ErrStrategyScriptParameterValidation, parameter.Name, parameter.DefaultValue)
	}

	return nil
}

// settleStrategyScriptParameterValue normalises booleans to exactly zero or one instead of refusing them.
func settleStrategyScriptParameterValue(
	parameter StrategyScriptParameter,
) StrategyScriptParameter {
	if !parameter.IsBoolean() {
		return parameter
	}

	settledParameter := parameter
	settledParameter.DefaultValue = 0
	if parameter.IsTrue() {
		settledParameter.DefaultValue = 1
	}

	return settledParameter
}
