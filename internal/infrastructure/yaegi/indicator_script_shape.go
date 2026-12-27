package yaegi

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

// readValues relies on the signature check for shape; an empty result is valid, and a single value is stored like a series.
func (indicatorScriptShape indicatorScriptShape) readValues(
	calculated reflect.Value,
) (map[string]indicator.IndicatorValueVo, error) {
	if indicatorScriptShape.resultType.IsSignal() {
		signal := position.SignalVo(reflect.ValueOf(calculated.Interface()).String())
		switch signal {
		case position.SignalBuy, position.SignalSell, position.SignalHold:
			return map[string]indicator.IndicatorValueVo{position.SignalIndicatorKey: {Signal: signal}}, nil
		case "":
			// An unset signal is the script's mistake.
			return nil, fmt.Errorf(
				"%w: 算式產出了信號，但沒有設定方向——必須是 indicator.Buy、indicator.Sell 或 indicator.Hold 其中一個",
				strategyscript.ErrIndicatorScriptFailed)
		default:
			return nil, fmt.Errorf(
				"%w: 認不得的信號 %q——必須是 indicator.Buy、indicator.Sell 或 indicator.Hold 其中一個",
				strategyscript.ErrIndicatorScriptFailed, string(signal))
		}
	}

	indicatorValues := map[string]indicator.IndicatorValueVo{}

	calculatedValues := reflect.ValueOf(calculated.Interface())
	if calculatedValues.IsNil() {
		return indicatorValues, nil
	}

	isList := indicatorScriptShape.resultType.IsList()
	valueIterator := calculatedValues.MapRange()
	for valueIterator.Next() {
		elements := []reflect.Value{valueIterator.Value()}
		if isList {
			series := valueIterator.Value()
			elements = make([]reflect.Value, 0, series.Len())
			for elementIndex := range series.Len() {
				elements = append(elements, series.Index(elementIndex))
			}
		}

		indicatorValue := indicator.IndicatorValueVo{IsList: isList}
		if indicatorScriptShape.resultType.HoldsNumbers() {
			indicatorValue.Numbers = make([]float64, 0, len(elements))
			for _, element := range elements {
				indicatorValue.Numbers = append(indicatorValue.Numbers, element.Float())
			}
		} else {
			indicatorValue.Booleans = make([]bool, 0, len(elements))
			for _, element := range elements {
				indicatorValue.Booleans = append(indicatorValue.Booleans, element.Bool())
			}
		}
		indicatorValues[valueIterator.Key().String()] = indicatorValue
	}

	return indicatorValues, nil
}
