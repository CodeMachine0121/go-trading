package script

import (
	"fmt"
	"reflect"

	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// indicatorScriptShape maps a declared value kind to the entry-point signature and result reading, keeping reflection out of the domain.
type indicatorScriptShape struct {
	resultType strategyscript.IndicatorResultTypeDomain
	// inputSliceType is K candles for spot scripts and contract bars for contract ones.
	inputSliceType reflect.Type
}

func (indicatorScriptShape indicatorScriptShape) entryPointType() reflect.Type {
	if indicatorScriptShape.resultType.IsSignal() {
		return reflect.FuncOf(
			[]reflect.Type{indicatorScriptShape.inputSliceType},
			[]reflect.Type{reflect.TypeOf(position.SignalVo(""))},
			false)
	}

	elementType := reflect.TypeOf(false)
	if indicatorScriptShape.resultType.HoldsNumbers() {
		elementType = reflect.TypeOf(float64(0))
	}

	if indicatorScriptShape.resultType.IsList() {
		elementType = reflect.SliceOf(elementType)
	}

	return reflect.FuncOf(
		[]reflect.Type{indicatorScriptShape.inputSliceType},
		[]reflect.Type{reflect.MapOf(reflect.TypeOf(""), elementType)},
		false)
}

// readValues relies on the signature check for shape; an empty result is valid.
func (indicatorScriptShape indicatorScriptShape) readValues(
	calculated reflect.Value,
) (map[string]indicator.IndicatorValueVo, error) {
	if indicatorScriptShape.resultType.IsSignal() {
		return indicatorScriptShape.readSignal(calculated)
	}

	indicatorValues := map[string]indicator.IndicatorValueVo{}

	calculatedValues := reflect.ValueOf(calculated.Interface())
	if calculatedValues.IsNil() {
		return indicatorValues, nil
	}

	valueIterator := calculatedValues.MapRange()
	for valueIterator.Next() {
		indicatorValues[valueIterator.Key().String()] =
			indicatorScriptShape.valueOf(valueIterator.Value())
	}

	return indicatorValues, nil
}

// readSignal rejects an unset (zero) signal as the script's mistake.
func (indicatorScriptShape indicatorScriptShape) readSignal(
	calculated reflect.Value,
) (map[string]indicator.IndicatorValueVo, error) {
	signal := position.SignalVo(reflect.ValueOf(calculated.Interface()).String())

	switch signal {
	case position.SignalBuy, position.SignalSell, position.SignalHold:
		return map[string]indicator.IndicatorValueVo{position.SignalIndicatorKey: {Signal: signal}}, nil
	case "":
		return nil, fmt.Errorf(
			"%w: 算式產出了信號，但沒有設定方向——必須是 indicator.Buy、indicator.Sell 或 indicator.Hold 其中一個",
			strategyscript.ErrIndicatorScriptFailed)
	default:
		return nil, fmt.Errorf(
			"%w: 認不得的信號 %q——必須是 indicator.Buy、indicator.Sell 或 indicator.Hold 其中一個",
			strategyscript.ErrIndicatorScriptFailed, string(signal))
	}
}

// valueOf stores a single value and a series alike.
func (indicatorScriptShape indicatorScriptShape) valueOf(
	calculatedValue reflect.Value,
) indicator.IndicatorValueVo {
	elements := []reflect.Value{calculatedValue}
	if indicatorScriptShape.resultType.IsList() {
		elements = make([]reflect.Value, 0, calculatedValue.Len())
		for elementIndex := range calculatedValue.Len() {
			elements = append(elements, calculatedValue.Index(elementIndex))
		}
	}

	if !indicatorScriptShape.resultType.HoldsNumbers() {
		booleans := make([]bool, 0, len(elements))
		for _, element := range elements {
			booleans = append(booleans, element.Bool())
		}

		return indicator.IndicatorValueVo{IsList: indicatorScriptShape.resultType.IsList(), Booleans: booleans}
	}

	numbers := make([]float64, 0, len(elements))
	for _, element := range elements {
		numbers = append(numbers, element.Float())
	}

	return indicator.IndicatorValueVo{IsList: indicatorScriptShape.resultType.IsList(), Numbers: numbers}
}
