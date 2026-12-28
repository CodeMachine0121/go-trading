// Package indicatortest holds what the tests of the features above indicator set up the same way. It is a folder of its
// own because the tests of indicator use testsupport, which may therefore not import indicator.
package indicatortest

import (
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// SignalsSaying builds one signal per candle, filed under the well-known key, as a signal-kind
// script would.
func SignalsSaying(signals ...position.SignalVo) []map[string]indicator.IndicatorValueVo {
	perCandleIndicatorValues := make([]map[string]indicator.IndicatorValueVo, 0, len(signals))
	for _, signal := range signals {
		perCandleIndicatorValues = append(perCandleIndicatorValues,
			map[string]indicator.IndicatorValueVo{
				position.SignalIndicatorKey: {Signal: signal},
			})
	}

	return perCandleIndicatorValues
}
