package yaegi

import "github.com/CodeMachine0121/go-trading/internal/indicator"

type indicatorValuesWire map[string]indicatorValueWire

func newIndicatorValuesWire(indicatorValues map[string]indicator.IndicatorValueVo) indicatorValuesWire {
	valuesWire := make(indicatorValuesWire, len(indicatorValues))
	for indicatorName, indicatorValue := range indicatorValues {
		valuesWire[indicatorName] = newIndicatorValueWire(indicatorValue)
	}

	return valuesWire
}

// toIndicatorValues returns an empty map, never nil, for an empty set.
func (i indicatorValuesWire) toIndicatorValues() map[string]indicator.IndicatorValueVo {
	indicatorValues := make(map[string]indicator.IndicatorValueVo, len(i))
	for indicatorName, indicatorValue := range i {
		indicatorValues[indicatorName] = indicatorValue.toIndicatorValue()
	}

	return indicatorValues
}
