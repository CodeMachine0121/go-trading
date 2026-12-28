package yaegi

import (
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// indicatorValueWire carries explicit presence flags because the encoding cannot tell an empty series from a missing
// one.
type indicatorValueWire struct {
	IsList      bool
	Numbers     []float64
	HasNumbers  bool
	Booleans    []bool
	HasBooleans bool
	Signal      position.SignalVo
}

func newIndicatorValueWire(indicatorValue indicator.IndicatorValueVo) indicatorValueWire {
	return indicatorValueWire{
		IsList:      indicatorValue.IsList,
		Numbers:     indicatorValue.Numbers,
		HasNumbers:  indicatorValue.Numbers != nil,
		Booleans:    indicatorValue.Booleans,
		HasBooleans: indicatorValue.Booleans != nil,
		Signal:      indicatorValue.Signal,
	}
}

func (i indicatorValueWire) toIndicatorValue() indicator.IndicatorValueVo {
	indicatorValue := indicator.IndicatorValueVo{IsList: i.IsList, Signal: i.Signal}
	if i.HasNumbers {
		indicatorValue.Numbers = append(make([]float64, 0, len(i.Numbers)), i.Numbers...)
	}
	if i.HasBooleans {
		indicatorValue.Booleans = append(make([]bool, 0, len(i.Booleans)), i.Booleans...)
	}

	return indicatorValue
}
